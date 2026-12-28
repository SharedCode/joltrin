package jsondb

import (
	"cmp"
	"fmt"
	"math/rand"
	"slices"
	"testing"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/btree"
	"github.com/sharedcode/joltrin/v5/database"
)

type mapKey = map[string]any

// Which key comes first must not decide which keys count as the same.
func TestMapKey_DifferentFieldsAreDifferentKeys(t *testing.T) {
	for name, keys := range map[string][]mapKey{
		"first key has fewer fields": {{"city": "SD"}, {"city": "SD", "zip": "1"}, {"city": "SD", "zip": "2"}},
		"first key has more fields":  {{"city": "SD", "zip": "1"}, {"city": "SD", "zip": "2"}, {"city": "SD"}},
		"no field in common":         {{"a": 1.0}, {"b": 1.0}, {"b": 2.0}},
		"empty and missing":          {{"city": "SD"}, {"city": "SD", "zip": ""}, {"city": "SD", "zip": nil, "n": 0.0}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			db := sop.DatabaseOptions{StoresFolders: []string{t.TempDir()}, CacheType: sop.InMemory}
			tx, err := database.BeginTransaction(ctx, db, sop.ForWriting)
			if err != nil {
				t.Fatal(err)
			}
			b3, err := NewJsonBtreeMapKey(ctx, db, sop.StoreOptions{Name: "places", IsUnique: true, SlotLength: 4}, tx, "")
			if err != nil {
				t.Fatal(err)
			}
			for i, k := range keys {
				v := any(fmt.Sprint(i))
				if ok, err := b3.Upsert(ctx, []Item[mapKey, any]{{Key: k, Value: &v}}); !ok || err != nil {
					t.Fatal(k, ok, err)
				}
			}
			if b3.Count() != int64(len(keys)) {
				t.Errorf("%d items after saving %d different keys", b3.Count(), len(keys))
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}

			// Each lookup is the first one after opening the store.
			for i, k := range keys {
				tx, err := database.BeginTransaction(ctx, db, sop.ForReading)
				if err != nil {
					t.Fatal(err)
				}
				b3, err := OpenJsonBtreeMapKey(ctx, db, "places", tx)
				if err != nil {
					t.Fatal(err)
				}
				if ok, err := b3.Find(ctx, k, false); !ok || err != nil {
					t.Errorf("find %v: %v, %v", k, ok, err)
				} else if v, err := b3.BtreeInterface.GetCurrentValue(ctx); err != nil || v != fmt.Sprint(i) {
					t.Errorf("find %v returned %v, %v, want %d", k, v, err, i)
				}
				if err := tx.Commit(ctx); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// Stores on disk are sorted this way already: by field name, one field after the other.
func TestMapKey_SameFieldsKeepTheirOrder(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	newKey := func() mapKey {
		return mapKey{"b": float64(r.Intn(5) - 2), "a": string(rune('a' + r.Intn(3))), "c": r.Intn(2) == 0, "d": []any{float64(r.Intn(3))}}
	}
	j := JsonDBMapKey{}
	for range 5_000 {
		x, y := newKey(), newKey()
		want := cmp.Or(btree.Compare(x["a"], y["a"]), btree.Compare(x["b"], y["b"]), btree.Compare(x["c"], y["c"]), btree.Compare(x["d"], y["d"]))
		if got := j.defaultComparer(x, y); got != want {
			t.Fatalf("%v and %v: %d, want %d", x, y, got, want)
		}
	}
}

// Sorting only works when the answer is the same in both directions and does not depend on what was compared before.
func TestMapKey_OrderDoesNotDependOnTheFirstKey(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	keys := make([]mapKey, 60)
	for i := range keys {
		keys[i] = mapKey{}
		for _, f := range []string{"a", "b", "c"} {
			if r.Intn(3) > 0 {
				keys[i][f] = float64(r.Intn(4) - 1)
			}
		}
	}
	var want string
	for range 20 {
		r.Shuffle(len(keys), func(a, b int) { keys[a], keys[b] = keys[b], keys[a] })
		j := JsonDBMapKey{}
		sorted := slices.Clone(keys)
		slices.SortFunc(sorted, j.defaultComparer)
		if got := fmt.Sprint(sorted); want == "" {
			want = got
		} else if got != want {
			t.Fatalf("another order:\n%s\n%s", got, want)
		}
		for _, x := range keys {
			for _, y := range keys {
				if j.defaultComparer(x, y) != -j.defaultComparer(y, x) {
					t.Fatalf("%v and %v do not agree", x, y)
				}
			}
		}
	}
}

func BenchmarkMapKeyDefaultComparer(b *testing.B) {
	j := JsonDBMapKey{}
	x, y := mapKey{"region": "us", "dept": "eng", "id": 41.0}, mapKey{"region": "us", "dept": "eng", "id": 42.0}
	b.ReportAllocs()
	for b.Loop() {
		j.defaultComparer(x, y)
	}
}
