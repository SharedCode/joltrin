package jsondb

import (
	"cmp"
	"fmt"
	"math"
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
//
// A value that JSON cannot hold is never in a store. It goes after every value that can be, so a
// lookup with one finds nothing.
func keyFieldComparer(sample any) func(x, y any) int {
	var compare func(x, y any) int
	if s, err := storedValue(sample); err == nil {
		compare = btree.CoerceComparer(s)
	}
	return func(x, y any) int {
		storedX, errX := storedValue(x)
		storedY, errY := storedValue(y)
		switch {
		case errX != nil && errY != nil:
			return 0
		case errX != nil:
			return 1
		case errY != nil:
			return -1
		}
		if compare == nil {
			first := cmp.Or(storedX, storedY)
			if first == nil {
				return 0
			}
			compare = btree.CoerceComparer(first)
		}
		return cmp.Or(compare(storedX, storedY), compareWholeNumbers(x, y))
	}
}

// compareWholeNumbers tells apart whole numbers over 2^53, which can be the same float64. Types of 32
// bits and less never get that far.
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

// storedValue returns v as it looks after it was saved as JSON and read back, or an error when JSON
// cannot hold it.
func storedValue(v any) (any, error) {
	switch v := v.(type) {
	case nil, string, bool:
		return v, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("JSON has no number for %v", v)
		}
		return v, nil
	case int:
		return float64(v), nil
	case int8:
		return float64(v), nil
	case int16:
		return float64(v), nil
	case int32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case uint:
		return float64(v), nil
	case uint8:
		return float64(v), nil
	case uint16:
		return float64(v), nil
	case uint32:
		return float64(v), nil
	case uint64:
		return float64(v), nil
	case float32:
		// JSON has the shortest text for it: 0.1, not 0.10000000149011612.
		f, err := strconv.ParseFloat(strconv.FormatFloat(float64(v), 'g', -1, 32), 64)
		if err != nil {
			return nil, err
		}
		return storedValue(f)
	case sop.UUID:
		return v.String(), nil
	case uuid.UUID:
		return v.String(), nil
	case time.Time:
		text, err := v.MarshalText()
		if err != nil {
			return nil, err
		}
		return string(text), nil
	case []any:
		list := make([]any, len(v))
		for i := range v {
			var err error
			if list[i], err = storedValue(v[i]); err != nil {
				return nil, err
			}
		}
		return list, nil
	}
	b, err := encoding.DefaultMarshaler.Marshal(v)
	if err != nil {
		return nil, err
	}
	var stored any
	if err := encoding.DefaultMarshaler.Unmarshal(b, &stored); err != nil {
		return nil, err
	}
	return stored, nil
}
