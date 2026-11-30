package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestVaultOptions(t *testing.T) {
	dir := t.TempDir()
	k := filepath.Join(dir, "v")
	if code, _, e := runPGPCLI([]string{"keygen", "--name", "v", "--out", k}, ""); code != 0 {
		t.Fatal(e)
	}
	actions := filepath.Join(dir, "actions.json")
	os.WriteFile(actions, []byte(`{"ping":{"url":"https://api.example/ping","header":"Authorization","prefix":"Bearer "}}`), 0o600)
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	if opts, err := vaultOptions(env(nil)); err != nil || opts != nil {
		t.Fatalf("unset should add nothing: %v %v", opts, err)
	}
	if _, err := vaultOptions(env(map[string]string{"SOP_VAULT_KEY": k + ".key"})); err == nil {
		t.Fatal("key without actions accepted")
	}
	opts, err := vaultOptions(env(map[string]string{"SOP_VAULT_KEY": k + ".key", "SOP_VAULT_ACTIONS": actions, "SOP_VAULT_SIGNER": k + ".pub"}))
	if err != nil || len(opts) != 1 {
		t.Fatalf("valid config: %v %v", opts, err)
	}
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte(`{"x":{"url":"http://api.example","header":"A"}}`), 0o600)
	if _, err := vaultOptions(env(map[string]string{"SOP_VAULT_KEY": k + ".key", "SOP_VAULT_ACTIONS": bad})); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("http action accepted: %v", err)
	}
	if runtime.GOOS != "windows" {
		os.Chmod(k+".key", 0o644)
		if _, err := vaultOptions(env(map[string]string{"SOP_VAULT_KEY": k + ".key", "SOP_VAULT_ACTIONS": actions})); err == nil || !strings.Contains(err.Error(), "chmod 600") {
			t.Fatalf("world-readable key accepted: %v", err)
		}
	}
}

func TestVaultOptionsPassphrase(t *testing.T) {
	dir := t.TempDir()
	pass := filepath.Join(dir, "pass")
	os.WriteFile(pass, []byte("correct horse battery\n"), 0o600)
	wrong := filepath.Join(dir, "wrong")
	os.WriteFile(wrong, []byte("not the passphrase\n"), 0o600)
	k := filepath.Join(dir, "v")
	if code, _, e := runPGPCLI([]string{"keygen", "--name", "v", "--passphrase-file", pass, "--out", k}, ""); code != 0 {
		t.Fatal(e)
	}
	actions := filepath.Join(dir, "a.json")
	os.WriteFile(actions, []byte(`{"p":{"url":"https://api.example/p","header":"X"}}`), 0o600)
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	base := map[string]string{"SOP_VAULT_KEY": k + ".key", "SOP_VAULT_ACTIONS": actions, "SOP_VAULT_PASSPHRASE_FILE": pass}
	opts, err := vaultOptions(env(base))
	if err != nil || len(opts) != 1 {
		t.Fatalf("protected key with its passphrase: %v", err)
	}
	base["SOP_VAULT_PASSPHRASE_FILE"] = wrong
	if _, err := vaultOptions(env(base)); err == nil {
		t.Fatal("wrong passphrase accepted")
	}
}
