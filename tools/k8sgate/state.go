package k8sgate

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
	"github.com/sharedcode/joltrin/v5/tools/runbookstore"
	"github.com/sharedcode/joltrin/v5/verify"
)

// stateRecord is one line of the state file: a step the commit endpoint
// accepted.
type stateRecord struct {
	At       time.Time `json:"at"`
	Workflow string    `json:"workflow"`
	TraceID  string    `json:"trace_id"`
	Step     string    `json:"step"`
}

type stateFile struct {
	path string
	f    *os.File
}

// WithStateFile keeps every recorded step in an append-only file at path, and
// replays it when the gate starts, so a restart does not forget what was
// recorded. A ttl above zero makes a trace expire that long after its first
// recorded step: the gate then treats it as empty and the run must be recorded
// again. The file is read at start, so a record that no longer fits the runbook
// stops the gate from starting instead of being skipped.
func WithStateFile(path string, ttl time.Duration) Option {
	return func(g *Gate) { g.statePath, g.ttl = path, ttl }
}

// expired reports whether the trace has outlived the ttl.
func (g *Gate) expired(traceID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.expiredLocked(traceID)
}

func (g *Gate) expiredLocked(traceID string) bool {
	if g.ttl <= 0 {
		return false
	}
	t, ok := g.started[traceID]
	return ok && g.now().Sub(t) > g.ttl
}

func (g *Gate) openState() error {
	var keep []stateRecord
	dropped := false
	raw, err := pathsafety.ReadFile(g.statePath)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return fmt.Errorf("k8sgate: %w", err)
	default:
		lines := bytes.Split(raw, []byte("\n"))
		for i, line := range lines {
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			var rec stateRecord
			if err := json.Unmarshal(line, &rec); err != nil {
				// A crash mid-write can leave one partial last line. Anything
				// else is damage the operator should look at.
				if i == len(lines)-1 {
					dropped = true
					continue
				}
				return fmt.Errorf("k8sgate: state file %s line %d is not valid: %w", g.statePath, i+1, err)
			}
			first, seen := g.started[rec.TraceID]
			if !seen {
				first = rec.At
				g.started[rec.TraceID] = first
			}
			if g.ttl > 0 && g.now().Sub(first) > g.ttl {
				dropped = true
				continue
			}
			if err := runbookstore.CheckID("trace_id", rec.TraceID); err != nil {
				return fmt.Errorf("k8sgate: state file %s line %d: %w", g.statePath, i+1, err)
			}
			wf, ok := g.store.Workflow(rec.Workflow)
			if !ok {
				return fmt.Errorf("k8sgate: state file %s line %d names workflow %q, which is not registered", g.statePath, i+1, rec.Workflow)
			}
			if err := wf.CheckAndCommit(g.store.TraceFor(rec.TraceID), verify.StepID(rec.Step)); err != nil {
				return fmt.Errorf("k8sgate: state file %s line %d does not replay: %w", g.statePath, i+1, err)
			}
			keep = append(keep, rec)
		}
	}
	if dropped {
		if err := rewriteState(g.statePath, keep); err != nil {
			return err
		}
	}
	f, err := pathsafety.OpenFile(g.statePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("k8sgate: %w", err)
	}
	g.state = &stateFile{path: g.statePath, f: f}
	return nil
}

// rewriteState replaces the file with keep, through a temporary file so a crash
// leaves either the old or the new content.
func rewriteState(path string, keep []stateRecord) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return fmt.Errorf("k8sgate: %w", err)
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, r := range keep {
		if err := enc.Encode(r); err != nil {
			f.Close()
			return fmt.Errorf("k8sgate: %w", err)
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return fmt.Errorf("k8sgate: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return fmt.Errorf("k8sgate: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("k8sgate: %w", err)
	}
	return os.Rename(tmp, path)
}

// persist appends one record and syncs it. It does nothing without a state file.
func (g *Gate) persist(workflow, traceID, step string) error {
	if g.state == nil {
		return nil
	}
	line, err := json.Marshal(stateRecord{At: g.now().UTC(), Workflow: workflow, TraceID: traceID, Step: step})
	if err != nil {
		return err
	}
	if _, err := g.state.f.Write(append(line, '\n')); err != nil {
		return err
	}
	return g.state.f.Sync()
}

// Close releases the state file.
func (g *Gate) Close() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.state == nil {
		return nil
	}
	err := g.state.f.Close()
	g.state = nil
	return err
}
