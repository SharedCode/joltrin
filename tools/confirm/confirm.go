// Package confirm keeps the confirmations a person gave for runbook steps that
// an agent may not take on its own (verify.Step.ByPerson). The person writes
// one from their own terminal, and the MCP server, the gate and the command
// hook read it. Each one is for one step of one run, and it expires.
//
// It is a guard against an agent that approves itself, not against a program
// that runs as the same user and writes files here on purpose.
package confirm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
	"github.com/sharedcode/joltrin/v5/verify"
)

// TTL is how long a confirmation counts. What a person saw to be true is not
// true forever, so an old one has to be given again.
const TTL = 15 * time.Minute

// Store is a folder of confirmations.
type Store struct {
	Dir string
	Now func() time.Time // nil means time.Now
}

// Default is the store in the user's home folder, or nil when there is none.
func Default() *Store {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return &Store{Dir: filepath.Join(home, ".joltrin", "confirmations")}
}

type record struct {
	Workflow string    `json:"workflow"`
	Run      string    `json:"run"`
	Step     string    `json:"step"`
	At       time.Time `json:"at"`
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// path hashes the names, since a run id is free text from the client.
func (s *Store) path(workflow, run, step string) string {
	b, _ := json.Marshal([]string{workflow, run, step})
	sum := sha256.Sum256(b)
	return filepath.Join(s.Dir, hex.EncodeToString(sum[:16])+".json")
}

// Give records that a person confirmed step for this run.
func (s *Store) Give(workflow, run, step string) error {
	if s == nil {
		return errors.New("no home folder to keep the confirmation in")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(record{workflow, run, step, s.now()})
	if err != nil {
		return err
	}
	return pathsafety.WriteFile(s.path(workflow, run, step), b, 0o600)
}

// Given reports whether a person confirmed step for this run within TTL. A
// missing, damaged, expired or future-dated confirmation counts as not given.
func (s *Store) Given(workflow, run, step string) bool {
	if s == nil {
		return false
	}
	b, err := pathsafety.ReadFile(s.path(workflow, run, step))
	if err != nil {
		return false
	}
	var r record
	if json.Unmarshal(b, &r) != nil || r.Workflow != workflow || r.Run != run || r.Step != step {
		return false
	}
	age := s.now().Sub(r.At)
	return age >= 0 && age <= TTL
}

// Ask saves what a person is being asked to confirm, so they see the action and
// not only the name of a step.
func (s *Store) Ask(workflow, run, step, what string) error {
	if s == nil {
		return errors.New("no home folder to keep the question in")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	return pathsafety.WriteFile(s.path(workflow, run, step)+".ask", []byte(what), 0o600)
}

// Asked returns what Ask saved, or "".
func (s *Store) Asked(workflow, run, step string) string {
	if s == nil {
		return ""
	}
	b, err := pathsafety.ReadFile(s.path(workflow, run, step) + ".ask")
	if err != nil {
		return ""
	}
	return string(b)
}

// Use removes a confirmation, for a caller where one confirmation is good for
// one action.
func (s *Store) Use(workflow, run, step string) error {
	_ = os.Remove(s.path(workflow, run, step) + ".ask")
	return os.Remove(s.path(workflow, run, step))
}

// Apply marks on trace every person step of wf that was confirmed for this run,
// so the next check lets it through, and unmarks the rest. It returns the
// marked steps.
func (s *Store) Apply(wf *verify.Workflow, trace *verify.Trace, workflow, run string) []verify.StepID {
	var given []verify.StepID
	for id, step := range wf.Steps {
		if !step.ByPerson {
			continue
		}
		if !s.Given(workflow, run, string(id)) {
			trace.RevokePerson(id)
			continue
		}
		trace.ConfirmByPerson(id)
		given = append(given, id)
	}
	return given
}
