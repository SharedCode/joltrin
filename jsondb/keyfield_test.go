package jsondb

import (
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

// The comparer cannot return an error, so the caller has to get it from the commit.
func TestMapKey_KeyThatJSONCannotHoldFailsTheCommit(t *testing.T) {
	ctx := t.Context()
	db := sop.DatabaseOptions{StoresFolders: []string{t.TempDir()}, CacheType: sop.InMemory}
	tx, err := database.BeginTransaction(ctx, db, sop.ForWriting)
	if err != nil {
		t.Fatal(err)
	}
	b3, err := NewJsonBtreeMapKey(ctx, db, sop.StoreOptions{Name: "s", IsUnique: true, SlotLength: 4}, tx, "")
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		v := any("v")
		if ok, err := b3.Add(ctx, []Item[map[string]any, any]{{Key: map[string]any{"id": make(chan int)}, Value: &v}}); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	if err := tx.Commit(ctx); err == nil || !strings.Contains(err.Error(), "unsupported type: chan int") {
		t.Errorf("commit returned %v, want the JSON error", err)
	}
}

func TestMapKey_NestedValueThatJSONCannotHoldFailsTheCommit(t *testing.T) {
	for name, id := range map[string]any{
		"list":  []any{1, make(chan int)},
		"map":   map[string]any{"a": make(chan int)},
		"slice": []chan int{make(chan int)},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			db := sop.DatabaseOptions{StoresFolders: []string{t.TempDir()}, CacheType: sop.InMemory}
			tx, err := database.BeginTransaction(ctx, db, sop.ForWriting)
			if err != nil {
				t.Fatal(err)
			}
			b3, err := NewJsonBtreeMapKey(ctx, db, sop.StoreOptions{Name: "s", IsUnique: true, SlotLength: 4}, tx, "")
			if err != nil {
				t.Fatal(err)
			}
			for i := range 3 {
				v := any("v")
				if ok, err := b3.Add(ctx, []Item[map[string]any, any]{{Key: map[string]any{"a": i, "id": id}, Value: &v}}); !ok || err != nil {
					t.Fatal(ok, err)
				}
			}
			if err := tx.Commit(ctx); err == nil || !strings.Contains(err.Error(), "unsupported type: chan int") {
				t.Errorf("commit returned %v, want the JSON error", err)
			}
		})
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
