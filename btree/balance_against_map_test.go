package btree

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/sharedcode/joltrin/v5"
)

// Random adds and removes with leaf load balancing, compared with a Go map after every step.
func TestBalancedTreeMatchesAMap(t *testing.T) {
	for _, slots := range []int{2, 4, 8} {
		for seed := range uint64(20) {
			t.Run(fmt.Sprint(slots, "slots", seed), func(t *testing.T) {
				ctx, rnd := t.Context(), rand.New(rand.NewPCG(seed, 1))
				repo := &fakeNR[int, string]{n: map[sop.UUID]*Node[int, string]{}}
				b3, err := New(sop.NewStoreInfo(sop.StoreOptions{Name: "t", SlotLength: slots, IsUnique: true, IsValueDataInNodeSegment: true, LeafLoadBalancing: true}),
					&StoreInterface[int, string]{NodeRepository: repo, ItemActionTracker: fakeIAT[int, string]{}}, nil)
				if err != nil {
					t.Fatal(err)
				}
				want := map[int]bool{}
				for step := range 2000 {
					key := rnd.IntN(150)
					// Two rounds of growing and shrinking.
					if shrink := step/500%2 == 1; rnd.IntN(10) < 3 || shrink && rnd.IntN(10) < 6 {
						if ok, err := b3.Remove(ctx, key); ok != want[key] || err != nil {
							t.Fatalf("step %d: remove %d: %v, %v, want %v", step, key, ok, err, want[key])
						}
						delete(want, key)
					} else {
						if ok, err := b3.Add(ctx, key, "v"); ok == want[key] || err != nil {
							t.Fatalf("step %d: add %d: %v, %v", step, key, ok, err)
						}
						want[key] = true
					}
					var keys []int
					ok, err := b3.First(ctx)
					for ; ok && err == nil; ok, err = b3.Next(ctx) {
						keys = append(keys, b3.GetCurrentKey().Key)
					}
					if err != nil || len(keys) != len(want) || !slices.IsSorted(keys) || int(b3.Count()) != len(want) {
						t.Fatalf("step %d: %v, count %d, want %d keys: %v", step, err, b3.Count(), len(want), keys)
					}
				}
				for key := range 150 {
					if ok, err := b3.Find(ctx, key, false); ok != want[key] || err != nil {
						t.Errorf("find %d: %v, %v, want %v", key, ok, err, want[key])
					}
				}
			})
		}
	}
}
