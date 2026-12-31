package fs

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/encryption"
)

func ringOf(b byte) *encryption.KeyRing {
	return &encryption.KeyRing{Active: "a", Keys: map[string][]byte{"a": bytes.Repeat([]byte{b}, encryption.KeySize)}}
}

func TestCheckEncryptionOfTwoFolders(t *testing.T) {
	base := t.TempDir()
	folders := []string{filepath.Join(base, "active"), filepath.Join(base, "passive")}
	if err := CheckEncryption(folders, nil); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(base); len(left) != 0 {
		t.Errorf("without encryption it wrote %v", left)
	}
	for range 2 {
		if err := CheckEncryption(folders, ringOf(1)); err != nil {
			t.Fatal(err)
		}
	}
	// The drive of one folder was replaced by an empty one.
	for _, folder := range folders {
		marker := filepath.Join(folder, EncryptionMarkerFilename)
		if err := os.Remove(marker); err != nil {
			t.Fatal(err)
		}
		if CheckEncryption(folders, nil) == nil || CheckEncryption(folders, ringOf(2)) == nil {
			t.Error("one marker is not enough")
		}
		if err := CheckEncryption(folders, ringOf(1)); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(marker); err != nil {
			t.Error(err)
		}
	}
	if err := CheckEncryption(nil, ringOf(1)); err == nil {
		t.Error("accepted without a folder")
	}
	if err := os.WriteFile(filepath.Join(folders[0], EncryptionMarkerFilename), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if CheckEncryption(folders, ringOf(1)) == nil {
		t.Error("accepted an empty marker")
	}
}

func TestEncryptedBlobStoreLeavesTheBlobsOfTheCallerAlone(t *testing.T) {
	inner := NewBlobStore(t.TempDir(), nil, nil)
	store, id := NewEncryptedBlobStore(inner, ringOf(1)), sop.NewUUID()
	blobs := []sop.BlobsPayload[sop.KeyValuePair[sop.UUID, []byte]]{{
		BlobTable: "b", Blobs: []sop.KeyValuePair[sop.UUID, []byte]{{Key: id, Value: []byte("hello")}},
	}}
	for _, save := range []func() error{
		func() error { return store.Add(t.Context(), blobs) },
		func() error { return store.Update(t.Context(), blobs) },
	} {
		if err := save(); err != nil {
			t.Fatal(err)
		}
		if string(blobs[0].Blobs[0].Value) != "hello" {
			t.Fatal("changed the value of the caller")
		}
		if raw, err := inner.GetOne(t.Context(), "b", id); err != nil || bytes.Contains(raw, []byte("hello")) {
			t.Errorf("on disk: %q, %v", raw, err)
		}
		if got, err := store.GetOne(t.Context(), "b", id); err != nil || string(got) != "hello" {
			t.Errorf("got %q, %v", got, err)
		}
	}
}
