package btree

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/sharedcode/joltrin/v5"
)

// removedItems remembers which item the tree said it removed.
type removedItems struct {
	fakeIAT[int, string]
	ids []sop.UUID
}

func (r *removedItems) Remove(_ context.Context, item *Item[int, string]) error {
	r.ids = append(r.ids, item.ID)
	return nil
}

// Random adds and removes, compared with a Go map after every step.
func TestTreeMatchesAMap(t *testing.T) {
	for seed := range uint64(20) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			ctx, rnd := t.Context(), rand.New(rand.NewPCG(seed, 1))
			tracker := &removedItems{}
			repo := &fakeNR[int, string]{n: map[sop.UUID]*Node[int, string]{}}
			b3, err := New(sop.NewStoreInfo(sop.StoreOptions{Name: "t", SlotLength: 4, IsUnique: true, IsValueDataInNodeSegment: true}),
				&StoreInterface[int, string]{NodeRepository: repo, ItemActionTracker: tracker}, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := map[int]sop.UUID{}
			for step := range 1500 {
				key := rnd.IntN(120)
				id, exists := want[key]
				// Grow first, then shrink, so the tree gets levels and loses them again.
				if rnd.IntN(10) < 3+step/500*2 {
					if ok, err := b3.Remove(ctx, key); ok != exists || err != nil {
						t.Fatalf("step %d: remove %d: %v, %v, want %v", step, key, ok, err, exists)
					}
					if exists && (len(tracker.ids) == 0 || tracker.ids[len(tracker.ids)-1] != id) {
						t.Fatalf("step %d: removed %d but reported another item", step, key)
					}
					delete(want, key)
				} else {
					if ok, err := b3.Add(ctx, key, "v"); ok == exists || err != nil {
						t.Fatalf("step %d: add %d: %v, %v", step, key, ok, err)
					}
					if ok, err := b3.Find(ctx, key, false); !ok || err != nil {
						t.Fatalf("step %d: find %d: %v, %v", step, key, ok, err)
					}
					want[key] = b3.GetCurrentKey().ID
				}
				var keys []int
				ok, err := b3.First(ctx)
				for ; ok && err == nil; ok, err = b3.Next(ctx) {
					item := b3.GetCurrentKey()
					if want[item.Key] != item.ID {
						t.Fatalf("step %d: key %d has another item", step, item.Key)
					}
					keys = append(keys, item.Key)
				}
				if err != nil || len(keys) != len(want) || !slices.IsSorted(keys) || int(b3.Count()) != len(want) {
					t.Fatalf("step %d: %v, count %d, want %d keys: %v", step, err, b3.Count(), len(want), keys)
				}
			}
		})
	}
}
