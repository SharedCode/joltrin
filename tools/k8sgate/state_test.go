package k8sgate

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/v5/tools/runbookstore"
)

var delReview = review("DELETE", "", "persistentvolumeclaims", map[string]string{"joltrin.dev/trace-id": "t1"})

func stateGate(t *testing.T, path string, ttl time.Duration, now func() time.Time) *Gate {
	t.Helper()
	g, _ := stateGateStore(t, path, ttl, now)
	return g
}

func stateGateStore(t *testing.T, path string, ttl time.Duration, now func() time.Time) (*Gate, *runbookstore.Store) {
	t.Helper()
	opts := []Option{WithCommitToken("s3cret"), WithStateFile(path, ttl)}
	if now != nil {
		opts = append(opts, func(g *Gate) { g.now = now })
	}
	return newGate(t, opts...)
}

func newGateErr(t *testing.T, opts ...Option) error {
	t.Helper()
	_, err := New(dbStore(t), Policy{Rules: []Rule{pvcDelete}}, opts...)
	return err
}

func TestRecordedStepsSurviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.jsonl")
	g1 := stateGate(t, path, 0, nil)
	for _, step := range []string{"take_backup", "validate_backup"} {
		if code, out := commit(t, g1, "s3cret", "db-maintenance", "t1", step); code != http.StatusOK {
			t.Fatalf("commit %s = %d %v", step, code, out)
		}
	}
	g1.Close()

	g2 := stateGate(t, path, 0, nil)
	defer g2.Close()
	if v := validate(t, g2, delReview); !v.Allowed {
		t.Fatalf("DELETE denied after restart: %s", v.Message)
	}
}

func TestWithoutAStateFileARestartForgets(t *testing.T) {
	g1, _ := newGate(t, WithCommitToken("s3cret"))
	commit(t, g1, "s3cret", "db-maintenance", "t1", "take_backup")
	commit(t, g1, "s3cret", "db-maintenance", "t1", "validate_backup")
	g2, _ := newGate(t)
	if v := validate(t, g2, delReview); v.Allowed {
		t.Fatal("a fresh gate with no state file allowed the DELETE")
	}
}

func TestTraceExpiresAfterTTL(t *testing.T) {
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	g := stateGate(t, filepath.Join(t.TempDir(), "s.jsonl"), time.Hour, now)
	defer g.Close()
	commit(t, g, "s3cret", "db-maintenance", "t1", "take_backup")
	commit(t, g, "s3cret", "db-maintenance", "t1", "validate_backup")
	if v := validate(t, g, delReview); !v.Allowed {
		t.Fatalf("denied inside the ttl: %s", v.Message)
	}
	clock = clock.Add(time.Hour + time.Second)
	if v := validate(t, g, delReview); v.Allowed {
		t.Fatal("allowed after the ttl")
	}
	// The run has to be recorded again from the start.
	if code, _ := commit(t, g, "s3cret", "db-maintenance", "t1", "validate_backup"); code != http.StatusConflict {
		t.Errorf("validate_backup on an expired trace = %d, want 409", code)
	}
	commit(t, g, "s3cret", "db-maintenance", "t1", "take_backup")
	commit(t, g, "s3cret", "db-maintenance", "t1", "validate_backup")
	if v := validate(t, g, delReview); !v.Allowed {
		t.Fatalf("denied after recording the run again: %s", v.Message)
	}
}

func TestExpiredRecordsAreNotReplayedAndFileIsCompacted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	g1 := stateGate(t, path, time.Hour, func() time.Time { return clock })
	commit(t, g1, "s3cret", "db-maintenance", "t1", "take_backup")
	commit(t, g1, "s3cret", "db-maintenance", "t1", "validate_backup")
	g1.Close()

	g2, store2 := stateGateStore(t, path, time.Hour, func() time.Time { return clock.Add(2 * time.Hour) })
	defer g2.Close()
	if v := validate(t, g2, delReview); v.Allowed {
		t.Fatal("an expired record was replayed")
	}
	if n := store2.TraceCount(); n != 0 {
		t.Errorf("an expired trace was loaded into the store: TraceCount = %d, want 0", n)
	}
	raw, _ := os.ReadFile(path)
	if len(raw) != 0 {
		t.Errorf("state file should be empty after expiry, got %q", raw)
	}
}

func TestPartialLastLineIsDropped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	g1 := stateGate(t, path, 0, nil)
	commit(t, g1, "s3cret", "db-maintenance", "t1", "take_backup")
	g1.Close()
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"at":"2026-01-01T00:0`)
	f.Close()
	g2 := stateGate(t, path, 0, nil)
	defer g2.Close()
	if code, _ := commit(t, g2, "s3cret", "db-maintenance", "t1", "validate_backup"); code != http.StatusOK {
		t.Errorf("take_backup was not replayed, validate_backup = %d", code)
	}
}

func TestDamagedStateFileStopsTheGate(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"bad json in the middle":    "not json\n{\"at\":\"2026-01-01T00:00:00Z\",\"workflow\":\"db-maintenance\",\"trace_id\":\"t1\",\"step\":\"take_backup\"}\n",
		"unknown workflow":          "{\"at\":\"2026-01-01T00:00:00Z\",\"workflow\":\"nope\",\"trace_id\":\"t1\",\"step\":\"take_backup\"}\n",
		"step out of order":         "{\"at\":\"2026-01-01T00:00:00Z\",\"workflow\":\"db-maintenance\",\"trace_id\":\"t1\",\"step\":\"validate_backup\"}\n",
		"trace id that is too long": "{\"at\":\"2026-01-01T00:00:00Z\",\"workflow\":\"db-maintenance\",\"trace_id\":\"" + strings.Repeat("x", 4096) + "\",\"step\":\"take_backup\"}\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(name, " ", "_"))
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := newGateErr(t, WithStateFile(path, 0)); err == nil {
				t.Fatal("gate started on a damaged state file")
			}
		})
	}
}
