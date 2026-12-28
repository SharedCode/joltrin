package fs

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/cache"
)

// A transaction that ends removes its log. That can happen while another one lists the folder to look
// for logs of dead transactions, and it must not crash that process.
func TestTransactionLog_CleanupWhileLogsAreRemoved(t *testing.T) {
	ctx := context.Background()
	l2 := cache.NewL2InMemoryCache()
	rt, err := NewReplicationTracker(ctx, []string{t.TempDir()}, false, l2)
	if err != nil {
		t.Fatal(err)
	}
	tl := NewTransactionLog(l2, rt)
	folder := filepath.Dir(tl.format(sop.NewUUID()))
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		var names []string
		for range 200 {
			name := tl.format(sop.NewUUID())
			if err := os.WriteFile(name, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			names = append(names, name)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			for _, name := range names {
				os.Remove(name)
			}
		}()
		for ended := false; !ended; {
			select {
			case <-done:
				ended = true
			default:
			}
			if _, tid, err := tl.getOne(ctx); err != nil || !tid.IsNil() {
				t.Fatalf("got %v, %v from a folder with only new logs", tid, err)
			}
		}
	}
}
