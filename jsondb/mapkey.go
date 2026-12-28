package jsondb

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/cel"
	"github.com/sharedcode/joltrin/v5/encoding"
)

// JsonDBMapKey wraps JsonDBAnyKey to support map[string]any keys with configurable index specifications.
type JsonDBMapKey struct {
	*JsonDBAnyKey[map[string]any, any]
	indexSpecification *IndexSpecification
	// defaultFields has every field seen in a key so far, sorted by name.
	defaultFields []mapKeyField
	celEvaluator  *cel.Evaluator
}

type mapKeyField struct {
	name string
	// compare is set from the first value seen for this field.
	compare func(a, b any) int
}

// proxyComparer is used for delayed construction of the comparer until store metadata is available.
func (j *JsonDBMapKey) proxyComparer(mapX map[string]any, mapY map[string]any) int {
	if j.celEvaluator != nil {
		res, err := j.celEvaluator.Evaluate(mapX, mapY)
		if err != nil {
			panic(err)
		}
		return res
	}
	if j.indexSpecification != nil {
		return j.indexSpecification.Comparer(mapX, mapY)
	}
	return j.defaultComparer(mapX, mapY)
}

// defaultComparer compares two flat maps field by field, in the order of the field names.
// A field that only one of them has counts too: otherwise two different keys look the same,
// and saving one overwrites the other.
func (j *JsonDBMapKey) defaultComparer(mapX map[string]any, mapY map[string]any) int {
	res, complete := j.compareDefaultFields(mapX, mapY)
	if !complete {
		j.addDefaultFields(mapX)
		j.addDefaultFields(mapY)
		res, _ = j.compareDefaultFields(mapX, mapY)
	}
	return res
}

// compareDefaultFields compares the fields in defaultFields. complete is false when a key has a field that is not in there.
func (j *JsonDBMapKey) compareDefaultFields(mapX, mapY map[string]any) (res int, complete bool) {
	// A missing field counts as the zero value. If that is the only difference, the key without it goes first.
	missing := 0
	seenX, seenY := 0, 0
	for i := range j.defaultFields {
		f := &j.defaultFields[i]
		x, inX := mapX[f.name]
		y, inY := mapY[f.name]
		if inX {
			seenX++
		}
		if inY {
			seenY++
		}
		if missing == 0 && inX != inY {
			missing = 1
			if inY {
				missing = -1
			}
		}
		if res != 0 || (x == nil && y == nil) {
			continue
		}
		if f.compare == nil {
			f.compare = keyFieldComparer(cmp.Or(x, y))
		}
		res = f.compare(x, y)
	}
	return cmp.Or(res, missing), seenX == len(mapX) && seenY == len(mapY)
}

func (j *JsonDBMapKey) addDefaultFields(key map[string]any) {
	for name := range key {
		i, found := slices.BinarySearchFunc(j.defaultFields, name, func(f mapKeyField, name string) int {
			return cmp.Compare(f.name, name)
		})
		if !found {
			j.defaultFields = slices.Insert(j.defaultFields, i, mapKeyField{name: name})
		}
	}
}

// NewJsonBtreeMapKey creates a schema-less JSON B-Tree using map[string]any keys and optional index spec.
// This function is fully interoperable with other language bindings and offers high performance.
func NewJsonBtreeMapKey(ctx context.Context, config sop.DatabaseOptions, so sop.StoreOptions, t sop.Transaction, indexSpecification string) (*JsonDBMapKey, error) {
	j := JsonDBMapKey{}

	// 1. Check for CEL expression in StoreOptions (highest priority)
	if so.CELexpression != "" {
		var err error
		j.celEvaluator, err = cel.NewEvaluator(so.Name, so.CELexpression)
		if err != nil {
			return nil, err
		}
	}

	// 2. Handle IndexSpecification argument
	if indexSpecification != "" {
		// Try to unmarshal as IndexSpecification
		var is IndexSpecification
		if err := encoding.DefaultMarshaler.Unmarshal([]byte(indexSpecification), &is); err == nil {
			j.indexSpecification = &is
			so.MapKeyIndexSpecification = indexSpecification
		} else {
			// If it fails to unmarshal, and no CEL expression was provided in options,
			// assume the string IS the CEL expression (legacy/convenience behavior)
			if so.CELexpression == "" {
				so.CELexpression = indexSpecification
				var err error
				j.celEvaluator, err = cel.NewEvaluator(so.Name, indexSpecification)
				if err != nil {
					return nil, err
				}
			}
		}
	}

	b3, err := NewJsonBtree[map[string]any, any](ctx, config, so, t, j.proxyComparer)
	if err != nil {
		return nil, err
	}

	j.JsonDBAnyKey = b3
	return &j, nil
}

// OpenJsonBtreeMapKey opens an existing schema-less JSON B-Tree and reconstructs its index specification.
func OpenJsonBtreeMapKey(ctx context.Context, config sop.DatabaseOptions, name string, t sop.Transaction) (*JsonDBMapKey, error) {
	j := JsonDBMapKey{}

	b3, err := OpenJsonBtree[map[string]any, any](ctx, config, name, t, j.proxyComparer)
	if err != nil {
		return nil, err
	}

	// Resurrect the Key index specification originally provided when creating B-tree.
	si := b3.GetStoreInfo()
	iss := si.MapKeyIndexSpecification
	if iss != "" {
		// Create the comparer from the IndexSpecification JSON string that defines the fields list comprising the index (on key) & their sort order.
		var is IndexSpecification
		if err := encoding.DefaultMarshaler.Unmarshal([]byte(iss), &is); err == nil {
			j.indexSpecification = &is
		} else {
			// Legacy support: If it fails to unmarshal as IndexSpecification, assume it is a CEL expression.
			// This handles cases where CEL expression was stored in MapKeyIndexSpecification in previous versions.
			if si.CELexpression == "" {
				j.celEvaluator, err = cel.NewEvaluator(si.Name, iss)
				if err != nil {
					return nil, err
				}
			}
		}
	}

	if si.CELexpression != "" {
		j.celEvaluator, err = cel.NewEvaluator(si.Name, si.CELexpression)
		if err != nil {
			return nil, err
		}
	}

	j.JsonDBAnyKey = b3
	return &j, nil
}

// OpenJsonBtreeMapKeyCursor opens a cursor wrapper for a given Btree. It opens it if it is not yet.
func OpenJsonBtreeMapKeyCursor(ctx context.Context, config sop.DatabaseOptions, name string, t sop.Transaction) (*JsonDBMapKey, error) {
	j := JsonDBMapKey{}

	b3, err := OpenJsonBtreeCursor[map[string]any, any](ctx, config, name, t, j.proxyComparer)
	if err != nil {
		return nil, err
	}

	// Resurrect the Key index specification originally provided when creating B-tree.
	si := b3.GetStoreInfo()
	iss := si.MapKeyIndexSpecification
	if iss != "" {
		// Create the comparer from the IndexSpecification JSON string that defines the fields list comprising the index (on key) & their sort order.
		var is IndexSpecification
		if err := encoding.DefaultMarshaler.Unmarshal([]byte(iss), &is); err == nil {
			j.indexSpecification = &is
		} else {
			// Legacy support: If it fails to unmarshal as IndexSpecification, assume it is a CEL expression.
			// This handles cases where CEL expression was stored in MapKeyIndexSpecification in previous versions.
			if si.CELexpression == "" {
				j.celEvaluator, err = cel.NewEvaluator(si.Name, iss)
				if err != nil {
					return nil, err
				}
			}
		}
	}

	if si.CELexpression != "" {
		j.celEvaluator, err = cel.NewEvaluator(si.Name, si.CELexpression)
		if err != nil {
			return nil, err
		}
	}

	j.JsonDBAnyKey = b3
	return &j, nil
}

// Add inserts items without duplicate checks. A key that JSON cannot hold is refused before any item is added.
func (j *JsonDBMapKey) Add(ctx context.Context, items []Item[map[string]any, any]) (bool, error) {
	if err := checkKeys(items...); err != nil {
		return false, err
	}
	return j.JsonDBAnyKey.Add(ctx, items)
}

// AddIfNotExist inserts items whose key does not exist yet, after the same key check as Add.
func (j *JsonDBMapKey) AddIfNotExist(ctx context.Context, items []Item[map[string]any, any]) (bool, error) {
	if err := checkKeys(items...); err != nil {
		return false, err
	}
	return j.JsonDBAnyKey.AddIfNotExist(ctx, items)
}

// Update replaces the values of the given keys, after the same key check as Add.
func (j *JsonDBMapKey) Update(ctx context.Context, items []Item[map[string]any, any]) (bool, error) {
	if err := checkKeys(items...); err != nil {
		return false, err
	}
	return j.JsonDBAnyKey.Update(ctx, items)
}

// UpdateKey replaces the keys of the items found with them, after the same key check as Add.
func (j *JsonDBMapKey) UpdateKey(ctx context.Context, items []Item[map[string]any, any]) (bool, error) {
	if err := checkKeys(items...); err != nil {
		return false, err
	}
	return j.JsonDBAnyKey.UpdateKey(ctx, items)
}

// UpdateCurrentKey replaces the key of the current item, after the same key check as Add.
func (j *JsonDBMapKey) UpdateCurrentKey(ctx context.Context, item Item[map[string]any, any]) (bool, error) {
	if err := checkKeys(item); err != nil {
		return false, err
	}
	return j.JsonDBAnyKey.UpdateCurrentKey(ctx, item)
}

// Upsert adds items or updates the ones that exist, after the same key check as Add.
func (j *JsonDBMapKey) Upsert(ctx context.Context, items []Item[map[string]any, any]) (bool, error) {
	if err := checkKeys(items...); err != nil {
		return false, err
	}
	return j.JsonDBAnyKey.Upsert(ctx, items)
}

func checkKeys(items ...Item[map[string]any, any]) error {
	for i := range items {
		for name, v := range items[i].Key {
			if _, err := storedValue(v); err != nil {
				return fmt.Errorf("map key field %q cannot be stored: %w", name, err)
			}
		}
	}
	return nil
}
