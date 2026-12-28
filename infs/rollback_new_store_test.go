package infs_test

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/infs"
	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/btree"
)

func beginIn(t *testing.T, dir string) sop.Transaction {
	t.Helper()
	tx, err := infs.NewTransaction(t.Context(), sop.TransactionOptions{
		Mode: sop.ForWriting, MaxTime: time.Minute, RegistryHashModValue: 250,
		StoresFolders: []string{dir}, CacheType: sop.InMemory,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	return tx
}

func storeIn(t *testing.T, tx sop.Transaction, dir, name string, size sop.ValueDataSize) btree.BtreeInterface[int, string] {
	t.Helper()
	b3, err := infs.NewBtree[int, string](t.Context(), sop.ConfigureStore(name, true, 4, "", size, dir), tx, nil)
	if err != nil {
		t.Fatal(err)
	}
	return b3
}

func mustDo(t *testing.T, ok bool, err error) {
	t.Helper()
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
}

// valueFiles counts the files that hold nothing but a value with this text.
func valueFiles(t *testing.T, dir, text string) int {
	t.Helper()
	count := 0
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if bytes.Contains(data, []byte(text)) && !bytes.Contains(data, []byte("ParentID")) {
			count++
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestRollbackRemovesANewStore(t *testing.T) {
	for name, size := range map[string]sop.ValueDataSize{"small": sop.SmallData, "medium": sop.MediumData, "big": sop.BigData} {
		for _, items := range []int{0, 3} {
			t.Run(fmt.Sprint(name, items), func(t *testing.T) {
				dir := t.TempDir()
				tx := beginIn(t, dir)
				b3 := storeIn(t, tx, dir, "orders", size)
				for k := range items {
					ok, err := b3.Add(t.Context(), k, "my value")
					mustDo(t, ok, err)
				}
				if err := tx.Rollback(t.Context()); err != nil {
					t.Fatal(err)
				}
				tx = beginIn(t, dir)
				stores, err := tx.GetStores(t.Context())
				if err != nil || slices.Contains(stores, "orders") {
					t.Errorf("stores after the rollback: %v, %v", stores, err)
				}
				if err := tx.Rollback(t.Context()); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestRollbackDeletesBigValuesWhenAnotherStoreWasCreatedLast(t *testing.T) {
	dir := t.TempDir()
	tx := beginIn(t, dir)
	storeIn(t, tx, dir, "videos", sop.BigData)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	tx = beginIn(t, dir)
	ok, err := storeIn(t, tx, dir, "videos", sop.BigData).Add(t.Context(), 1, "my value")
	mustDo(t, ok, err)
	storeIn(t, tx, dir, "orders", sop.SmallData)
	if n := valueFiles(t, dir, "my value"); n != 1 {
		t.Fatalf("%d value files before the rollback, want 1", n)
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := valueFiles(t, dir, "my value"); n != 0 {
		t.Errorf("%d value files left after the rollback", n)
	}
}

func TestRollbackKeepsTheValuesOfOtherStores(t *testing.T) {
	dir := t.TempDir()
	tx := beginIn(t, dir)
	ok, err := storeIn(t, tx, dir, "notes", sop.MediumData).Add(t.Context(), 1, "my note")
	mustDo(t, ok, err)
	storeIn(t, tx, dir, "videos", sop.BigData)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	tx = beginIn(t, dir)
	ok, err = storeIn(t, tx, dir, "notes", sop.MediumData).Update(t.Context(), 1, "changed")
	mustDo(t, ok, err)
	ok, err = storeIn(t, tx, dir, "videos", sop.BigData).Add(t.Context(), 1, "video")
	mustDo(t, ok, err)
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := valueFiles(t, dir, "my note"); n != 1 {
		t.Errorf("%d value files of the note after the rollback, want 1", n)
	}
}
