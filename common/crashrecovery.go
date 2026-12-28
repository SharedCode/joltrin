package common

import (
	"context"
	"errors"
	"slices"

	"github.com/sharedcode/joltrin/v5"
)

// finalizeLog is what the finalizeCommit step logs. A log of an older version has no Updated.
type finalizeLog struct {
	// First is what the commit replaced: registry IDs and node blobs.
	First sop.Tuple[[]sop.RegistryPayload[sop.UUID], []sop.BlobsPayload[sop.UUID]]
	// Second is the values that the commit replaced.
	Second []sop.Tuple[bool, sop.BlobsPayload[sop.UUID]]
	// Updated is the handles of the updated nodes as the commit writes them.
	Updated []sop.RegistryPayload[sop.Handle] `json:",omitempty"`
}

// storeInfoLog also logs CountDelta, which StoreInfo leaves out of its JSON.
type storeInfoLog struct {
	sop.StoreInfo
	CountDelta int64 `json:"LoggedCountDelta"`
}

func toStoreInfoLogs(stores []sop.StoreInfo) []storeInfoLog {
	logs := make([]storeInfoLog, len(stores))
	for i := range stores {
		logs[i] = storeInfoLog{StoreInfo: stores[i], CountDelta: stores[i].CountDelta}
	}
	return logs
}

// newValuesLog is what the addActivelyPersistedItem step logs: value files that no commit uses yet.
type newValuesLog struct {
	sop.BlobsPayload[sop.UUID]
	OnlyNew bool
}

// trackedValuesLog is the same for the commitTrackedItemsValues step.
type trackedValuesLog struct {
	sop.Tuple[bool, sop.BlobsPayload[sop.UUID]]
	OnlyNew bool
}

func toNewValuesLog(values *sop.BlobsPayload[sop.KeyValuePair[sop.UUID, []byte]]) []byte {
	return toByteArray(newValuesLog{toStruct[sop.BlobsPayload[sop.UUID]](extractRequestPayloadIDs(values)), true})
}

func toTrackedValuesLogs(values []sop.Tuple[bool, sop.BlobsPayload[sop.UUID]]) []trackedValuesLog {
	logs := make([]trackedValuesLog, len(values))
	for i := range values {
		logs[i] = trackedValuesLog{values[i], true}
	}
	return logs
}

// withoutOldValueLogs empties the value steps in a log of an older version. Those also list the files
// of committed values, so deleting them loses data. A file that stays behind only takes space.
func withoutOldValueLogs(logs []sop.KeyValuePair[int, []byte]) []sop.KeyValuePair[int, []byte] {
	logs = slices.Clone(logs)
	for i := range logs {
		switch logs[i].Key {
		case addActivelyPersistedItem:
			if !toStruct[newValuesLog](logs[i].Value).OnlyNew {
				logs[i].Value = nil
			}
		case commitTrackedItemsValues:
			if slices.ContainsFunc(toStruct[[]trackedValuesLog](logs[i].Value), func(v trackedValuesLog) bool { return !v.OnlyNew }) {
				logs[i].Value = nil
			}
		}
	}
	return logs
}

type finalStep int

const (
	finalStepNotDone finalStep = iota
	finalStepDone
	finalStepUnknown
)

// finalStep tells if a transaction that died around its last step had switched its updated nodes over.
func (tl *transactionLog) finalStep(ctx context.Context, t *Transaction, logs []sop.KeyValuePair[int, []byte]) finalStep {
	last := logs[len(logs)-1]
	if last.Key != finalizeCommit || last.Value == nil || !hasUpdatedNodes(logs) {
		return finalStepNotDone
	}
	logged := toStruct[finalizeLog](last.Value).Updated
	if len(logged) == 0 {
		return finalStepUnknown
	}
	current, err := t.registry.Get(ctx, sop.ExtractLogicalIDs(logged))
	if err != nil {
		return finalStepUnknown
	}
	now := make(map[sop.UUID]sop.Handle)
	for i := range current {
		for _, h := range current[i].IDs {
			now[h.LogicalID] = h
		}
	}
	var done, notDone bool
	for i := range logged {
		for _, h := range logged[i].IDs {
			switch c := now[h.LogicalID]; {
			case c.LogicalID.IsNil():
				return finalStepUnknown
			case c.GetActiveID() == h.GetActiveID():
				done = true
			case c.Version < h.Version:
				notDone = true
			default:
				// Someone changed the node since.
				return finalStepUnknown
			}
		}
	}
	switch {
	case done && notDone:
		return finalStepUnknown
	case done:
		return finalStepDone
	default:
		return finalStepNotDone
	}
}

func hasUpdatedNodes(logs []sop.KeyValuePair[int, []byte]) bool {
	return slices.ContainsFunc(logs, func(l sop.KeyValuePair[int, []byte]) bool {
		return l.Key == commitUpdatedNodes && l.Value != nil && len(toStruct[[]sop.BlobsPayload[sop.UUID]](l.Value)) > 0
	})
}

// storesUsedSince returns the registry and blob tables of the stores whose first root node the dead
// transaction made and that others have written to since. Their nodes are no longer only its own.
// The root nodes stay locked until unlock is called, so that nobody starts to use them meanwhile.
func (tl *transactionLog) storesUsedSince(ctx context.Context, t *Transaction, logs []sop.KeyValuePair[int, []byte]) (inUse map[string]bool, unlock func(), err error) {
	unlock = func() {}
	if logs[len(logs)-1].Key <= commitNewRootNodes {
		return nil, unlock, nil
	}
	var roots sop.Tuple[[]sop.RegistryPayload[sop.UUID], []sop.BlobsPayload[sop.UUID]]
	for i := range logs {
		if logs[i].Key == commitNewRootNodes && logs[i].Value != nil {
			roots = toStruct[sop.Tuple[[]sop.RegistryPayload[sop.UUID], []sop.BlobsPayload[sop.UUID]]](logs[i].Value)
		}
	}
	if len(roots.First) == 0 {
		return nil, unlock, nil
	}
	var names []string
	for i := range roots.First {
		for _, id := range roots.First[i].IDs {
			names = append(names, id.String())
		}
	}
	keys := t.l2Cache.CreateLockKeys(names)
	if ok, _, err := t.l2Cache.DualLock(ctx, defaultLockDuration, keys); err != nil || !ok {
		// It may have locked some of them. Release only those, the rest can belong to others.
		if owned := slices.DeleteFunc(keys, func(k *sop.LockKey) bool { return !k.IsLockOwner }); len(owned) > 0 {
			t.l2Cache.Unlock(ctx, owned)
		}
		if err == nil {
			err = errors.New("root nodes of a dead transaction are locked by another")
		}
		return nil, unlock, err
	}
	unlock = func() { t.l2Cache.Unlock(ctx, keys) }

	handles, err := t.registry.Get(ctx, roots.First)
	if err != nil {
		unlock()
		return nil, func() {}, err
	}
	inUse = make(map[string]bool)
	for i := range handles {
		for _, h := range handles[i].IDs {
			if h.Version > 0 || h.WorkInProgressTimestamp > 0 {
				inUse[handles[i].RegistryTable] = true
				inUse[roots.Second[i].BlobTable] = true
			}
		}
	}
	return inUse, unlock, nil
}

func withoutStores(nodes sop.Tuple[[]sop.RegistryPayload[sop.UUID], []sop.BlobsPayload[sop.UUID]], inUse map[string]bool) sop.Tuple[[]sop.RegistryPayload[sop.UUID], []sop.BlobsPayload[sop.UUID]] {
	nodes.First = slices.DeleteFunc(nodes.First, func(v sop.RegistryPayload[sop.UUID]) bool { return inUse[v.RegistryTable] })
	nodes.Second = slices.DeleteFunc(nodes.Second, func(v sop.BlobsPayload[sop.UUID]) bool { return inUse[v.BlobTable] })
	return nodes
}

// ofExistingStores leaves out the handles of stores that were deleted since. Writing those back would
// make the registry file of the deleted store again.
func (t *Transaction) ofExistingStores(ctx context.Context, handles []sop.RegistryPayload[sop.Handle]) ([]sop.RegistryPayload[sop.Handle], error) {
	names, err := t.StoreRepository.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	stores, err := t.StoreRepository.Get(ctx, names...)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(handles), func(h sop.RegistryPayload[sop.Handle]) bool {
		return !slices.ContainsFunc(stores, func(si sop.StoreInfo) bool { return si.RegistryTable == h.RegistryTable })
	}), nil
}

// withoutReplacedStores leaves out the stores that were deleted since and have a new one with the same name.
func (t *Transaction) withoutReplacedStores(ctx context.Context, logged []sop.StoreInfo) ([]sop.StoreInfo, error) {
	if len(logged) == 0 {
		return nil, nil
	}
	names := make([]string, len(logged))
	for i := range logged {
		names[i] = logged[i].Name
	}
	stores, err := t.StoreRepository.Get(ctx, names...)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(logged, func(l sop.StoreInfo) bool {
		return slices.ContainsFunc(stores, func(si sop.StoreInfo) bool { return si.Name == l.Name && si.RootNodeID != l.RootNodeID })
	}), nil
}
