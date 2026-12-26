package database

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/ai/memory"
	"github.com/sharedcode/joltrin/v5"
)

// An episode is only in memory until its batch is committed, so stopping the
// agent has to write the open batch and what is still queued. This needs the real
// database: it refuses to commit with a context that is done.
func TestEpisodesSurviveShutdown(t *testing.T) {
	for name, runFirst := range map[string]time.Duration{
		"stopped inside the batch window": 500 * time.Millisecond,
		"stopped at once":                 0,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := NewDatabase(sop.DatabaseOptions{Type: sop.Standalone, StoresFolders: []string{t.TempDir()}})
			m := memory.NewMemoryUnit("agent")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			const want = 20
			for i := range want {
				m.LogEpisodeToSTM(ctx, fmt.Sprintf("episode %d", i), nil, "ok", nil)
			}
			if err := m.StartMemoryWorkers(ctx, db); err != nil {
				t.Fatal(err)
			}
			time.Sleep(runFirst)
			cancel()

			var got int64
			for deadline := time.Now().Add(20 * time.Second); got != want && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
				got = countEpisodes(t, db, m.ShortTermMemoryName())
			}
			if got != want {
				t.Errorf("%d of %d episodes were saved", got, want)
			}
		})
	}
}

// countEpisodes is 0 while the store is not there yet or cannot be read.
func countEpisodes(t *testing.T, db *Database, store string) int64 {
	t.Helper()
	ctx := context.Background()
	tx, err := db.BeginTransaction(ctx, sop.ForReading)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	stores, _ := tx.GetStores(ctx)
	for _, s := range stores {
		if s == store {
			if b, err := db.OpenBtree(ctx, store, tx); err == nil {
				return b.Count()
			}
		}
	}
	return 0
}
