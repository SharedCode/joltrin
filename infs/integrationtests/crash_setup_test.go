//go:build crash
// +build crash

package integrationtests

import (
	"context"
	"time"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/common"
	"github.com/sharedcode/joltrin/v5/fs"
)

// newTxOn makes a transaction on one folder the way infs does: each one has its own replication
// tracker, store repository, registry and log. Only the cache and the disk are shared.
func newTxOn(ctx context.Context, folder string, l2 sop.L2Cache, mode sop.TransactionMode) (sop.Transaction, error) {
	tracker, err := fs.NewReplicationTracker(ctx, []string{folder}, false, l2)
	if err != nil {
		return nil, err
	}
	sr, err := fs.NewStoreRepository(ctx, tracker, fs.NewManageStoreFolder(fs.NewFileIO()), l2, 10)
	if err != nil {
		return nil, err
	}
	twoPC, err := common.NewTwoPhaseCommitTransaction(mode, time.Minute*15, fs.NewBlobStore(folder, nil, nil), sr,
		fs.NewRegistry(mode == sop.ForWriting, 10, tracker, l2), l2, fs.NewTransactionLog(l2, tracker))
	if err != nil {
		return nil, err
	}
	twoPC.HandleReplicationRelatedError = tracker.HandleReplicationRelatedError
	tracker.SetTransactionID(twoPC.GetID())
	return sop.NewTransaction(mode, twoPC)
}
