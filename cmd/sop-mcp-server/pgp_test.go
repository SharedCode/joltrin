package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func runPGPCLI(args []string, stdin string) (int, string, string) {
	var out, errw bytes.Buffer
	code := runPGP(args, strings.NewReader(stdin), &out, &errw)
	return code, out.String(), errw.String()
}

func TestPGPSealOpenVerify(t *testing.T) {
	dir := t.TempDir()
	owner, vault := filepath.Join(dir, "owner"), filepath.Join(dir, "vault")
	for _, p := range []string{owner, vault} {
		if code, _, e := runPGPCLI([]string{"keygen", "--name", "t", "--out", p}, ""); code != 0 {
			t.Fatalf("keygen: %d %s", code, e)
		}
	}
	if fi, _ := os.Stat(owner + ".key"); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("private key mode %v", fi.Mode().Perm())
	}
	if code, _, _ := runPGPCLI([]string{"keygen", "--name", "t", "--out", owner}, ""); code != 1 {
		t.Fatalf("keygen overwrote an existing key, code %d", code)
	}
	secret := "sk_live_fixture_value"
	code, sealed, e := runPGPCLI([]string{"seal", "--to", vault + ".pub", "--sign", owner + ".key"}, secret)
	if code != 0 || !strings.Contains(sealed, "BEGIN PGP MESSAGE") || strings.Contains(sealed, secret) {
		t.Fatalf("seal: %d %q %s", code, sealed, e)
	}
	code, plain, e := runPGPCLI([]string{"open", "--key", vault + ".key", "--verify", owner + ".pub"}, sealed)
	if code != 0 || plain != secret || !strings.Contains(e, "signature verified") {
		t.Fatalf("open: %d %q %s", code, plain, e)
	}
	if code, _, _ := runPGPCLI([]string{"open", "--key", owner + ".key"}, sealed); code != 1 {
		t.Fatalf("wrong key opened the message, code %d", code)
	}
	if code, _, _ := runPGPCLI([]string{"open", "--key", vault + ".key", "--verify", vault + ".pub"}, sealed); code != 1 {
		t.Fatalf("message signed by someone else was accepted, code %d", code)
	}
	_, unsigned, _ := runPGPCLI([]string{"seal", "--to", vault + ".pub"}, secret)
	if code, _, _ := runPGPCLI([]string{"open", "--key", vault + ".key", "--verify", owner + ".pub"}, unsigned); code != 1 {
		t.Fatalf("unsigned message accepted when --verify was set, code %d", code)
	}
}

func TestPGPSignVerifyAndUsage(t *testing.T) {
	dir := t.TempDir()
	k := filepath.Join(dir, "k")
	runPGPCLI([]string{"keygen", "--name", "t", "--out", k}, "")
	code, signed, _ := runPGPCLI([]string{"sign", "--key", k + ".key"}, "approve deploy")
	if code != 0 || !strings.Contains(signed, "BEGIN PGP SIGNED MESSAGE") {
		t.Fatalf("sign: %d %q", code, signed)
	}
	if code, body, _ := runPGPCLI([]string{"verify", "--pub", k + ".pub"}, signed); code != 0 || !strings.Contains(body, "approve deploy") {
		t.Fatalf("verify: %d %q", code, body)
	}
	tampered := strings.Replace(signed, "approve deploy", "approve delete", 1)
	if code, _, _ := runPGPCLI([]string{"verify", "--pub", k + ".pub"}, tampered); code != 1 {
		t.Fatalf("tampered text verified, code %d", code)
	}
	for _, args := range [][]string{{}, {"bogus"}, {"seal"}, {"keygen"}} {
		if code, _, _ := runPGPCLI(args, ""); code != 2 {
			t.Fatalf("%v: want usage code 2, got %d", args, code)
		}
	}
}

func TestPGPPassphraseKeys(t *testing.T) {
	dir := t.TempDir()
	pass := filepath.Join(dir, "pass")
	bad := filepath.Join(dir, "bad")
	os.WriteFile(pass, []byte("correct horse battery\n"), 0o600)
	os.WriteFile(bad, []byte("not the passphrase\n"), 0o600)
	v := filepath.Join(dir, "vault")
	if code, _, e := runPGPCLI([]string{"keygen", "--name", "t", "--passphrase-file", pass, "--out", v}, ""); code != 0 {
		t.Fatalf("keygen: %d %s", code, e)
	}
	raw, _ := os.ReadFile(v + ".key")
	_, sealed, _ := runPGPCLI([]string{"seal", "--to", v + ".pub"}, "s3cret")
	if code, _, _ := runPGPCLI([]string{"open", "--key", v + ".key"}, sealed); code != 1 {
		t.Fatalf("protected key opened without a passphrase, code %d", code)
	}
	if code, _, _ := runPGPCLI([]string{"open", "--key", v + ".key", "--passphrase-file", bad}, sealed); code != 1 {
		t.Fatalf("wrong passphrase accepted, code %d", code)
	}
	code, plain, e := runPGPCLI([]string{"open", "--key", v + ".key", "--passphrase-file", pass}, sealed)
	if code != 0 || plain != "s3cret" {
		t.Fatalf("open: %d %q %s", code, plain, e)
	}
	code, signed, _ := runPGPCLI([]string{"sign", "--key", v + ".key", "--passphrase-file", pass}, "ok")
	if code != 0 || !strings.Contains(signed, "SIGNED MESSAGE") {
		t.Fatalf("sign: %d", code)
	}
	if code, _, e := runPGPCLI([]string{"seal", "--to", v + ".pub", "--sign", v + ".key", "--passphrase-file", pass}, "x"); code != 0 {
		t.Fatalf("seal --sign with protected key: %d %s", code, e)
	}
	short := filepath.Join(dir, "short")
	os.WriteFile(short, []byte("abc\n"), 0o600)
	if code, _, _ := runPGPCLI([]string{"keygen", "--name", "t", "--passphrase-file", short, "--out", filepath.Join(dir, "x")}, ""); code != 1 {
		t.Fatalf("short passphrase accepted, code %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "x.key")); err == nil {
		t.Fatal("a key file was written despite the bad passphrase")
	}
	big := filepath.Join(dir, "big")
	os.WriteFile(big, bytes.Repeat([]byte("a"), 2048), 0o600)
	if code, _, _ := runPGPCLI([]string{"open", "--key", v + ".key", "--passphrase-file", big}, sealed); code != 1 {
		t.Fatalf("oversized passphrase file accepted, code %d", code)
	}
	_ = raw
}
