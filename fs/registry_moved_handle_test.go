package fs

import (
	"encoding/binary"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/common/mocks"
)

// A small table, so slots collide often and records spill into a second file.
const testMod = 4

// collidingID returns the nth ID whose ideal place is slot 5 of block 3.
func collidingID(n uint64) sop.UUID {
	var id sop.UUID
	binary.BigEndian.PutUint64(id[:8], 3+n*testMod)
	binary.BigEndian.PutUint64(id[8:], 5)
	return id
}

func collidingRegistry(t *testing.T) *registryMap {
	t.Helper()
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "reg"), 0o755); err != nil {
		t.Fatal(err)
	}
	rt, err := NewReplicationTracker(t.Context(), []string{base}, false, mocks.NewMockClient())
	if err != nil {
		t.Fatal(err)
	}
	rm := newRegistryMap(true, testMod, rt, mocks.NewMockClient())
	t.Cleanup(func() { rm.close() })
	return rm
}

func handlesOf(hs ...sop.Handle) []sop.RegistryPayload[sop.Handle] {
	return []sop.RegistryPayload[sop.Handle]{{RegistryTable: "reg", IDs: hs}}
}

func idsOf(ids ...sop.UUID) []sop.RegistryPayload[sop.UUID] {
	return []sop.RegistryPayload[sop.UUID]{{RegistryTable: "reg", IDs: ids}}
}

func fetchOne(t *testing.T, rm *registryMap, id sop.UUID) []sop.Handle {
	t.Helper()
	got, err := rm.fetch(t.Context(), idsOf(id))
	if err != nil {
		t.Fatal(err)
	}
	return got[0].IDs
}

// Two IDs that hash to the same slot: the second lives elsewhere in the block.
// Deleting the first frees the slot, and the second must still be found there.
func TestRemoveFindsAHandleThatDidNotGetItsIdealSlot(t *testing.T) {
	rm := collidingRegistry(t)
	x, y := sop.NewHandle(collidingID(0)), sop.NewHandle(collidingID(1))
	if err := rm.add(t.Context(), handlesOf(x, y)); err != nil {
		t.Fatal(err)
	}
	if err := rm.remove(t.Context(), idsOf(x.LogicalID)); err != nil {
		t.Fatal(err)
	}
	if err := rm.remove(t.Context(), idsOf(y.LogicalID)); err != nil {
		t.Errorf("remove y: %v", err)
	}
	if got := fetchOne(t, rm, y.LogicalID); len(got) != 0 {
		t.Errorf("y is still there after its delete: %+v", got)
	}
}

func TestSetDoesNotLeaveAnOldCopyBehind(t *testing.T) {
	rm := collidingRegistry(t)
	x, y := sop.NewHandle(collidingID(0)), sop.NewHandle(collidingID(1))
	y.Version = 1
	if err := rm.add(t.Context(), handlesOf(x, y)); err != nil {
		t.Fatal(err)
	}
	if err := rm.remove(t.Context(), idsOf(x.LogicalID)); err != nil {
		t.Fatal(err)
	}
	y.Version = 2
	if err := rm.set(t.Context(), handlesOf(y)); err != nil {
		t.Fatal(err)
	}
	if got := fetchOne(t, rm, y.LogicalID); len(got) != 1 || got[0].Version != 2 {
		t.Errorf("after set: %+v, want version 2", got)
	}
	if err := rm.remove(t.Context(), idsOf(y.LogicalID)); err != nil {
		t.Fatal(err)
	}
	if got := fetchOne(t, rm, y.LogicalID); len(got) != 0 {
		t.Errorf("version %d came back after the delete", got[0].Version)
	}
}

// Random adds, updates and deletes against a plain map. Both must agree at every step.
func TestRegistryAgreesWithAMap(t *testing.T) {
	rm := collidingRegistry(t)
	rnd := rand.New(rand.NewPCG(1, 2))
	want := map[sop.UUID]int32{}
	var live []sop.UUID
	for step := range 4_000 {
		switch op := rnd.IntN(10); {
		case op < 5 || len(live) == 0:
			var id sop.UUID
			binary.BigEndian.PutUint64(id[:8], rnd.Uint64())
			binary.BigEndian.PutUint64(id[8:], rnd.Uint64())
			if err := rm.add(t.Context(), handlesOf(sop.NewHandle(id))); err != nil {
				t.Fatalf("step %d add: %v", step, err)
			}
			want[id] = 0
			live = append(live, id)
		case op < 8:
			h := sop.NewHandle(live[rnd.IntN(len(live))])
			h.Version = want[h.LogicalID] + 1
			if err := rm.set(t.Context(), handlesOf(h)); err != nil {
				t.Fatalf("step %d set: %v", step, err)
			}
			want[h.LogicalID] = h.Version
		default:
			i := rnd.IntN(len(live))
			id := live[i]
			if err := rm.remove(t.Context(), idsOf(id)); err != nil {
				t.Fatalf("step %d, %d handles, remove: %v", step, len(live), err)
			}
			if got := fetchOne(t, rm, id); len(got) != 0 {
				t.Fatalf("step %d, %d handles: version %d came back after the delete", step, len(live), got[0].Version)
			}
			live[i] = live[len(live)-1]
			live = live[:len(live)-1]
			delete(want, id)
		}
	}
	for id, v := range want {
		if got := fetchOne(t, rm, id); len(got) != 1 || got[0].Version != v {
			t.Fatalf("%s: got %+v, want version %d", id, got, v)
		}
	}
}
