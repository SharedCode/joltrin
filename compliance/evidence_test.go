package compliance

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/v5/governance"
)

var now = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

type signer struct {
	Principal
	id   string
	priv ed25519.PrivateKey
}

type fixture struct {
	t     *testing.T
	book  Runbook
	keys  map[string]signer
	cfg   Config
	audit *governance.MemoryAuditRecorder
	clock time.Time
	n     int
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{t: t, book: Runbooks()["credential-rotation"], keys: map[string]signer{},
		audit: governance.NewMemoryAuditRecorder(nil), clock: now}
	f.cfg = Config{Principals: map[string]Principal{}, Audit: f.audit, Replay: &MemoryReplayGuard{},
		Now: func() time.Time { return f.clock }}
	f.add("op", "alice", RoleOperator)
	f.add("ver", "ci-probe", RoleVerifier)
	f.add("app", "carol", RoleApprover)
	f.add("agent", "bot", RoleAgent)
	return f
}

func (f *fixture) add(id, subject string, role Role) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		f.t.Fatal(err)
	}
	s := signer{Principal{subject, role, pub}, id, priv}
	f.keys[id] = s
	f.cfg.Principals[id] = s.Principal
}

func (f *fixture) run(requester string) *Run {
	r, err := NewRun(f.book, "run-1", "svc/payments", requester, f.cfg)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fixture) evidence(step, keyID string, mutate ...func(*Evidence)) Evidence {
	f.n++
	e := Evidence{Runbook: f.book.Name, RunID: "run-1", Step: step, Resource: "svc/payments",
		Action: f.book.Action, KeyID: keyID, IssuedAt: now, ExpiresAt: now.Add(time.Hour),
		Nonce: fmt.Sprint("n", f.n)}
	for _, m := range mutate {
		m(&e)
	}
	signed, err := Sign(f.keys[keyID].priv, e)
	if err != nil {
		f.t.Fatal(err)
	}
	return signed
}

var keyFor = map[Role]string{RoleOperator: "op", RoleVerifier: "ver", RoleApprover: "app"}

func (f *fixture) complete(r *Run, upTo int) {
	for _, s := range f.book.Steps[:upTo] {
		if err := r.Submit(context.Background(), f.evidence(s.ID, keyFor[s.Role])); err != nil {
			f.t.Fatalf("%s: %v", s.ID, err)
		}
	}
}

func TestEveryRunbookAuthorizesOnlyWhenComplete(t *testing.T) {
	ctx := context.Background()
	for name, book := range Runbooks() {
		f := newFixture(t)
		f.book = book
		r := f.run("dave")
		if last := book.Steps[len(book.Steps)-1]; last.Role != RoleApprover {
			t.Errorf("%s: last step is %s, want an approval", name, last.ID)
		}
		f.complete(r, len(book.Steps)-1)
		if _, err := r.Authorize(ctx); !errors.Is(err, ErrIncomplete) {
			t.Errorf("%s: authorized without approval: %v", name, err)
		}
		if err := r.Submit(ctx, f.evidence("approval", "app")); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := r.Authorize(ctx)
		if err != nil || len(got) != len(book.Steps) {
			t.Errorf("%s: %d items, %v", name, len(got), err)
		}
		if err := f.audit.VerifyIntegrity(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRefusedEvidence(t *testing.T) {
	first := "identify_credential"
	cases := map[string]struct {
		build func(f *fixture) Evidence
		want  error
	}{
		"other run": {func(f *fixture) Evidence {
			return f.evidence(first, "op", func(e *Evidence) { e.RunID = "run-2" })
		}, ErrBinding},
		"other resource": {func(f *fixture) Evidence {
			return f.evidence(first, "op", func(e *Evidence) { e.Resource = "svc/other" })
		}, ErrBinding},
		"other action": {func(f *fixture) Evidence {
			return f.evidence(first, "op", func(e *Evidence) { e.Action = "deploy_production" })
		}, ErrBinding},
		"forged: changed after signing": {func(f *fixture) Evidence {
			e := f.evidence(first, "op")
			e.ExpiresAt = e.ExpiresAt.Add(time.Hour)
			return e
		}, ErrIdentity},
		"forged: signed with another key": {func(f *fixture) Evidence {
			e := f.evidence(first, "agent")
			e.KeyID = "op"
			return e
		}, ErrIdentity},
		"unknown key": {func(f *fixture) Evidence {
			e := f.evidence(first, "op")
			e.KeyID = "nobody"
			return e
		}, ErrIdentity},
		"agent signs": {func(f *fixture) Evidence { return f.evidence(first, "agent") }, ErrRole},
		"wrong role":  {func(f *fixture) Evidence { return f.evidence(first, "ver") }, ErrRole},
		"expired": {func(f *fixture) Evidence {
			return f.evidence(first, "op", func(e *Evidence) {
				e.IssuedAt, e.ExpiresAt = now.Add(-2*time.Hour), now.Add(-time.Hour)
			})
		}, ErrTime},
		"from the future": {func(f *fixture) Evidence {
			return f.evidence(first, "op", func(e *Evidence) { e.IssuedAt = now.Add(time.Hour); e.ExpiresAt = now.Add(2 * time.Hour) })
		}, ErrTime},
		"valid too long": {func(f *fixture) Evidence {
			return f.evidence(first, "op", func(e *Evidence) { e.ExpiresAt = now.Add(48 * time.Hour) })
		}, ErrTime},
		"no nonce": {func(f *fixture) Evidence {
			return f.evidence(first, "op", func(e *Evidence) { e.Nonce = "" })
		}, ErrReplay},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			r := f.run("dave")
			if err := r.Submit(context.Background(), c.build(f)); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			events := f.audit.Query(governance.AuditFilter{Decision: governance.DecisionDeny})
			if len(events) != 1 {
				t.Fatalf("refusal not audited: %d deny events", len(events))
			}
			// A refused item must not have moved the run.
			f.complete(r, 1)
		})
	}
}

func TestMissingPrerequisiteBlocks(t *testing.T) {
	f := newFixture(t)
	r := f.run("dave")
	if err := r.Submit(context.Background(), f.evidence("approval", "app")); err == nil {
		t.Fatal("approval accepted before any other step")
	}
}

func TestReplayAcrossRunsWithSharedGuard(t *testing.T) {
	f := newFixture(t)
	e := f.evidence("identify_credential", "op")
	if err := f.run("dave").Submit(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if err := f.run("dave").Submit(context.Background(), e); !errors.Is(err, ErrReplay) {
		t.Fatalf("got %v, want replay", err)
	}
}

func TestSeparationOfDuties(t *testing.T) {
	ctx := context.Background()
	t.Run("requester cannot approve", func(t *testing.T) {
		f := newFixture(t)
		r := f.run("carol")
		f.complete(r, len(f.book.Steps)-1)
		if err := r.Submit(ctx, f.evidence("approval", "app")); !errors.Is(err, ErrSeparation) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("executor cannot approve with a second key", func(t *testing.T) {
		f := newFixture(t)
		f.add("alice-approver", "alice", RoleApprover)
		r := f.run("dave")
		f.complete(r, len(f.book.Steps)-1)
		if err := r.Submit(ctx, f.evidence("approval", "alice-approver")); !errors.Is(err, ErrSeparation) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestEvidenceExpiringBeforeAuthorizeBlocks(t *testing.T) {
	f := newFixture(t)
	r := f.run("dave")
	f.complete(r, len(f.book.Steps))
	f.clock = now.Add(2 * time.Hour)
	if _, err := r.Authorize(context.Background()); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("got %v", err)
	}
}

func TestOneSubjectCannotVerifyTheirOwnWork(t *testing.T) {
	f := newFixture(t)
	f.add("alice-verifier", "alice", RoleVerifier)
	r := f.run("dave")
	f.complete(r, 1) // alice, as operator
	if err := r.Submit(context.Background(), f.evidence("verify_operator", "alice-verifier")); !errors.Is(err, ErrSeparation) {
		t.Fatalf("got %v", err)
	}
}

func TestAuthorizeSaysYesOnce(t *testing.T) {
	f := newFixture(t)
	r := f.run("dave")
	f.complete(r, len(f.book.Steps))
	if _, err := r.Authorize(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Authorize(context.Background()); !errors.Is(err, ErrReplay) {
		t.Fatalf("got %v", err)
	}
}

type brokenSink struct{ governance.AuditSink }

func (brokenSink) Record(context.Context, *governance.AuditEvent) error {
	return errors.New("disk full")
}

func TestFailsClosedWithoutAudit(t *testing.T) {
	f := newFixture(t)
	if _, err := NewRun(f.book, "run-1", "svc/payments", "dave", Config{}); !errors.Is(err, ErrNoAudit) {
		t.Fatalf("run without audit sink: %v", err)
	}
	f.cfg.Audit = brokenSink{}
	r := f.run("dave")
	if err := r.Submit(context.Background(), f.evidence("identify_credential", "op")); !errors.Is(err, ErrNoAudit) {
		t.Fatalf("got %v", err)
	}
	if got := r.trace.ExecutedSteps(); len(got) != 0 {
		t.Fatalf("step committed without an audit record: %v", got)
	}
}
