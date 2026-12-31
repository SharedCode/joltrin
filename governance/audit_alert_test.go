package governance

import (
	"context"
	"testing"
	"time"
)

func TestAlertSink(t *testing.T) {
	ctx := context.Background()
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mem := NewMemoryAuditRecorder(nil)
	var got []string
	s := &AlertSink{Next: mem, DenyLimit: 3, Now: func() time.Time { return clock },
		Notify: func(a Alert) { got = append(got, a.Reason+" "+a.Actor) }}
	rec := func(actor string, d Decision) error {
		return s.Record(ctx, &AuditEvent{ActorID: actor, Action: "x", Decision: d})
	}
	rec("a", DecisionAllow)
	rec("a", DecisionDeny)
	rec("a", DecisionDeny)
	rec("b", DecisionDeny) // another actor does not count toward a
	clock = clock.Add(2 * time.Minute)
	rec("a", DecisionDeny) // the first two are outside the window
	if len(got) != 0 {
		t.Fatalf("alerted early: %v", got)
	}
	rec("a", DecisionDeny)
	rec("a", DecisionDeny)
	rec("c", DecisionViolation)
	rec("d", DecisionQuarantined)
	mem.Close()
	if err := rec("e", DecisionAllow); err == nil {
		t.Fatal("the write error was swallowed")
	}
	want := []string{"repeated_denials a", "violation c", "quarantined d", "audit_write_failed e"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
