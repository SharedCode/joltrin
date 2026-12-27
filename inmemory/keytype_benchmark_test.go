package inmemory

import (
	"encoding/binary"
	"math/rand/v2"
	"strconv"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/btree"
)

const benchKeys = 10_000

func uuidKey(i int) sop.UUID {
	var id sop.UUID
	binary.BigEndian.PutUint64(id[8:], uint64(i))
	return id
}

func timeKey(i int) time.Time { return time.Unix(int64(i), 0).UTC() }

func benchFind[K btree.Ordered](b *testing.B, key func(int) K) {
	tree := NewBtree[K, int](true)
	keys := make([]K, benchKeys)
	for n, i := range rand.New(rand.NewPCG(1, 2)).Perm(benchKeys) {
		keys[n] = key(i)
		tree.Add(keys[n], i)
	}
	b.ReportAllocs()
	n := 0
	for b.Loop() {
		if !tree.Find(keys[n%benchKeys], false) {
			b.Fatal("key not found")
		}
		n++
	}
}

func BenchmarkFindByKeyType(b *testing.B) {
	b.Run("int", func(b *testing.B) { benchFind(b, func(i int) int { return i }) })
	b.Run("string", func(b *testing.B) { benchFind(b, strconv.Itoa) })
	b.Run("uuid", func(b *testing.B) { benchFind(b, uuidKey) })
	b.Run("time", func(b *testing.B) { benchFind(b, timeKey) })
}
