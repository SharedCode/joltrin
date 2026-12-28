package jsondb

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/database"
)

type celsius float64

var keyFieldTypes = map[string]func(i int) any{
	"int":       func(i int) any { return i - 20 },
	"int64":     func(i int) any { return int64(i) * 1_000_000 },
	"uint8":     func(i int) any { return uint8(i) },
	"float32":   func(i int) any { return float32(i) / 10 },
	"float64":   func(i int) any { return float64(i) / 10 },
	"string":    func(i int) any { return fmt.Sprint(i) },
	"sop.UUID":  func(i int) any { return sop.UUID{0: byte(i * 5), 15: 1} },
	"uuid.UUID": func(i int) any { return uuid.UUID{0: byte(i * 5), 15: 1} },
	"time":      func(i int) any { return time.Date(2026, 1, 1, 0, 0, i, i%3*1000, time.UTC) },
	"list":      func(i int) any { return []any{i % 3, i} },
	"[]int":     func(i int) any { return []int{i % 3, i} },
	"own type":  func(i int) any { return celsius(i) },
}

var keyFieldSpecs = map[string]string{
	"all fields": "",
	"ascending":  `{"index_fields":[{"field_name":"id","ascending_sort_order":true}]}`,
	"descending": `{"index_fields":[{"field_name":"id","ascending_sort_order":false}]}`,
}

const keyFieldItems = 50

// JSON has one number type and no UUID or time, so a key read back has other Go types than the
// key the caller looks for. The first step runs in its own process: the memory cache of this one
// would hand back the keys with their first types.
func TestMapKey_FindsItsKeysAfterARestart(t *testing.T) {
	dir := os.Getenv("JOLTRIN_KEYFIELD_DIR")
	writer := dir != ""
	if !writer {
		dir = t.TempDir()
		cmd := exec.Command(os.Args[0], "-test.run=^TestMapKey_FindsItsKeysAfterARestart$")
		cmd.Env = append(os.Environ(), "JOLTRIN_KEYFIELD_DIR="+dir)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("writer: %v\n%s", err, out)
		}
	}
	ctx := t.Context()
	db := sop.DatabaseOptions{StoresFolders: []string{dir}, CacheType: sop.InMemory}
	for typeName, newID := range keyFieldTypes {
		for specName, spec := range keyFieldSpecs {
			t.Run(typeName+" "+specName, func(t *testing.T) {
				tx, err := database.BeginTransaction(ctx, db, sop.ForWriting)
				if err != nil {
					t.Fatal(err)
				}
				name := typeName + " " + specName
				var b3 *JsonDBMapKey
				if writer {
					b3, err = NewJsonBtreeMapKey(ctx, db, sop.StoreOptions{Name: name, IsUnique: true, SlotLength: 4}, tx, spec)
				} else {
					b3, err = OpenJsonBtreeMapKey(ctx, db, name, tx)
				}
				if err != nil {
					t.Fatal(err)
				}
				wrong := 0
				for i := range keyFieldItems {
					key := map[string]any{"id": newID(i)}
					if !writer {
						if ok, err := b3.Find(ctx, key, false); err != nil {
							t.Fatal(err)
						} else if !ok {
							wrong++
						} else if v, err := b3.BtreeInterface.GetCurrentValue(ctx); err != nil || v != fmt.Sprint(i) {
							wrong++
						}
					}
					v := any(fmt.Sprint(i))
					if ok, err := b3.Upsert(ctx, []Item[map[string]any, any]{{Key: key, Value: &v}}); !ok || err != nil {
						t.Fatal(key, ok, err)
					}
				}
				if wrong > 0 {
					t.Errorf("%d of %d keys were not found or returned the value of another key", wrong, keyFieldItems)
				}
				if b3.Count() != keyFieldItems {
					t.Errorf("%d items after saving the same %d keys again", b3.Count(), keyFieldItems)
				}
				if err := tx.Commit(ctx); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// float64 holds whole numbers up to 2^53. Bigger ones must not become the same key.
func TestMapKey_BigNumbersStayDifferentKeys(t *testing.T) {
	spec := NewIndexSpecification([]IndexFieldSpecification{{FieldName: "id", AscendingSortOrder: true}})
	for _, x := range []map[string]any{{"id": int64(math.MaxInt64 - 1)}, {"id": int64(1<<53 + 0)}} {
		y := map[string]any{"id": x["id"].(int64) + 1}
		j := JsonDBMapKey{}
		if spec.Comparer(x, y) != -1 || spec.Comparer(y, x) != 1 || j.defaultComparer(x, y) != -1 || j.defaultComparer(y, x) != 1 {
			t.Errorf("%v and %v are not in order", x, y)
		}
	}
}

// Values JSON cannot write, and one it can write but not read back.
var notStorable = map[string]any{
	"chan":          make(chan int),
	"NaN":           math.NaN(),
	"infinity":      math.Inf(1),
	"float32 NaN":   float32(math.NaN()),
	"year 10000":    time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC),
	"list":          []any{1, make(chan int)},
	"map":           map[string]any{"a": make(chan int)},
	"slice":         []chan int{make(chan int)},
	"read back err": json.Number("1e999"),
}

func newKeyFieldStore(t *testing.T, spec string) (sop.DatabaseOptions, sop.Transaction, *JsonDBMapKey) {
	t.Helper()
	db := sop.DatabaseOptions{StoresFolders: []string{t.TempDir()}, CacheType: sop.InMemory}
	tx, err := database.BeginTransaction(t.Context(), db, sop.ForWriting)
	if err != nil {
		t.Fatal(err)
	}
	b3, err := NewJsonBtreeMapKey(t.Context(), db, sop.StoreOptions{Name: "s", IsUnique: true, SlotLength: 4}, tx, spec)
	if err != nil {
		t.Fatal(err)
	}
	return db, tx, b3
}

// The bad key is last in the batch. Nothing of the batch may be written, and the good items still commit.
func TestMapKey_KeyThatJSONCannotHoldIsRefusedBeforeAnyWrite(t *testing.T) {
	type items = []Item[map[string]any, any]
	for name, bad := range notStorable {
		for specName, spec := range keyFieldSpecs {
			t.Run(name+" "+specName, func(t *testing.T) {
				ctx := t.Context()
				db, tx, b3 := newKeyFieldStore(t, spec)
				old, changed := any("old"), any("changed")
				// The first lookup has the bad value, so it must not decide how the field is compared.
				if ok, err := b3.Find(ctx, map[string]any{"id": bad}, false); ok || err != nil {
					t.Fatalf("find in an empty store: %v, %v", ok, err)
				}
				for i := range 20 {
					if ok, err := b3.Add(ctx, items{{Key: map[string]any{"id": i}, Value: &old}}); !ok || err != nil {
						t.Fatal(ok, err)
					}
				}
				batch := items{{Key: map[string]any{"id": 100}, Value: &changed}, {Key: map[string]any{"id": bad}, Value: &changed}}
				known := items{{Key: map[string]any{"id": 0}, Value: &changed}, batch[1]}
				for op, call := range map[string]func() (bool, error){
					"Add":           func() (bool, error) { return b3.Add(ctx, batch) },
					"AddIfNotExist": func() (bool, error) { return b3.AddIfNotExist(ctx, batch) },
					"Upsert":        func() (bool, error) { return b3.Upsert(ctx, batch) },
					"Update":        func() (bool, error) { return b3.Update(ctx, known) },
					"UpdateKey":     func() (bool, error) { return b3.UpdateKey(ctx, known) },
					"UpdateCurrentKey": func() (bool, error) {
						if ok, err := b3.Find(ctx, known[0].Key, false); !ok || err != nil {
							t.Fatal(ok, err)
						}
						return b3.UpdateCurrentKey(ctx, batch[1])
					},
				} {
					if ok, err := call(); ok || err == nil || !strings.Contains(err.Error(), `field "id" cannot be stored`) {
						t.Errorf("%s returned %v, %v", op, ok, err)
					}
				}
				if ok, err := b3.Remove(ctx, []map[string]any{batch[1].Key}); ok || err != nil {
					t.Errorf("remove returned %v, %v", ok, err)
				}
				if err := tx.Commit(ctx); err != nil {
					t.Fatal(err)
				}

				tx, err := database.BeginTransaction(ctx, db, sop.ForReading)
				if err != nil {
					t.Fatal(err)
				}
				if b3, err = OpenJsonBtreeMapKey(ctx, db, "s", tx); err != nil {
					t.Fatal(err)
				}
				if b3.Count() != 20 {
					t.Errorf("%d items, want 20", b3.Count())
				}
				for i := range 20 {
					if ok, err := b3.Find(ctx, map[string]any{"id": i}, false); !ok || err != nil {
						t.Errorf("find %d: %v, %v", i, ok, err)
					} else if v, err := b3.BtreeInterface.GetCurrentValue(ctx); v != "old" || err != nil {
						t.Errorf("item %d is %v, %v", i, v, err)
					}
				}
				if err := tx.Commit(ctx); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestMapKey_StoredValueReturnsTheJSONError(t *testing.T) {
	for name, bad := range notStorable {
		if v, err := storedValue(bad); err == nil {
			t.Errorf("%s: got %v and no error", name, v)
		}
	}
}

// The answer must not depend on which values were compared first, also with a value JSON cannot hold.
func TestMapKey_FieldOrderDoesNotDependOnTheFirstValue(t *testing.T) {
	values := []any{-3, int64(0), uint8(2), 2.5, float32(7.5), int64(1<<53 + 1), math.NaN(), make(chan int)}
	for _, sample := range values {
		compare := keyFieldComparer(sample)
		for i, x := range values {
			for j, y := range values {
				want := cmp.Compare(min(i, 6), min(j, 6))
				if got := compare(x, y); got != want {
					t.Errorf("sample %v: compare(%v, %v) = %d, want %d", sample, x, y, got, want)
				}
			}
		}
	}
}

func BenchmarkIndexSpecificationComparer(b *testing.B) {
	spec := NewIndexSpecification([]IndexFieldSpecification{{FieldName: "region"}, {FieldName: "id"}})
	x, y := map[string]any{"region": "us", "id": 41.0}, map[string]any{"region": "us", "id": 42.0}
	b.ReportAllocs()
	for b.Loop() {
		spec.Comparer(x, y)
	}
}

func TestMapKey_EmptyValuesDoNotDecideTheOrder(t *testing.T) {
	compare := keyFieldComparer(math.NaN())
	if got := compare(nil, nil); got != 0 {
		t.Errorf("two empty values compare as %d", got)
	}
	if got := compare(9, 10); got != -1 {
		t.Errorf("9 and 10 compare as %d, want -1", got)
	}
}
