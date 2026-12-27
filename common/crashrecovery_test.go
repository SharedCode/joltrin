package common

import (
	"testing"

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
