package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type unsyncable struct{ *os.File }

func (unsyncable) Sync() error { return errors.New("disk full") }

func TestFileAuditRecorderFailedSyncLeavesNoLine(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	r, err := OpenFileAuditRecorder(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Record(ctx, &AuditEvent{Action: "one"}); err != nil {
		t.Fatal(err)
	}
	real := r.file.(*os.File)
	r.file = unsyncable{real}
	if err := r.Record(ctx, &AuditEvent{Action: "lost"}); err == nil {
		t.Fatal("expected the sync failure")
	}
	r.file = real
	if err := r.Record(ctx, &AuditEvent{Action: "two"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := OpenFileAuditRecorder(path, nil)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer again.Close()
	if again.Count() != 2 {
		t.Fatalf("%d events, want 2", again.Count())
	}
}
