// Package compliance puts signed evidence in front of the verify engine, for
// runbooks such as credential rotation or a privileged RBAC change.
//
// The verify package checks order: a step needs the states earlier steps
// establish. It does not check who says a step happened. Here a step is
// committed only when evidence for it is signed by a key that holds the role
// the step needs, is bound to this run, resource and action, is inside its
// time window and has not been seen before.
//
// What a signature shows: the holder of that key asserted the step. It does not
// show the assertion is true. "The new credential works" is as good as the
// thing that signed it, so give that role to a job that actually tests the
// credential, not to the person or agent asking for the change.
package compliance

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/sharedcode/joltrin/v5/governance"
	"github.com/sharedcode/joltrin/v5/verify"
)

// Role is what a signing key is trusted to assert.
type Role string

// The roles. RoleAgent is never accepted for a step: an agent can ask for a
// change, it cannot produce the evidence that allows it.
const (
	RoleOperator Role = "operator"
	RoleVerifier Role = "verifier"
	RoleApprover Role = "approver"
	RoleAuditor  Role = "auditor"
	RoleAgent    Role = "agent"
)

// Principal is one trusted signer. Subject names the person or workload, so two
// keys held by the same subject still count as one for separation of duties.
type Principal struct {
	Subject string
	Role    Role
	Key     ed25519.PublicKey
}

// Evidence is one signed assertion that a step of one run happened.
type Evidence struct {
	Runbook   string    `json:"runbook"`
	RunID     string    `json:"run_id"`
	Step      string    `json:"step"`
	Resource  string    `json:"resource"`
	Action    string    `json:"action"`
	KeyID     string    `json:"key_id"`
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Nonce     string    `json:"nonce"`
	Signature []byte    `json:"signature,omitempty"`
}

// signingDomain keeps a signature made for something else from being accepted
// as evidence.
const signingDomain = "joltrin/compliance/evidence/v1\n"

func (e Evidence) signingBytes() []byte {
	e.Signature = nil
	e.IssuedAt, e.ExpiresAt = e.IssuedAt.UTC(), e.ExpiresAt.UTC()
	b, err := json.Marshal(e) // struct fields marshal in a fixed order
	if err != nil {
		return nil // only a year outside 0..9999 can do this, and Sign and Submit both refuse it
	}
	return append([]byte(signingDomain), b...)
}

// Sign returns e signed with priv.
func Sign(priv ed25519.PrivateKey, e Evidence) (Evidence, error) {
	msg := e.signingBytes()
	if msg == nil || len(priv) != ed25519.PrivateKeySize {
		return Evidence{}, errors.New("compliance: cannot sign this evidence")
	}
	e.Signature = ed25519.Sign(priv, msg)
	return e, nil
}

// The reasons Submit refuses evidence.
var (
	ErrBinding    = errors.New("compliance: evidence is for a different run, resource, action or step")
	ErrIdentity   = errors.New("compliance: unknown signer or bad signature")
	ErrRole       = errors.New("compliance: signer does not hold the role this step needs")
	ErrTime       = errors.New("compliance: evidence is expired, not yet valid or valid for too long")
	ErrReplay     = errors.New("compliance: evidence was already used")
	ErrSeparation = errors.New("compliance: separation of duties: this subject may not approve this run")
	ErrIncomplete = errors.New("compliance: a required step is missing or its evidence has expired")
	ErrNoAudit    = errors.New("compliance: the decision could not be audited, so nothing is allowed")
)

// ReplayGuard remembers used nonces. Use must report false for a nonce it has
// already returned true for.
type ReplayGuard interface {
	Use(nonce string) bool
}

// MemoryReplayGuard holds used nonces for the life of the process. A service
// that restarts needs a guard backed by storage.
type MemoryReplayGuard struct {
	mu   sync.Mutex
	seen map[string]bool
}

// Use implements ReplayGuard.
func (g *MemoryReplayGuard) Use(nonce string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seen[nonce] {
		return false
	}
	if g.seen == nil {
		g.seen = make(map[string]bool)
	}
	g.seen[nonce] = true
	return true
}

// Limits on evidence validity.
const (
	DefaultMaxTTL = 24 * time.Hour
	clockSkew     = time.Minute
)

// Config is what a run trusts.
type Config struct {
	// Principals maps a key ID to its signer.
	Principals map[string]Principal
	// Audit records every accept and refusal. Required.
	Audit  governance.AuditSink
	Replay ReplayGuard
	// MaxTTL bounds ExpiresAt minus IssuedAt. Zero means DefaultMaxTTL.
	MaxTTL time.Duration
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
}

// Run is one execution of a runbook against one resource.
type Run struct {
	mu        sync.Mutex
	cfg       Config
	book      Runbook
	id        string
	resource  string
	requester string
	workflow  *verify.Workflow
	trace     *verify.Trace
	accepted  map[string]Evidence // step -> evidence
	used      bool                // Authorize has already said yes
}

// NewRun starts a run. requester is the subject asking for the change; it can
// never approve it.
func NewRun(book Runbook, runID, resource, requester string, cfg Config) (*Run, error) {
	if runID == "" || resource == "" || requester == "" {
		return nil, errors.New("compliance: run ID, resource and requester are required")
	}
	if cfg.Audit == nil {
		return nil, ErrNoAudit
	}
	if cfg.Replay == nil {
		cfg.Replay = &MemoryReplayGuard{}
	}
	if cfg.MaxTTL <= 0 {
		cfg.MaxTTL = DefaultMaxTTL
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	wf, err := book.workflow()
	if err != nil {
		return nil, err
	}
	return &Run{cfg: cfg, book: book, id: runID, resource: resource, requester: requester,
		workflow: wf, trace: verify.NewTrace(), accepted: map[string]Evidence{}}, nil
}

// Submit checks one piece of evidence and, if it passes, commits its step.
func (r *Run) Submit(ctx context.Context, e Evidence) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	p, err := r.check(e)
	if err == nil {
		err = r.workflow.CheckSafety(r.trace, verify.StepID(e.Step))
	}
	actor := p.Subject
	if actor == "" {
		actor = "unverified"
	}
	if err == nil && !r.cfg.Replay.Use(e.Nonce) {
		err = ErrReplay
	}
	if auditErr := r.record(ctx, actor, "evidence:"+e.Step, err); auditErr != nil {
		return auditErr
	}
	if err != nil {
		return err
	}
	if err := r.workflow.Commit(r.trace, verify.StepID(e.Step)); err != nil {
		return err
	}
	r.accepted[e.Step] = e
	return nil
}

func (r *Run) check(e Evidence) (Principal, error) {
	step, ok := r.book.step(e.Step)
	if !ok || e.Runbook != r.book.Name || e.RunID != r.id || e.Resource != r.resource || e.Action != r.book.Action {
		return Principal{}, ErrBinding
	}
	p, ok := r.cfg.Principals[e.KeyID]
	msg := e.signingBytes()
	if !ok || p.Subject == "" || len(p.Key) != ed25519.PublicKeySize || msg == nil || !ed25519.Verify(p.Key, msg, e.Signature) {
		return Principal{}, ErrIdentity
	}
	if p.Role != step.Role || p.Role == RoleAgent {
		return p, ErrRole
	}
	now := r.cfg.Now()
	if e.IssuedAt.After(now.Add(clockSkew)) || !now.Before(e.ExpiresAt) ||
		!e.ExpiresAt.After(e.IssuedAt) || e.ExpiresAt.Sub(e.IssuedAt) > r.cfg.MaxTTL {
		return p, ErrTime
	}
	if e.Nonce == "" {
		return p, ErrReplay
	}
	if _, done := r.accepted[e.Step]; done {
		return p, ErrReplay
	}
	// One subject acts in one role per run, so nobody verifies or approves their
	// own work, and the requester never approves.
	for name, prior := range r.accepted {
		other := r.cfg.Principals[prior.KeyID]
		priorStep, _ := r.book.step(name)
		if other.Subject == p.Subject && priorStep.Role != step.Role {
			return p, ErrSeparation
		}
	}
	if step.Role == RoleApprover && p.Subject == r.requester {
		return p, ErrSeparation
	}
	return p, nil
}

func (r *Run) record(ctx context.Context, actor, action string, verdict error) error {
	ev := &governance.AuditEvent{
		ActorID:  actor,
		Action:   r.book.Name + "/" + action,
		Resource: r.resource,
		Decision: governance.DecisionAllow,
		Metadata: map[string]string{"run_id": r.id},
	}
	if verdict != nil {
		ev.Decision, ev.Reason = governance.DecisionDeny, verdict.Error()
	}
	if err := r.cfg.Audit.Record(ctx, ev); err != nil {
		return fmt.Errorf("%w: %v", ErrNoAudit, err)
	}
	return nil
}

// Authorize reports whether the runbook's protected action may run now: every
// step has evidence and none of it has expired since it was accepted. On
// success it returns the evidence in step order. It says yes once per Run.
func (r *Run) Authorize(ctx context.Context) ([]Evidence, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.cfg.Now()
	var out []Evidence
	var verdict error
	if r.used {
		verdict = ErrReplay
	}
	for _, s := range r.book.Steps {
		if verdict != nil {
			break
		}
		e, ok := r.accepted[s.ID]
		if !ok || !now.Before(e.ExpiresAt) {
			verdict = fmt.Errorf("%w: %s", ErrIncomplete, s.ID)
			break
		}
		out = append(out, e)
	}
	if auditErr := r.record(ctx, r.requester, r.book.Action, verdict); auditErr != nil {
		return nil, auditErr
	}
	if verdict != nil {
		return nil, verdict
	}
	r.used = true
	return out, nil
}
