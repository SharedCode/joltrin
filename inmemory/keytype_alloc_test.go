package inmemory

import (
	"testing"

	"github.com/sharedcode/joltrin/v5/btree"
)

func findAllocs[K btree.Ordered](key func(int) K) float64 {
	tree := NewBtree[K, int](true)
	keys := make([]K, 5_000)
	for i := range keys {
		keys[i] = key(i)
		tree.Add(keys[i], i)
	}
	i := 0
	return testing.AllocsPerRun(1_000, func() { tree.Find(keys[(i*7919)%len(keys)], true); i++ })
}

func TestFindWithUUIDAndTimeKeysDoesNotAllocate(t *testing.T) {
	if n := findAllocs(uuidKey); n != 0 {
		t.Errorf("uuid: %v allocations per find, want 0", n)
	}
	if n := findAllocs(timeKey); n != 0 {
		t.Errorf("time: %v allocations per find, want 0", n)
	}
}
