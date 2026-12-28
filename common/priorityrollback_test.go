package common

import (
	"context"
	"testing"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/common/mocks"
)

type onePriorityLog struct {
	sop.TransactionPriorityLog
	tid     sop.UUID
	handles []sop.RegistryPayload[sop.Handle]
	removed *bool
}

func (p onePriorityLog) GetBatch(context.Context, int) ([]sop.KeyValuePair[sop.UUID, []sop.RegistryPayload[sop.Handle]], error) {
	if *p.removed {
		return nil, nil
	}
	return []sop.KeyValuePair[sop.UUID, []sop.RegistryPayload[sop.Handle]]{{Key: p.tid, Value: p.handles}}, nil
}

func (p onePriorityLog) Remove(context.Context, sop.UUID) error { *p.removed = true; return nil }

type priorityLogOf struct {
	sop.TransactionLog
	pl sop.TransactionPriorityLog
}

func (l priorityLogOf) PriorityLog() sop.TransactionPriorityLog { return l.pl }

// diskLikeRegistry answers like the registry on disk: without the handles that are gone.
type diskLikeRegistry struct {
	sop.Registry
	handles map[sop.UUID]sop.Handle
}

func (r diskLikeRegistry) Get(_ context.Context, asked []sop.RegistryPayload[sop.UUID]) (found []sop.RegistryPayload[sop.Handle], _ error) {
	for _, a := range asked {
		f := sop.RegistryPayload[sop.Handle]{RegistryTable: a.RegistryTable}
		for _, id := range a.IDs {
			if h, ok := r.handles[id]; ok {
				f.IDs = append(f.IDs, h)
			}
		}
		found = append(found, f)
	}
	return found, nil
}

func (r diskLikeRegistry) UpdateNoLocks(_ context.Context, _ bool, stores []sop.RegistryPayload[sop.Handle]) error {
	for _, s := range stores {
		for _, h := range s.IDs {
			r.handles[h.LogicalID] = h
		}
	}
	return nil
}

func TestPriorityRollbackWhenANodeIsGone(t *testing.T) {
	ctx, l2 := t.Context(), mocks.NewMockClient()
	handle := func(version int32) sop.Handle { h := sop.NewHandle(sop.NewUUID()); h.Version = version; return h }
	gone, left, dropped := handle(3), handle(7), handle(5)
	stores := mocks.NewMockStoreRepository()
	si := sop.NewStoreInfo(sop.StoreOptions{Name: "items", SlotLength: 4})
	if err := stores.Add(ctx, *si); err != nil {
		t.Fatal(err)
	}
	half := left
	half.Version++
	registry := diskLikeRegistry{handles: map[sop.UUID]sop.Handle{left.LogicalID: half}}
	removed := false
	tl := newTransactionLogger(priorityLogOf{mocks.NewMockTransactionLog(), onePriorityLog{
		tid: sop.NewUUID(), removed: &removed,
		handles: []sop.RegistryPayload[sop.Handle]{
			{RegistryTable: si.RegistryTable, IDs: []sop.Handle{gone, left}},
			{RegistryTable: "a store that was deleted", IDs: []sop.Handle{dropped}},
		},
	}}, true)

	if _, err := tl.doPriorityRollbacks(ctx, &Transaction{l2Cache: l2, registry: registry, StoreRepository: stores}); err != nil {
		t.Fatal(err)
	}
	if !removed {
		t.Error("the priority log is still there")
	}
	if got := registry.handles[left.LogicalID]; got.Version != left.Version {
		t.Errorf("the node is at version %d, want %d", got.Version, left.Version)
	}
	if _, ok := registry.handles[gone.LogicalID]; !ok {
		t.Error("a lost node of a store that exists was not put back")
	}
	if _, ok := registry.handles[dropped.LogicalID]; ok {
		t.Error("a node of the deleted store is back")
	}
}
