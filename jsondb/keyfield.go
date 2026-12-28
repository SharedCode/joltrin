package jsondb

import (
	"cmp"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/btree"
	"github.com/sharedcode/joltrin/v5/encoding"
)

// keyFieldComparer returns a comparer for one field of a map key. Like btree.CoerceComparer it picks
// the order from the type of sample, but it compares the values as the file stores them. A key read
// back has float64 for every number and text for UUIDs and times, and btree counts a value of another
// type as zero, so a Go caller with an int would find, and overwrite, the item of another key.
func keyFieldComparer(sample any) func(x, y any) int {
	compare := btree.CoerceComparer(storedValue(sample))
	return func(x, y any) int {
		return cmp.Or(compare(storedValue(x), storedValue(y)), compareWholeNumbers(x, y))
	}
}

// compareWholeNumbers tells apart whole numbers over 2^53, which can be the same float64.
func compareWholeNumbers(x, y any) int {
	switch x := x.(type) {
	case int:
		if y, ok := y.(int); ok {
			return cmp.Compare(x, y)
		}
	case int64:
		if y, ok := y.(int64); ok {
			return cmp.Compare(x, y)
		}
	case uint:
		if y, ok := y.(uint); ok {
			return cmp.Compare(x, y)
		}
	case uint64:
		if y, ok := y.(uint64); ok {
			return cmp.Compare(x, y)
		}
	}
	return 0
}

// storedValue returns v as it looks after it was saved as JSON and read back. A value JSON cannot
// hold comes back as it is: it never gets into a store, since the commit fails with the JSON error.
func storedValue(v any) any {
	switch v := v.(type) {
	case nil, string, float64, bool:
		return v
	case int:
		return float64(v)
	case int8:
		return float64(v)
	case int16:
		return float64(v)
	case int32:
		return float64(v)
	case int64:
		return float64(v)
	case uint:
		return float64(v)
	case uint8:
		return float64(v)
	case uint16:
		return float64(v)
	case uint32:
		return float64(v)
	case uint64:
		return float64(v)
	case float32:
		// JSON has the shortest text for it: 0.1, not 0.10000000149011612.
		f, _ := strconv.ParseFloat(strconv.FormatFloat(float64(v), 'g', -1, 32), 64)
		return f
	case sop.UUID:
		return v.String()
	case uuid.UUID:
		return v.String()
	case time.Time:
		return v.Format(time.RFC3339Nano)
	case []any:
		list := make([]any, len(v))
		for i := range v {
			list[i] = storedValue(v[i])
		}
		return list
	}
	b, err := encoding.DefaultMarshaler.Marshal(v)
	if err != nil {
		return v
	}
	var stored any
	if err := encoding.DefaultMarshaler.Unmarshal(b, &stored); err != nil {
		return v
	}
	return stored
}
