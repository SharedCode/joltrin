package infs_test

import (
	"fmt"
	"testing"

	"github.com/sharedcode/joltrin/v5/btree"
)

func update(t *testing.T, b3 btree.BtreeInterface[int, string], key int, value string) {
	t.Helper()
	if ok, err := b3.Update(t.Context(), key, value); !ok || err != nil {
		t.Fatalf("update %d: %v, %v", key, ok, err)
	}
}

// Every item is updated once, so its value is only in its own file, not in the node.
func addAndUpdateItems(t *testing.T, dir string, size string) map[int]string {
	t.Helper()
	want := addItems(t, dir, valueSizes[size], 20)
	tx, b3 := openItems(t, dir, valueSizes[size])
	for k := range want {
		want[k] = fmt.Sprint("first update of ", k)
		update(t, b3, k, want[k])
	}
	commit(t, tx)
	return want
}

// Other transactions commit first, so this one has to do its changes again on the new tree.
func TestUpdateThatHasToRetryKeepsTheNewValue(t *testing.T) {
	for name, size := range valueSizes {
		for _, updates := range []int{1, 2, 3} {
			t.Run(fmt.Sprint(name, updates), func(t *testing.T) {
				dir := t.TempDir()
				want := addAndUpdateItems(t, dir, name)
				tx, b3 := openItems(t, dir, size)
				if ok, err := b3.Add(t.Context(), 200, "added"); !ok || err != nil {
					t.Fatal(ok, err)
				}
				for i := range updates {
					for _, k := range []int{7, 200} {
						want[k] = fmt.Sprint("mine ", i)
						update(t, b3, k, want[k])
					}
				}

				other, items := openItems(t, dir, size)
				want[8] = "other"
				update(t, items, 8, want[8])
				for k := 100; k < 110; k++ {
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
}

// The commit is refused because of item 8. Item 7 has to keep the value it had.
func TestRefusedCommitKeepsTheOldValues(t *testing.T) {
	for name, size := range valueSizes {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			want := addAndUpdateItems(t, dir, name)
			tx, b3 := openItems(t, dir, size)
			update(t, b3, 7, "mine")
			update(t, b3, 8, "mine")

			other, items := openItems(t, dir, size)
			want[8] = "other"
			update(t, items, 8, want[8])
			commit(t, other)
			if err := tx.Commit(t.Context()); err == nil {
				t.Fatal("both transactions changed item 8 and both were committed")
			}
			checkItems(t, dir, size, want)
		})
	}
}
