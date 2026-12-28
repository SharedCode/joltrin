package common

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/cache"
	"github.com/sharedcode/joltrin/v5/common/mocks"
)

type deadCommit struct {
	tx   *Transaction
	node sop.Handle
	logs []sop.KeyValuePair[int, []byte]
}

// newDeadCommit has one updated node. Its new version is in the blob store, and the log ends at the last step.
func newDeadCommit(t *testing.T, logHandles bool) deadCommit {
	t.Helper()
	ctx, l2 := t.Context(), mocks.NewMockClient()
	d := deadCommit{tx: &Transaction{
		l2Cache: l2, l1Cache: cache.GetGlobalL1Cache(l2), blobStore: mocks.NewMockBlobStore(), registry: mocks.NewMockRegistry(false),
		logger: newTransactionLogger(mocks.NewMockTransactionLog(), true),
	}}
	d.node = sop.NewHandle(sop.NewUUID())
	fresh := d.node.AllocateID()
	if err := d.tx.registry.Add(ctx, []sop.RegistryPayload[sop.Handle]{{RegistryTable: "r", IDs: []sop.Handle{d.node}}}); err != nil {
		t.Fatal(err)
	}
	if err := d.tx.blobStore.Add(ctx, []sop.BlobsPayload[sop.KeyValuePair[sop.UUID, []byte]]{{BlobTable: "b", Blobs: []sop.KeyValuePair[sop.UUID, []byte]{
		{Key: d.node.GetActiveID(), Value: []byte("old")}, {Key: fresh, Value: []byte("new")},
	}}}); err != nil {
		t.Fatal(err)
	}
	switched := d.node
	switched.FlipActiveID()
	switched.Version++
	final := finalizeLog{First: sop.Tuple[[]sop.RegistryPayload[sop.UUID], []sop.BlobsPayload[sop.UUID]]{
		Second: []sop.BlobsPayload[sop.UUID]{{BlobTable: "b", Blobs: []sop.UUID{d.node.GetActiveID()}}},
	}}
	if logHandles {
		final.Updated = []sop.RegistryPayload[sop.Handle]{{RegistryTable: "r", IDs: []sop.Handle{switched}}}
	}
	d.logs = []sop.KeyValuePair[int, []byte]{
		{Key: commitUpdatedNodes, Value: toByteArray([]sop.BlobsPayload[sop.UUID]{{BlobTable: "b", Blobs: []sop.UUID{fresh}}})},
		{Key: finalizeCommit, Value: toByteArray(final)},
	}
	return d
}

func (d deadCommit) save(t *testing.T, h sop.Handle) {
	t.Helper()
	if err := d.tx.registry.Update(t.Context(), []sop.RegistryPayload[sop.Handle]{{RegistryTable: "r", IDs: []sop.Handle{h}}}); err != nil {
		t.Fatal(err)
	}
}

// recover runs the cleanup and returns what is left of the old and the new version of the node.
func (d deadCommit) recover(t *testing.T) (old, fresh string) {
	t.Helper()
	ctx := t.Context()
	if err := d.tx.logger.rollback(ctx, d.tx, sop.NewUUID(), d.logs); err != nil {
		t.Fatal(err)
	}
	o, _ := d.tx.blobStore.GetOne(ctx, "b", d.node.GetActiveID())
	n, _ := d.tx.blobStore.GetOne(ctx, "b", d.node.GetInActiveID())
	return string(o), string(n)
}

func TestCleanupKeepsTheVersionOfANodeThatIsInUse(t *testing.T) {
	switched := func(h sop.Handle) sop.Handle { h.FlipActiveID(); h.Version++; return h }
	t.Run("not switched yet", func(t *testing.T) {
		if old, fresh := newDeadCommit(t, true).recover(t); old != "old" || fresh != "" {
			t.Fatalf("old %q, new %q", old, fresh)
		}
	})
	t.Run("switched", func(t *testing.T) {
		d := newDeadCommit(t, true)
		d.save(t, switched(d.node))
		if old, fresh := d.recover(t); old != "" || fresh != "new" {
			t.Fatalf("old %q, new %q", old, fresh)
		}
	})
	t.Run("changed again by another transaction", func(t *testing.T) {
		d := newDeadCommit(t, true)
		h := switched(d.node)
		h.PhysicalIDA, h.PhysicalIDB, h.Version = sop.NewUUID(), sop.NewUUID(), h.Version+1
		d.save(t, h)
		if old, fresh := d.recover(t); old != "old" || fresh != "new" {
			t.Fatalf("nothing may be deleted: old %q, new %q", old, fresh)
		}
	})
	t.Run("log of an older version", func(t *testing.T) {
		d := newDeadCommit(t, false)
		d.save(t, switched(d.node))
		if old, fresh := d.recover(t); old != "old" || fresh != "new" {
			t.Fatalf("nothing may be deleted: old %q, new %q", old, fresh)
		}
	})
}

func TestCleanupWaitsWhileARootNodeIsLocked(t *testing.T) {
	ctx, d := t.Context(), newDeadCommit(t, true)
	root := sop.NewUUID()
	d.logs = []sop.KeyValuePair[int, []byte]{
		{Key: commitNewRootNodes, Value: toByteArray(sop.Tuple[[]sop.RegistryPayload[sop.UUID], []sop.BlobsPayload[sop.UUID]]{
			First:  []sop.RegistryPayload[sop.UUID]{{RegistryTable: "r", IDs: []sop.UUID{root}}},
			Second: []sop.BlobsPayload[sop.UUID]{{BlobTable: "b", Blobs: []sop.UUID{root}}},
		})},
		{Key: commitAddedNodes},
	}
	keys := d.tx.l2Cache.CreateLockKeys([]string{root.String()})
	if ok, _, err := d.tx.l2Cache.Lock(ctx, defaultLockDuration, keys); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := d.tx.logger.rollback(ctx, d.tx, sop.NewUUID(), d.logs); err == nil {
		t.Fatal("the cleanup went on while another transaction holds the root node")
	}
	if err := d.tx.l2Cache.Unlock(ctx, keys); err != nil {
		t.Fatal(err)
	}
	if err := d.tx.logger.rollback(ctx, d.tx, sop.NewUUID(), d.logs); err != nil {
		t.Fatal(err)
	}
}

// failingDualLock locks the keys, then fails like a lost connection at the check that follows.
type failingDualLock struct{ sop.L2Cache }

func (c failingDualLock) DualLock(ctx context.Context, d time.Duration, keys []*sop.LockKey) (bool, sop.UUID, error) {
	if ok, owner, err := c.L2Cache.Lock(ctx, d, keys); !ok || err != nil {
		return ok, owner, err
	}
	return false, sop.NilUUID, errors.New("connection lost")
}

func TestCleanupReleasesItsLocksOnlyWhenItCannotLockTheRootNodes(t *testing.T) {
	ctx, l2 := t.Context(), cache.NewL2InMemoryCache()
	root := sop.NewUUID()
	logs := []sop.KeyValuePair[int, []byte]{
		{Key: commitNewRootNodes, Value: toByteArray(sop.Tuple[[]sop.RegistryPayload[sop.UUID], []sop.BlobsPayload[sop.UUID]]{
			First:  []sop.RegistryPayload[sop.UUID]{{RegistryTable: "r", IDs: []sop.UUID{root}}},
			Second: []sop.BlobsPayload[sop.UUID]{{BlobTable: "b", Blobs: []sop.UUID{root}}},
		})},
		{Key: commitAddedNodes},
	}
	tl := newTransactionLogger(mocks.NewMockTransactionLog(), true)
	other := l2.CreateLockKeys([]string{root.String()})

	if _, _, err := tl.storesUsedSince(ctx, &Transaction{l2Cache: failingDualLock{l2}}, logs); err == nil {
		t.Fatal("the error of the lock is gone")
	}
	if ok, _, err := l2.DualLock(ctx, time.Minute, other); !ok || err != nil {
		t.Fatalf("the root node is still locked after the cleanup gave up: %v %v", ok, err)
	}

	if _, _, err := tl.storesUsedSince(ctx, &Transaction{l2Cache: l2}, logs); err == nil {
		t.Fatal("the cleanup went on while another transaction holds the root node")
	}
	if ok, err := l2.IsLocked(ctx, other); !ok || err != nil {
		t.Fatalf("the cleanup released the lock of another transaction: %v %v", ok, err)
	}
}

// Logs of older versions also list the value files that committed items use.
func TestCleanupKeepsTheValuesInALogOfAnOlderVersion(t *testing.T) {
	ctx, value := t.Context(), sop.NewUUID()
	listed := sop.BlobsPayload[sop.UUID]{BlobTable: "b", Blobs: []sop.UUID{value}}
	tracked := []sop.Tuple[bool, sop.BlobsPayload[sop.UUID]]{{Second: listed}}
	for _, c := range []struct {
		name string
		log  sop.KeyValuePair[int, []byte]
		left bool
	}{
		{"old, big value", sop.KeyValuePair[int, []byte]{Key: addActivelyPersistedItem, Value: toByteArray(listed)}, true},
		{"old, medium value", sop.KeyValuePair[int, []byte]{Key: commitTrackedItemsValues, Value: toByteArray(tracked)}, true},
		{"new, big value", sop.KeyValuePair[int, []byte]{Key: addActivelyPersistedItem, Value: toByteArray(newValuesLog{listed, true})}, false},
		{"new, medium value", sop.KeyValuePair[int, []byte]{Key: commitTrackedItemsValues, Value: toByteArray(toTrackedValuesLogs(tracked))}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newDeadCommit(t, true)
			if err := d.tx.blobStore.Add(ctx, []sop.BlobsPayload[sop.KeyValuePair[sop.UUID, []byte]]{{BlobTable: "b", Blobs: []sop.KeyValuePair[sop.UUID, []byte]{{Key: value, Value: []byte("v")}}}}); err != nil {
				t.Fatal(err)
			}
			logs := withoutOldValueLogs([]sop.KeyValuePair[int, []byte]{c.log})
			if err := d.tx.logger.rollback(ctx, d.tx, sop.NewUUID(), logs); err != nil {
				t.Fatal(err)
			}
			if got, _ := d.tx.blobStore.GetOne(ctx, "b", value); (len(got) > 0) != c.left {
				t.Errorf("value file left: %v, want %v", len(got) > 0, c.left)
			}
		})
	}
}

// allOrNoneStores fails an update when one of the stores is gone, like the one on disk.
type allOrNoneStores struct {
	sop.StoreRepository
	counts map[string]int64
}

func (r allOrNoneStores) Get(_ context.Context, names ...string) (found []sop.StoreInfo, _ error) {
	for _, n := range names {
		if _, ok := r.counts[n]; ok {
			found = append(found, sop.StoreInfo{Name: n})
		}
	}
	return found, nil
}

func (r allOrNoneStores) Update(_ context.Context, stores []sop.StoreInfo) ([]sop.StoreInfo, error) {
	for _, s := range stores {
		if _, ok := r.counts[s.Name]; !ok {
			return nil, errors.New("no store " + s.Name)
		}
	}
	for _, s := range stores {
		r.counts[s.Name] += s.CountDelta
	}
	return stores, nil
}

func TestCleanupPutsTheCountBackWhenAnotherStoreIsGone(t *testing.T) {
	l2, counts := mocks.NewMockClient(), map[string]int64{"left": 50}
	tx := &Transaction{l2Cache: l2, l1Cache: cache.GetGlobalL1Cache(l2), StoreRepository: allOrNoneStores{counts: counts}}
	tl := newTransactionLogger(mocks.NewMockTransactionLog(), true)
	err := tl.rollback(t.Context(), tx, sop.NewUUID(), []sop.KeyValuePair[int, []byte]{
		{Key: commitStoreInfo, Value: toByteArray(toStoreInfoLogs([]sop.StoreInfo{{Name: "gone", CountDelta: -7}, {Name: "left", CountDelta: -10}}))},
		{Key: beforeFinalize},
	})
	if err == nil {
		t.Error("nobody hears that a store is gone")
	}
	if counts["left"] != 40 {
		t.Errorf("the count is %d, want 40", counts["left"])
	}
}
