package governance

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func testKeys(active string, ids ...string) AuditKeyring {
	k := AuditKeyring{Active: active, Keys: map[string][]byte{}}
	for _, id := range ids {
		k.Keys[id] = bytes.Repeat([]byte(id[len(id)-1:]), 32)
	}
	return k
}

func writeEvent(t *testing.T, r *FileAuditRecorder, actor string) {
	t.Helper()
	if err := r.Record(context.Background(), &AuditEvent{ActorID: actor, Action: "a", Resource: "secret-resource", Decision: DecisionAllow}); err != nil {
		t.Fatal(err)
	}
}

func TestEncryptedAuditLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	r, err := OpenEncryptedFileAuditRecorder(path, nil, "", testKeys("k1", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	writeEvent(t, r, "alice")
	r.Close()

	// Rotate: new records use k2, old ones still read with k1.
	r, err = OpenEncryptedFileAuditRecorder(path, nil, r.LastHash(), testKeys("k2", "k1", "k2"))
	if err != nil {
		t.Fatal(err)
	}
	writeEvent(t, r, "bob")
	anchor := r.LastHash()
	r.Close()

	raw, _ := os.ReadFile(path)
	for _, plain := range []string{"alice", "bob", "secret-resource"} {
		if bytes.Contains(raw, []byte(plain)) {
			t.Fatalf("plaintext %q on disk", plain)
		}
	}

	r, err = OpenEncryptedFileAuditRecorder(path, nil, anchor, testKeys("k2", "k1", "k2"))
	if err != nil || r.Count() != 2 {
		t.Fatalf("reopen: %v", err)
	}
	r.Close()

	if _, err := OpenEncryptedFileAuditRecorder(path, nil, "", testKeys("k2", "k2")); !errors.Is(err, ErrAuditDecrypt) {
		t.Fatalf("without the retired key: %v", err)
	}
	wrong := testKeys("k1", "k1", "k2")
	wrong.Keys["k1"] = bytes.Repeat([]byte("x"), 32)
	if _, err := OpenEncryptedFileAuditRecorder(path, nil, "", wrong); !errors.Is(err, ErrAuditDecrypt) {
		t.Fatalf("wrong key: %v", err)
	}
	if _, err := OpenFileAuditRecorder(path, nil); err == nil {
		t.Fatal("the plaintext opener accepted an encrypted log")
	}

	// Cutting the newest line is caught by the anchor.
	first := raw[:bytes.IndexByte(raw, '\n')+1]
	os.WriteFile(path, first, 0o600)
	if _, err := OpenEncryptedFileAuditRecorder(path, nil, anchor, testKeys("k2", "k1", "k2")); !errors.Is(err, ErrAuditTruncated) {
		t.Fatalf("truncation: %v", err)
	}
}

func TestEncryptedAuditLogRefusesShortKey(t *testing.T) {
	keys := AuditKeyring{Active: "k", Keys: map[string][]byte{"k": make([]byte, 16)}}
	if _, err := OpenEncryptedFileAuditRecorder(filepath.Join(t.TempDir(), "a"), nil, "", keys); err == nil {
		t.Fatal("accepted a 128-bit key")
	}
}

func TestEncryptAuditLog(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "plain"), filepath.Join(dir, "sealed")
	r, err := OpenFileAuditRecorder(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeEvent(t, r, "alice")
	anchor := r.LastHash()
	r.Close()

	keys := testKeys("k1", "k1")
	if _, err := OpenEncryptedFileAuditRecorder(src, nil, "", keys); !errors.Is(err, ErrAuditDecrypt) {
		t.Fatalf("encrypted opener on a plaintext log: %v", err)
	}
	if err := EncryptAuditLog(src, dst, keys); err != nil {
		t.Fatal(err)
	}
	r, err = OpenEncryptedFileAuditRecorder(dst, nil, anchor, keys)
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	if err := EncryptAuditLog(src, dst, keys); err == nil {
		t.Fatal("overwrote an existing file")
	}
}
