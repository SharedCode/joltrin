package common

import (
	"context"
	"slices"

	"github.com/sharedcode/joltrin/v5"
)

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
