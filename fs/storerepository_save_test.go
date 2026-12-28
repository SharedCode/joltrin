package fs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/common/mocks"
)

func savedStore(t *testing.T, base, name string) sop.StoreInfo {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(base, name, StoreInfoFilename))
	if err != nil {
		t.Fatal(err)
	}
	var si sop.StoreInfo
	if err := json.Unmarshal(data, &si); err != nil {
		t.Fatalf("%v in %s", err, data)
	}
	return si
}

func repositoryWith(t *testing.T, stores ...sop.StoreInfo) (*StoreRepository, string) {
	t.Helper()
	base := t.TempDir()
	cache := mocks.NewMockClient()
	rt, err := NewReplicationTracker(t.Context(), []string{base}, false, cache)
	if err != nil {
		t.Fatal(err)
	}
	sr, err := NewStoreRepository(t.Context(), rt, nil, cache, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := sr.Add(t.Context(), stores...); err != nil {
		t.Fatal(err)
	}
	return sr, base
}

func TestUpdateChangesOnlyCountAndTimestamp(t *testing.T) {
	for _, name := range []string{"orders", "count", "timestamp"} {
		t.Run(name, func(t *testing.T) {
			before := *sop.NewStoreInfo(sop.StoreOptions{Name: name, SlotLength: 500, Description: "timestamp"})
			before.Count = 10
			sr, base := repositoryWith(t, before)
			change := before
			change.CountDelta, change.Timestamp = 5, 77
			if _, err := sr.Update(t.Context(), []sop.StoreInfo{change}); err != nil {
				t.Fatal(err)
			}
			got := savedStore(t, base, name)
			if got.Count != 15 || got.Timestamp != 77 || got.SlotLength != 500 || got.Name != name || got.RootNodeID != before.RootNodeID {
				t.Errorf("count %d, timestamp %d, slot length %d, name %q", got.Count, got.Timestamp, got.SlotLength, got.Name)
			}
		})
	}
}

// The second store cannot be written, so the first one gets its old numbers back.
func TestFailedUpdatePutsTheFirstStoreBack(t *testing.T) {
	a := *sop.NewStoreInfo(sop.StoreOptions{Name: "a", SlotLength: 500})
	b := *sop.NewStoreInfo(sop.StoreOptions{Name: "b", SlotLength: 500})
	a.Count, a.Timestamp = 10, 1
	sr, base := repositoryWith(t, a, b)
	a.CountDelta, a.Timestamp = 5, 77
	b.NeedsMetaDataSave = true
	b.CustomData = map[string]any{"broken": func() {}}
	if _, err := sr.Update(context.Background(), []sop.StoreInfo{a, b}); err == nil || !strings.Contains(err.Error(), "unsupported type") {
		t.Fatalf("got %v", err)
	}
	if got := savedStore(t, base, "a"); got.Count != 10 || got.Timestamp != 1 {
		t.Errorf("count %d, timestamp %d, want 10 and 1", got.Count, got.Timestamp)
	}
}

// After a full write the caller's store says so too, and the next update only patches the two numbers.
func TestUpdateClearsNeedsMetaDataSaveForTheCaller(t *testing.T) {
	si := *sop.NewStoreInfo(sop.StoreOptions{Name: "orders", SlotLength: 500})
	sr, base := repositoryWith(t, si)
	si.CountDelta, si.Description, si.NeedsMetaDataSave = 1, "new text", true
	stores := []sop.StoreInfo{si}
	updated, err := sr.Update(t.Context(), stores)
	if err != nil {
		t.Fatal(err)
	}
	if stores[0].NeedsMetaDataSave || updated[0].NeedsMetaDataSave {
		t.Error("the store still asks for a full write")
	}
	if got := savedStore(t, base, "orders"); got.Description != "new text" || got.Count != 1 {
		t.Errorf("description %q, count %d", got.Description, got.Count)
	}
}
