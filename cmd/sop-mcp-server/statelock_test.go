package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const parallelSteps = 12

// parallelRunbook has steps that do not depend on each other, and one that
// needs them all.
func parallelRunbook(t *testing.T) (runbooks, rules string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	var steps, match, need []string
	for i := range parallelSteps {
		steps = append(steps, fmt.Sprintf(`{"id":"s%d","establishes":["d%d"]}`, i, i))
		match = append(match, fmt.Sprintf(`{"match":"\\bstep%d\\b","workflow":"rel","step":"s%d","records":true}`, i, i))
		need = append(need, fmt.Sprintf(`"d%d"`, i))
	}
	steps = append(steps, `{"id":"ship","requires":[`+strings.Join(need, ",")+`],"establishes":["shipped"]}`)
	match = append(match, `{"match":"\\bship\\b","workflow":"rel","step":"ship"}`)
	dir := t.TempDir()
	runbooks, rules = filepath.Join(dir, "runbooks.json"), filepath.Join(dir, "rules.json")
	for path, text := range map[string]string{
		runbooks: `{"workflows":{"rel":{"steps":[` + strings.Join(steps, ",") + `]}}}`,
		rules:    `{"rules":[` + strings.Join(match, ",") + `]}`,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return runbooks, rules
}

func inParallel(run func(i int)) {
	var wg sync.WaitGroup
	for i := range parallelSteps {
		wg.Go(func() { run(i) })
	}
	wg.Wait()
}

// An agent can send several commands at once. Each one is its own hook run, and
// all of their steps must count.
func TestHookKeepsStepsOfCommandsRunAtOnce(t *testing.T) {
	runbooks, rules := parallelRunbook(t)
	for range 10 {
		state := t.TempDir()
		hook := func(command string) (int, string) {
			var out, errw bytes.Buffer
			in := fmt.Sprintf(`{"session_id":"s","tool_name":"Bash","hook_event_name":"PreToolUse","tool_input":{"command":%q}}`, command)
			code := runHook([]string{"--enforce", "--rules", rules, "--runbooks", runbooks, "--state-dir", state, "--lessons", "off"}, strings.NewReader(in), &out, &errw)
			return code, errw.String()
		}
		inParallel(func(i int) {
			if code, msg := hook(fmt.Sprintf("step%d", i)); code != 0 {
				t.Errorf("step%d: exit %d: %s", i, code, msg)
			}
		})
		if code, msg := hook("ship"); code != 0 {
			t.Fatalf("every step ran, but ship was refused: %s", msg)
		}
	}
}

func TestGateKeepsStepsOfCallsMadeAtOnce(t *testing.T) {
	runbooks, _ := parallelRunbook(t)
	for range 10 {
		state := t.TempDir()
		gate := func(step string) (int, string) {
			var out, errw bytes.Buffer
			code := runGate([]string{"--state-dir", state, runbooks, "rel", "run1", step}, &out, &errw)
			return code, out.String() + errw.String()
		}
		inParallel(func(i int) {
			if code, msg := gate(fmt.Sprintf("s%d", i)); code != 0 {
				t.Errorf("s%d: exit %d: %s", i, code, msg)
			}
		})
		if code, msg := gate("ship"); code != 0 {
			t.Fatalf("every step ran, but ship was refused: %s", msg)
		}
	}
}

// A check that is stuck must not hang the agent, and must not let a command
// through unchecked.
func TestHookRefusesWhenTheLockIsStuck(t *testing.T) {
	runbooks, rules := parallelRunbook(t)
	state := t.TempDir()
	unlock, err := lockState(state)
	if err != nil {
		t.Fatal(err)
	}
	defer func(d time.Duration) { stateLockWait = d }(stateLockWait)
	stateLockWait = 20 * time.Millisecond
	run := func(command string, flags ...string) (int, string) {
		var out, errw bytes.Buffer
		in := fmt.Sprintf(`{"session_id":"s","tool_name":"Bash","hook_event_name":"PreToolUse","tool_input":{"command":%q}}`, command)
		args := append(flags, "--rules", rules, "--runbooks", runbooks, "--state-dir", state, "--lessons", "off")
		code := runHook(args, strings.NewReader(in), &out, &errw)
		return code, out.String() + errw.String()
	}
	if code, msg := run("ship", "--enforce"); code != 2 || !strings.Contains(msg, "another Joltrin check") {
		t.Errorf("enforce: exit %d: %s", code, msg)
	}
	if code, msg := run("ship"); code != 0 || !strings.Contains(msg, "another Joltrin check") {
		t.Errorf("warn only: exit %d: %s", code, msg)
	}
	// Saving without the lock could wipe out what the other check records.
	if code, msg := run("step0"); code != 0 || !strings.Contains(msg, "could not save") {
		t.Errorf("warn only: exit %d: %s", code, msg)
	}
	if files, err := os.ReadDir(state); err != nil || len(files) != 0 {
		t.Errorf("a step was saved without the lock: %v %v", files, err)
	}
	if code, msg := run("ls", "--enforce"); code != 0 {
		t.Errorf("a command with no rule must not wait for the lock: exit %d: %s", code, msg)
	}
	unlock()
	if code, msg := run("step1", "--enforce"); code != 0 {
		t.Errorf("after the lock is free: exit %d: %s", code, msg)
	}
}
