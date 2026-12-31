package infs

import (
	"context"
	"fmt"
	log "log/slog"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/cache"
	"github.com/sharedcode/joltrin/v5/common"
	"github.com/sharedcode/joltrin/v5/encryption"
	"github.com/sharedcode/joltrin/v5/fs"
)

// NewTransaction is a convenience function to create an enduser facing transaction object that wraps the two phase commit transaction.
func NewTransaction(ctx context.Context, config sop.TransactionOptions) (sop.Transaction, error) {
	log.Debug("NewTransaction called")
	twoPT, err := NewTwoPhaseCommitTransaction(ctx, config)
	if err != nil {
		return nil, err
	}
	return sop.NewTransaction(config.Mode, twoPT)
}

// NewTwoPhaseCommitTransaction will instantiate a transaction object for writing(forWriting=true)
// or for reading(forWriting=false). Pass in -1 on maxTime to default to 15 minutes of max "commit" duration.
//
// Timeout semantics: the commit ends when the earlier of ctx deadline or maxTime is reached.
// Locks use maxTime as TTL so they are bounded even if ctx is canceled. If you want replication/log
// cleanup to finish under the same budget, set ctx.Deadline to at least maxTime plus a small grace period.
func NewTwoPhaseCommitTransaction(ctx context.Context, config sop.TransactionOptions) (sop.TwoPhaseCommitTransaction, error) {
	log.Debug("NewTwoPhaseCommitTransaction called")
	cache := sop.GetL2Cache(config)
	if cache == nil {
		return nil, fmt.Errorf("can't create L2 Cache, please ensure that an L2 Cache Factory for type %v is registered", config.CacheType)
	}
	if err := fs.CheckEncryption(config.StoresFolders, config.Encryption); err != nil {
		return nil, err
	}
	fio := fs.NewFileIO()
	var folder string
	if len(config.StoresFolders) > 0 {
		folder = config.StoresFolders[0]
	}
	replicationTracker, err := fs.NewReplicationTracker(ctx, []string{folder}, false, cache)
	if err != nil {
		return nil, err
	}
	mbsf := fs.NewManageStoreFolder(fio)
	sr, err := fs.NewStoreRepository(ctx, replicationTracker, mbsf, cache, config.RegistryHashModValue)
	if err != nil {
		return nil, err
	}

	// Override with the read registry hash mod value (if there is).
	if i, err := sr.GetRegistryHashModValue(ctx); err != nil {
		return nil, err
	} else if i > 0 {
		config.RegistryHashModValue = i
	}

	tl := fs.NewTransactionLog(cache, replicationTracker)
	bs, dataCache := encrypted(fs.NewBlobStore(folder, nil, nil), cache, config.Encryption)
	t, err := common.NewTwoPhaseCommitTransaction(config.Mode, config.MaxTime,
		bs, sr, fs.NewRegistry(config.Mode == sop.ForWriting,
			config.RegistryHashModValue, replicationTracker, cache), dataCache, tl)

	// Tell Replication Tracker to use transaction ID as ID when locking registry handle record's file sector during writes.
	replicationTracker.SetTransactionID(t.GetID())
	return t, err
}

// encrypted wraps what gets nodes and values. Registry, store info and logs hold IDs and settings, no items.
func encrypted(bs sop.BlobStore, l2c sop.L2Cache, keys *encryption.KeyRing) (sop.BlobStore, sop.L2Cache) {
	if keys == nil {
		return bs, l2c
	}
	return fs.NewEncryptedBlobStore(bs, keys), cache.NewL2EncryptedCache(l2c, keys)
}

// NewTransactionWithReplication creates a transaction that supports replication via SOP's replication on StoreRepository & Registry,
// and Erasure Coding on the Blob Store.
func NewTransactionWithReplication(ctx context.Context, config sop.TransactionOptions) (sop.Transaction, error) {
	log.Debug("NewTransactionWithReplication called")
	twoPT, err := NewTwoPhaseCommitTransactionWithReplication(ctx, config)
	if err != nil {
		return nil, err
	}
	return sop.NewTransaction(config.Mode, twoPT)
}

// NewTwoPhaseCommitTransactionWithReplication creates a two-phase commit transaction with replication enabled.
//
// Timeout semantics: see NewTwoPhaseCommitTransaction for guidance on ctx.Deadline vs maxTime and lock TTLs.
// Returns sop.TwoPhaseCommitTransaction to allow integration with custom application transactions requiring direct access to SOP's API.
func NewTwoPhaseCommitTransactionWithReplication(ctx context.Context, config sop.TransactionOptions) (sop.TwoPhaseCommitTransaction, error) {
	log.Debug("NewTwoPhaseCommitTransactionWithReplication called")
	if len(config.StoresFolders) == 0 {
		return nil, fmt.Errorf("config.StoresFolders can't be empty")
	}

	fio := fs.NewFileIO()
	cache := sop.GetL2Cache(config)
	if cache == nil {
		return nil, fmt.Errorf("can't create L2 Cache, please ensure that an L2 Cache Factory for type %v is registered", config.CacheType)
	}

	if err := fs.CheckEncryption(config.StoresFolders, config.Encryption); err != nil {
		return nil, err
	}

	// We support having no replication on Registry based on StoresFolders specified paths.
	// Two will enable replication, one will not.
	isReplicated := len(config.StoresFolders) >= 2
	replicationTracker, err := fs.NewReplicationTracker(ctx, config.StoresFolders, isReplicated, cache)
	if err != nil {
		return nil, err
	}

	mbsf := fs.NewManageStoreFolder(fio)
	sr, err := fs.NewStoreRepository(ctx, replicationTracker, mbsf, cache, config.RegistryHashModValue)
	if err != nil {
		return nil, err
	}

	// Override with the read registry hash mod value (if there is).
	if i, err := sr.GetRegistryHashModValue(ctx); err != nil {
		return nil, err
	} else if i > 0 {
		config.RegistryHashModValue = i
	}

	tl := fs.NewTransactionLog(cache, replicationTracker)

	bs, err := fs.NewBlobStoreWithEC(nil, fio, config.ErasureConfig)
	if err != nil {
		return nil, err
	}

	bs, dataCache := encrypted(bs, cache, config.Encryption)
	t, err := common.NewTwoPhaseCommitTransaction(config.Mode, config.MaxTime, bs, sr,
		fs.NewRegistry(config.Mode == sop.ForWriting, config.RegistryHashModValue, replicationTracker, cache), dataCache, tl)
	t.HandleReplicationRelatedError = replicationTracker.HandleReplicationRelatedError

	// Tell Replication Tracker to use transaction ID as ID when locking registry handle record's file sector during writes.
	replicationTracker.SetTransactionID(t.GetID())
	return t, err
}
