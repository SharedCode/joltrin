package infs_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/infs"
	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/btree"
)

var valueSizes = map[string]sop.ValueDataSize{"small": sop.SmallData, "medium": sop.MediumData, "big": sop.BigData}

func openItems(t *testing.T, dir string, size sop.ValueDataSize) (sop.Transaction, btree.BtreeInterface[int, string]) {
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
	b3, err := infs.NewBtree[int, string](t.Context(), sop.ConfigureStore("items", true, 4, "", size, dir), tx, nil)
	if err != nil {
		t.Fatal(err)
	}
	return tx, b3
}

func commit(t *testing.T, tx sop.Transaction) {
	t.Helper()
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func addItems(t *testing.T, dir string, size sop.ValueDataSize, count int) map[int]string {
	t.Helper()
	want := map[int]string{}
	tx, b3 := openItems(t, dir, size)
	for k := range count {
		want[k] = fmt.Sprint("value of ", k)
		if ok, err := b3.Add(t.Context(), k, want[k]); !ok || err != nil {
			t.Fatal(k, ok, err)
		}
	}
	commit(t, tx)
	return want
}

func remove(t *testing.T, b3 btree.BtreeInterface[int, string], key int) {
	t.Helper()
	if ok, err := b3.Remove(t.Context(), key); !ok || err != nil {
		t.Fatalf("remove %d: %v, %v", key, ok, err)
	}
}

func checkItems(t *testing.T, dir string, size sop.ValueDataSize, want map[int]string) {
	t.Helper()
	tx, b3 := openItems(t, dir, size)
	got := map[int]string{}
	ok, err := b3.First(t.Context())
	for ; ok && err == nil; ok, err = b3.Next(t.Context()) {
		if got[b3.GetCurrentKey().Key], err = b3.GetCurrentValue(t.Context()); err != nil {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	for k := range want {
		if got[k] != want[k] {
			t.Errorf("item %d is %q, want %q", k, got[k], want[k])
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("item %d was removed and is still there", k)
		}
	}
	if int(b3.Count()) != len(want) {
		t.Errorf("count %d, want %d", b3.Count(), len(want))
	}
	commit(t, tx)
}

func TestRemoveKeepsTheOtherItems(t *testing.T) {
	for name, size := range valueSizes {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			want := addItems(t, dir, size, 60)
			for order := rand.New(rand.NewPCG(1, 2)).Perm(60); len(order) > 0 && !t.Failed(); order = order[5:] {
				tx, b3 := openItems(t, dir, size)
				for _, k := range order[:5] {
					remove(t, b3, k)
					delete(want, k)
				}
				commit(t, tx)
				checkItems(t, dir, size, want)
			}
		})
	}
}

// Another transaction commits first, so the remove is done again on the new tree.
func TestRemoveThatHasToRetryRemovesTheSameItem(t *testing.T) {
	for name, size := range valueSizes {
		for key := range 20 {
			t.Run(fmt.Sprint(name, key), func(t *testing.T) {
				dir := t.TempDir()
				want := addItems(t, dir, size, 20)
				tx, b3 := openItems(t, dir, size)
				remove(t, b3, key)

				other, items := openItems(t, dir, size)
				for k := range 20 {
					if k == key {
						continue
					}
					want[k] = "changed"
					if ok, err := items.Update(t.Context(), k, want[k]); !ok || err != nil {
						t.Fatal(ok, err)
					}
				}
				commit(t, other)

				commit(t, tx)
				delete(want, key)
				checkItems(t, dir, size, want)
			})
		}
	}
}

func TestRemoveAfterAnAddOrUpdateInTheSameTransaction(t *testing.T) {
	for name, size := range valueSizes {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			want := addItems(t, dir, size, 20)
			// Update once in its own transaction, so the value is in its own file.
			tx, b3 := openItems(t, dir, size)
			for k := range 20 {
				want[k] = "changed"
				if ok, err := b3.Update(t.Context(), k, want[k]); !ok || err != nil {
					t.Fatal(ok, err)
				}
			}
			commit(t, tx)

			tx, b3 = openItems(t, dir, size)
			if ok, err := b3.Update(t.Context(), 7, "changed again"); !ok || err != nil {
				t.Fatal(ok, err)
			}
			remove(t, b3, 7)
			delete(want, 7)
			if ok, err := b3.Add(t.Context(), 100, "short life"); !ok || err != nil {
				t.Fatal(ok, err)
			}
			remove(t, b3, 100)

			// Another transaction changes the tree, so this one has to retry.
			other, items := openItems(t, dir, size)
			for k := 30; k < 50; k++ {
				want[k] = "other"
				if ok, err := items.Add(t.Context(), k, want[k]); !ok || err != nil {
					t.Fatal(ok, err)
				}
			}
			commit(t, other)
			commit(t, tx)
			checkItems(t, dir, size, want)
		})
	}
}
