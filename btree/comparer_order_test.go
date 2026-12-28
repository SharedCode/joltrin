package btree

import (
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sharedcode/joltrin/v5"
)

type byLength string

func (a byLength) Compare(other any) int {
	b, _ := other.(byLength)
	return len(a) - len(b)
}

// Each list is in key order. Stored trees depend on it: if this test fails,
// a database written before the change can no longer be searched.
func TestKeyOrderDoesNotChange(t *testing.T) {
	early := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for name, keys := range map[string][]any{
		"int":         {math.MinInt, -1, 0, 1, math.MaxInt},
		"int8":        {int8(-128), int8(0), int8(127)},
		"int16":       {int16(-300), int16(0), int16(300)},
		"int32":       {int32(-70_000), int32(0), int32(70_000)},
		"int64":       {int64(math.MinInt64), int64(0), int64(math.MaxInt64)},
		"uint":        {uint(0), uint(1), uint(math.MaxUint)},
		"uint8":       {uint8(0), uint8(1), uint8(255)},
		"uint16":      {uint16(0), uint16(1), uint16(65_535)},
		"uint32":      {uint32(0), uint32(1), uint32(math.MaxUint32)},
		"uint64":      {uint64(0), uint64(1), uint64(math.MaxUint64)},
		"uintptr":     {uintptr(0), uintptr(1), uintptr(2)},
		"float32":     {float32(math.NaN()), float32(-1.5), float32(0), float32(1.5)},
		"float64":     {math.NaN(), math.Inf(-1), 0.0, 1.5, math.Inf(1)},
		"string":      {"", "B", "a", "aa", "b"},
		"sop.UUID":    {sop.NilUUID, sop.UUID{15: 1}, sop.UUID{0: 1}},
		"google uuid": {uuid.Nil, uuid.UUID{15: 1}, uuid.UUID{0: 1}},
		"time":        {time.Time{}, early, early.Add(1)},
		"[]byte":      {[]byte{}, []byte{0}, []byte{0, 1}, []byte{1}},
		"[]string":    {[]string{}, []string{"a"}, []string{"a", "b"}, []string{"b"}},
		"[]int":       {[]int{}, []int{-1}, []int{1}, []int{1, 0}},
		"[]float64":   {[]float64{}, []float64{-1}, []float64{1}, []float64{1, 0}},
		"[]float32":   {[]float32{}, []float32{-1}, []float32{1}, []float32{1, 0}},
		"[]any":       {[]any{}, []any{1, "a"}, []any{1, "b"}, []any{2}},
		"Comparer":    {byLength(""), byLength("z"), byLength("aa")},
		"nil first":   {nil, struct{ A int }{1}, struct{ A int }{2}},
	} {
		t.Run(name, func(t *testing.T) {
			compare := CoerceComparer(keys[len(keys)-1])
			for i, x := range keys {
				for j, y := range keys {
					want := sign(i - j)
					if got := sign(Compare(x, y)); got != want {
						t.Errorf("Compare(%v, %v) = %d, want %d", x, y, got, want)
					}
					if got := sign(compare(x, y)); got != want {
						t.Errorf("CoerceComparer(%v, %v) = %d, want %d", x, y, got, want)
					}
				}
			}
		})
	}
}

// The first value decides the type. A value of another type counts as zero.
func TestCompareWithAnotherTypeCountsAsZero(t *testing.T) {
	for _, c := range []struct {
		x, y any
		want int
	}{{1, "a", 1}, {-1, "a", -1}, {0, "a", 0}, {"a", 1, 1}, {"", 1, 0}, {int64(5), 5, 1}, {[]int{1}, 1, 1}, {1, nil, 1}} {
		if got := sign(Compare(c.x, c.y)); got != c.want {
			t.Errorf("Compare(%#v, %#v) = %d, want %d", c.x, c.y, got, c.want)
		}
	}
}
