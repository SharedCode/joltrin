package governance

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Alert is one thing a person should look at.
type Alert struct {
	// Reason is "violation", "quarantined", "repeated_denials" or
	// "audit_write_failed".
	Reason string
	Actor  string
	Action string
	At     time.Time
}

// AlertSink wraps an AuditSink and calls Notify for events that should not wait
// for someone to read the log: a violation or quarantine, DenyLimit denials by
// one actor inside Window, and a failed audit write. Notify runs on the caller's
// goroutine, so hand slow delivery to your own queue.
type AlertSink struct {
	Next   AuditSink
	Notify func(Alert)
	// DenyLimit and Window default to 5 denials in one minute.
	DenyLimit int
	Window    time.Duration
	// Now is the clock. Nil means time.Now.
	Now func() time.Time

	mu     sync.Mutex
	denied map[string][]time.Time
}

// maxAlertActors bounds the memory the denial count can use.
const maxAlertActors = 10000

// Record writes to Next first and returns its error unchanged.
func (s *AlertSink) Record(ctx context.Context, ev *AuditEvent) error {
	err := s.Next.Record(ctx, ev)
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	a := Alert{Actor: ev.ActorID, Action: ev.Action, At: now().UTC()}
	switch {
	case err != nil:
		a.Reason = "audit_write_failed"
	case ev.Decision == DecisionViolation:
		a.Reason = "violation"
	case ev.Decision == DecisionQuarantined:
		a.Reason = "quarantined"
	case ev.Decision == DecisionDeny && s.tooMany(ev.ActorID, a.At):
		a.Reason = "repeated_denials"
	}
	if a.Reason != "" && s.Notify != nil {
		s.Notify(a)
	}
	return err
}

// tooMany reports true when actor reaches the limit, then starts counting again.
func (s *AlertSink) tooMany(actor string, now time.Time) bool {
	limit, window := s.DenyLimit, s.Window
	if limit <= 0 {
		limit = 5
	}
	if window <= 0 {
		window = time.Minute
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.denied == nil || len(s.denied) >= maxAlertActors {
		s.denied = map[string][]time.Time{}
	}
	recent := s.denied[actor][:0]
	for _, t := range s.denied[actor] {
		if now.Sub(t) < window {
			recent = append(recent, t)
		}
	}
	recent = append(recent, now)
	if len(recent) >= limit {
		delete(s.denied, actor)
		return true
	}
	s.denied[actor] = recent
	return false
}

// Flush implements AuditSink.
func (s *AlertSink) Flush(ctx context.Context) error { return s.Next.Flush(ctx) }

// Close implements AuditSink.
func (s *AlertSink) Close() error { return s.Next.Close() }

// LogAlert writes an alert as an error log line named joltrin_security_alert,
// which a log collector can match on.
func LogAlert(a Alert) {
	slog.Error("joltrin_security_alert", "reason", a.Reason, "actor", a.Actor, "action", a.Action, "at", a.At.Format(time.RFC3339))
}
