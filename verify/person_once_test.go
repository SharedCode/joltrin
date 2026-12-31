package verify

import "testing"

func TestPersonConfirmationIsUsedUpOnCommit(t *testing.T) {
	wf, err := NewWorkflow([]Step{{ID: "drop", ByPerson: true}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	trace := NewTrace()
	trace.ConfirmByPerson("drop")
	if err := wf.CheckAndCommit(trace, "drop"); err != nil {
		t.Fatal(err)
	}
	if err := wf.CheckAndCommit(trace, "drop"); !IsViolation(err) {
		t.Fatalf("one confirmation allowed two runs: %v", err)
	}
}
