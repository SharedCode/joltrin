package database

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/encryption"
)

func TestEncryptionOption(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	key := bytes.Repeat([]byte("k"), encryption.KeySize)
	keys := &encryption.KeyRing{Active: "first-key", Keys: map[string][]byte{"first-key": key}}
	options := sop.DatabaseOptions{StoresFolders: []string{dir}, CacheType: sop.InMemory, Encryption: keys}

	db, err := Setup(ctx, options)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(dir, databaseOptionsFilename))
	if err != nil || bytes.Contains(saved, []byte("first-key")) || bytes.Contains(saved, []byte("Active")) {
		t.Errorf("saved options: %s, %v", saved, err)
	}
	tx, err := BeginTransaction(ctx, db, sop.ForWriting)
	if err != nil {
		t.Fatal(err)
	}
	b3, err := NewBtree[string, string](ctx, db, "users", tx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := b3.Add(ctx, "ann", "hello"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	// After a restart the options come from the file, which does not have the keys.
	removeOptionFromLookup(filepath.Join(dir, databaseOptionsFilename))
	loaded, err := GetOptions(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BeginTransaction(ctx, loaded, sop.ForReading); err == nil {
		t.Error("opened without the keys")
	}
	removeOptionFromLookup(filepath.Join(dir, databaseOptionsFilename))
	if db, err = Setup(ctx, options); err != nil || db.Encryption != keys {
		t.Fatal("Setup lost the keys", err)
	}
	if err := Remove(ctx, dir); err != nil {
		t.Error(err)
	}
}

func TestEncryptionWithCassandraIsRefused(t *testing.T) {
	keys := &encryption.KeyRing{Active: "a", Keys: map[string][]byte{"a": make([]byte, encryption.KeySize)}}
	for _, folders := range [][]string{{t.TempDir()}, {t.TempDir(), t.TempDir()}} {
		if _, err := BeginTransaction(context.Background(), sop.DatabaseOptions{
			StoresFolders: folders, Keyspace: "k", CacheType: sop.InMemory, Encryption: keys,
		}, sop.ForWriting); err == nil || err.Error() != "encryption at rest is not supported with Cassandra, use infs" {
			t.Errorf("got %v", err)
		}
	}
}
