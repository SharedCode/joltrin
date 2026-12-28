package fs

import (
	"bytes"
	"os"
	"testing"

	"github.com/sharedcode/joltrin/v5"
	"github.com/sharedcode/joltrin/v5/common/mocks"
)

// A commit of about 1,500 items logs lines over 64 KB, more than a bufio.Scanner takes.
func TestLogKeepsStepsOverSixtyFourKB(t *testing.T) {
	ctx, cache := t.Context(), mocks.NewMockClient()
	rt, err := NewReplicationTracker(ctx, []string{t.TempDir()}, false, cache)
	if err != nil {
		t.Fatal(err)
	}
	tl, tid := NewTransactionLog(cache, rt), sop.NewUUID()
	long := bytes.Repeat([]byte("x"), 100_000)
	for step, payload := range [][]byte{[]byte("a"), long, []byte("b")} {
		if err := tl.Add(ctx, tid, step, payload); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string) {
		t.Helper()
		logs, err := tl.getLogsDetails(tid)
		if err != nil || len(logs) != 3 || !bytes.Equal(logs[1].Value, long) || string(logs[2].Value) != "b" {
			t.Fatalf("%s: %d steps, %v", when, len(logs), err)
		}
	}
	check("whole log")

	// A crash in the middle of a write leaves half a line. That step had not started.
	f, err := os.OpenFile(tl.format(tid), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(append([]byte(`{"Key":3,"Value":"`), bytes.Repeat([]byte("A"), 80_000)...)); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	check("cut off at the end")
}
