package btree

import (
	"bytes"
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/sharedcode/joltrin/v5"
)

// Comparer specifies how to compare this value against another value.
type Comparer interface {
	// Compare compares this object with the other and returns -1, 0, or 1.
	// -1 means this < other, 0 means equal, 1 means this > other.
	Compare(other any) int
}

// ComparerFunc allows providing a comparer function separate from the key object.
type ComparerFunc[TK Ordered] func(a TK, b TK) int

// Ordered constrains key types that can be stored in a Btree.
// It permits built-in ordered types, UUIDs, Comparer implementations, and any as a fallback.
type Ordered interface {
	cmp.Ordered | *Comparer | any
}

// Compare compares two values, handling common built-in types, UUIDs, time.Time,
// Comparer implementations, and finally falling back to string comparison.
// The type of anyX decides how: when anyY has another type, it counts as the zero value.
func Compare(anyX, anyY any) int {
	switch anyX.(type) {
	case int:
		return compareOrdered[int](anyX, anyY)
	case int8:
		return compareOrdered[int8](anyX, anyY)
	case int16:
		return compareOrdered[int16](anyX, anyY)
	case int32:
		return compareOrdered[int32](anyX, anyY)
	case int64:
		return compareOrdered[int64](anyX, anyY)
	case uint:
		return compareOrdered[uint](anyX, anyY)
	case uint8:
		return compareOrdered[uint8](anyX, anyY)
	case uint16:
		return compareOrdered[uint16](anyX, anyY)
	case uint32:
		return compareOrdered[uint32](anyX, anyY)
	case uint64:
		return compareOrdered[uint64](anyX, anyY)
	case uintptr:
		return compareOrdered[uintptr](anyX, anyY)
	case float32:
		return compareOrdered[float32](anyX, anyY)
	case float64:
		return compareOrdered[float64](anyX, anyY)
	case string:
		return compareOrdered[string](anyX, anyY)
	case uuid.UUID:
		return compareGoogleUUIDs(anyX, anyY)
	case sop.UUID:
		return compareUUIDs(anyX, anyY)
	case time.Time:
		return compareTimes(anyX, anyY)
	case []any:
		return compareAnySlices(anyX, anyY)
	case []byte:
		return compareBytes(anyX, anyY)
	case []string:
		return compareSlices[string](anyX, anyY)
	case []int:
		return compareSlices[int](anyX, anyY)
	case []float64:
		return compareSlices[float64](anyX, anyY)
	case []float32:
		return compareSlices[float32](anyX, anyY)
	default:
		return compareOthers(anyX, anyY)
	}
}

// CoerceComparer returns a type-appropriate comparer function for values similar to anyX.
// It specializes for common built-in types, UUIDs, time.Time, and Comparer implementations.
func CoerceComparer(anyX any) func(x, y any) int {
	switch anyX.(type) {
	case int:
		return compareOrdered[int]
	case int8:
		return compareOrdered[int8]
	case int16:
		return compareOrdered[int16]
	case int32:
		return compareOrdered[int32]
	case int64:
		return compareOrdered[int64]
	case uint:
		return compareOrdered[uint]
	case uint8:
		return compareOrdered[uint8]
	case uint16:
		return compareOrdered[uint16]
	case uint32:
		return compareOrdered[uint32]
	case uint64:
		return compareOrdered[uint64]
	case uintptr:
		return compareOrdered[uintptr]
	case float32:
		return compareOrdered[float32]
	case float64:
		return compareOrdered[float64]
	case string:
		return compareOrdered[string]
	case uuid.UUID:
		return compareGoogleUUIDs
	case sop.UUID:
		return compareUUIDs
	case time.Time:
		return compareTimes
	case []any:
		return compareAnySlices
	case []byte:
		return compareBytes
	case []string:
		return compareSlices[string]
	case []int:
		return compareSlices[int]
	case []float64:
		return compareSlices[float64]
	case []float32:
		return compareSlices[float32]
	default:
		return compareOthers
	}
}

// The functions below compare two values of one type. A value of another type counts as the zero value.

func compareOrdered[T cmp.Ordered](x, y any) int {
	x1, _ := x.(T)
	y1, _ := y.(T)
	return cmp.Compare(x1, y1)
}

func compareSlices[T cmp.Ordered](x, y any) int {
	x1, _ := x.([]T)
	y1, _ := y.([]T)
	return slices.Compare(x1, y1)
}

func compareAnySlices(x, y any) int {
	x1, _ := x.([]any)
	y1, _ := y.([]any)
	return slices.CompareFunc(x1, y1, Compare)
}

func compareBytes(x, y any) int {
	x1, _ := x.([]byte)
	y1, _ := y.([]byte)
	return bytes.Compare(x1, y1)
}

func compareUUIDs(x, y any) int {
	x1, _ := x.(sop.UUID)
	y1, _ := y.(sop.UUID)
	return x1.Compare(y1)
}

func compareGoogleUUIDs(x, y any) int {
	x1, _ := x.(uuid.UUID)
	y1, _ := y.(uuid.UUID)
	return bytes.Compare(x1[:], y1[:])
}

func compareTimes(x, y any) int {
	x1, _ := x.(time.Time)
	y1, _ := y.(time.Time)
	return x1.Compare(y1)
}

// compareOthers puts nil first, then uses the value's own Comparer, then compares as text.
func compareOthers(x, y any) int {
	switch {
	case x == nil && y == nil:
		return 0
	case x == nil:
		return -1
	case y == nil:
		return 1
	}
	if c, ok := x.(Comparer); ok {
		return c.Compare(y)
	}
	return cmp.Compare(fmt.Sprintf("%v", x), fmt.Sprintf("%v", y))
}

// IsPrimitive returns true if data type is primitive type.
func IsPrimitive[TK any]() bool {
	var zero TK
	if any(zero) == nil {
		return false
	}
	switch any(zero).(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, uintptr, float32,
		float64, string, uuid.UUID, sop.UUID, time.Time, []byte, []string, []int, []float64, []float32:
		return true
	default:
		return false
	}
}

// typedComparerFor returns the comparer the B-tree uses when no explicit one was given. When the
// key type is itself one of the built-in ordered types, sop.UUID or time.Time, it compares the values directly, which
// avoids boxing each key into an interface on every comparison. In that case every key has
// exactly that type, so the assertions below cannot fail.
//
// For every other key type, including interface key types such as any where each key can hold a
// different dynamic type, it falls back to CoerceComparer so the ordering is the same as before.
func typedComparerFor[TK Ordered](sample TK) ComparerFunc[TK] {
	if reflect.TypeFor[TK]().Kind() != reflect.Interface {
		if c := scalarComparer(sample); c != nil {
			return c
		}
	}
	boxed := CoerceComparer(sample)
	return func(a, b TK) int { return boxed(a, b) }
}

// scalarComparer returns a direct comparer when TK is exactly a built-in ordered type, sop.UUID or time.Time, else nil.
func scalarComparer[TK Ordered](sample TK) ComparerFunc[TK] {
	switch any(sample).(type) {
	case int:
		return func(a, b TK) int { return cmp.Compare(any(a).(int), any(b).(int)) }
	case int8:
		return func(a, b TK) int { return cmp.Compare(any(a).(int8), any(b).(int8)) }
	case int16:
		return func(a, b TK) int { return cmp.Compare(any(a).(int16), any(b).(int16)) }
	case int32:
		return func(a, b TK) int { return cmp.Compare(any(a).(int32), any(b).(int32)) }
	case int64:
		return func(a, b TK) int { return cmp.Compare(any(a).(int64), any(b).(int64)) }
	case uint:
		return func(a, b TK) int { return cmp.Compare(any(a).(uint), any(b).(uint)) }
	case uint8:
		return func(a, b TK) int { return cmp.Compare(any(a).(uint8), any(b).(uint8)) }
	case uint16:
		return func(a, b TK) int { return cmp.Compare(any(a).(uint16), any(b).(uint16)) }
	case uint32:
		return func(a, b TK) int { return cmp.Compare(any(a).(uint32), any(b).(uint32)) }
	case uint64:
		return func(a, b TK) int { return cmp.Compare(any(a).(uint64), any(b).(uint64)) }
	case uintptr:
		return func(a, b TK) int { return cmp.Compare(any(a).(uintptr), any(b).(uintptr)) }
	case float32:
		return func(a, b TK) int { return cmp.Compare(any(a).(float32), any(b).(float32)) }
	case float64:
		return func(a, b TK) int { return cmp.Compare(any(a).(float64), any(b).(float64)) }
	case string:
		return func(a, b TK) int { return cmp.Compare(any(a).(string), any(b).(string)) }
	case sop.UUID:
		return func(a, b TK) int { return any(a).(sop.UUID).Compare(any(b).(sop.UUID)) }
	case time.Time:
		return func(a, b TK) int { return any(a).(time.Time).Compare(any(b).(time.Time)) }
	}
	return nil
}
