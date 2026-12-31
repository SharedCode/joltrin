package governance

import (
	"context"
	"errors"
	"testing"

	"github.com/sharedcode/joltrin/v5/verify"
)

type failingSink struct{}

func (failingSink) Record(context.Context, *AuditEvent) error { return errors.New("sink down") }
func (failingSink) Flush(context.Context) error               { return nil }
func (failingSink) Close() error                              { return nil }

func TestEvaluateAndCommitFailsWhenAuditFails(t *testing.T) {
	wf, err := verify.NewWorkflow([]verify.Step{{ID: "drop"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cp := &CompiledPolicy{Manifest: &PolicyManifest{ID: "p"}, Workflow: wf}
	trace := verify.NewTrace()
	eval, err := cp.EvaluateAndCommit(context.Background(), trace, "drop", nil, "a", "t", "w", failingSink{})
	if err == nil || eval != nil {
		t.Errorf("got (%v, %v), want only an error", eval, err)
	}
	if got := trace.ExecutedSteps(); len(got) != 0 {
		t.Errorf("an unaudited step was committed: %v", got)
	}
}
