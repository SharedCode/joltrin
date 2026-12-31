// Command encryption_at_rest saves an item in an encrypted database, rotates the key, and shows that
// the files do not hold the text. Run it with: go run ./examples/encryption_at_rest
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io/fs"
	"log"
	"log/slog"
	"os"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/btree"
	"github.com/sharedcode/joltrin/v5/database"
	"github.com/sharedcode/joltrin/v5/encryption"
)

const secret = "ann@example.com"

func main() {
	slog.SetLogLoggerLevel(slog.LevelError)
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	dir, err := os.MkdirTemp("", "encryption_at_rest")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	// In your program the keys come from a secret manager. Without them the data is lost.
	first, second := newKey(), newKey()
	ring := &encryption.KeyRing{Active: "key-1", Keys: map[string][]byte{"key-1": first}}
	if err := inUsers(ctx, dir, ring, func(users btree.BtreeInterface[string, string]) error {
		_, err := users.Add(ctx, "ann", secret)
		return err
	}); err != nil {
		return err
	}

	// To rotate, add a key and make it the active one. The old key still reads the old data.
	rotated := &encryption.KeyRing{Active: "key-2", Keys: map[string][]byte{"key-1": first, "key-2": second}}
	if err := inUsers(ctx, dir, rotated, func(users btree.BtreeInterface[string, string]) error {
		if found, err := users.Find(ctx, "ann", false); err != nil || !found {
			return fmt.Errorf("ann: found=%v %w", found, err)
		}
		value, err := users.GetCurrentValue(ctx)
		fmt.Println("after the rotation ann is", value)
		return err
	}); err != nil {
		return err
	}

	err = inUsers(ctx, dir, nil, func(btree.BtreeInterface[string, string]) error { return nil })
	fmt.Println("without keys it does not open:", err != nil)

	// A root keeps every read inside dir.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	count := 0
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root.FS(), path)
		if bytes.Contains(data, []byte(secret)) {
			count++
		}
		return err
	})
	fmt.Println("files that hold the text:", count)
	return err
}

func inUsers(ctx context.Context, dir string, keys *encryption.KeyRing, do func(btree.BtreeInterface[string, string]) error) error {
	options := sop.DatabaseOptions{StoresFolders: []string{dir}, CacheType: sop.InMemory, Encryption: keys}
	tx, err := database.BeginTransaction(ctx, options, sop.ForWriting)
	if err != nil {
		return err
	}
	users, err := database.NewBtree[string, string](ctx, options, "users", tx, nil)
	if err != nil {
		return err
	}
	if err := do(users); err != nil {
		tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}

func newKey() []byte {
	key := make([]byte, encryption.KeySize)
	rand.Read(key) // It never returns an error.
	return key
}
