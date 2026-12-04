// Package encoding provides pluggable marshal/unmarshal helpers used by SOP.
// JSON is the default, and helpers can pass through []byte values without copying.
package encoding

import (
	"encoding/json"
	"reflect"
)

// Marshaler defines methods to marshal/unmarshal values to/from byte slices.
type Marshaler interface {
	// Marshal encodes any object to a byte slice.
	Marshal(v any) ([]byte, error)
	// Unmarshal decodes data back into the provided object pointer.
	Unmarshal(data []byte, v any) error
}

// DefaultMarshaler is the package-wide default marshaler using JSON encoding.
var DefaultMarshaler = NewMarshaler()

// BlobMarshaler is used for blob payloads. It defaults to DefaultMarshaler but can be overridden.
var BlobMarshaler = DefaultMarshaler

type defaultMarshaler struct{}

// NewMarshaler returns a Marshaler implemented with the standard library JSON package.
// JSON is chosen as default for its streaming capabilities useful for large value payloads.
func NewMarshaler() Marshaler {
	return &defaultMarshaler{}
}

// Marshal encodes any object to a byte slice.
func (m defaultMarshaler) Marshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

// Unmarshal decodes a byte slice back to its object type.
func (m defaultMarshaler) Unmarshal(data []byte, v any) error {
	return json.Unmarshal(data, v)
}

// Marshal is a generic helper that marshals values and passes through byte slices without copying.
func Marshal[T any](v T) ([]byte, error) {
	rv := reflect.ValueOf(v)
	if rv.IsValid() && rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() == reflect.Uint8 {
		if rv.IsNil() {
			return nil, nil
		}
		ba := make([]byte, rv.Len())
		reflect.Copy(reflect.ValueOf(ba), rv)
		return ba, nil
	}
	if rv.IsValid() && rv.Kind() == reflect.Pointer && rv.Type().Elem().Kind() == reflect.Slice &&
		rv.Type().Elem().Elem().Kind() == reflect.Uint8 {
		if rv.IsNil() {
			return nil, nil
		}
		rv = rv.Elem()
		ba := make([]byte, rv.Len())
		reflect.Copy(reflect.ValueOf(ba), rv)
		return ba, nil
	}
	return BlobMarshaler.Marshal(v)
}

// Unmarshal is a generic helper that unmarshals values and passes through byte slices without copying.
func Unmarshal[T any](ba []byte, v *T) error {
	rv := reflect.ValueOf(v)
	if rv.IsValid() && rv.Kind() == reflect.Pointer && rv.Type().Elem().Kind() == reflect.Slice &&
		rv.Type().Elem().Elem().Kind() == reflect.Uint8 {
		dst := rv.Elem()
		if ba == nil {
			dst.SetZero()
			return nil
		}
		out := reflect.MakeSlice(dst.Type(), len(ba), len(ba))
		reflect.Copy(out, reflect.ValueOf(ba))
		dst.Set(out)
		return nil
	}
	return BlobMarshaler.Unmarshal(ba, v)
}
