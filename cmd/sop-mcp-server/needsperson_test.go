package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sharedcode/joltrin/v5/verify"
)

func TestNeedsPersonOnCirclesAndSharedSteps(t *testing.T) {
	build := func(steps ...verify.Step) *verify.Workflow {
		wf, err := verify.NewWorkflow(steps, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return wf
	}
	st := func(s ...verify.State) []verify.State { return s }
	circle := []verify.Step{
		{ID: "a", Requires: st("b"), Establishes: st("a")},
		{ID: "b", Requires: st("a"), Establishes: st("b")},
	}
	if len(personSteps(build(circle...), "a")) != 0 {
		t.Error("a circle with no person in it needs nobody")
	}
	circle[1].Requires = st("a", "yes")
	if got := personSteps(build(append(circle, verify.Step{ID: "ok", Establishes: st("yes"), ByPerson: true})...), "a"); !slices.Equal(got, []verify.StepID{"ok"}) {
		t.Error("the person behind the circle was missed")
	}

	// Two steps a layer, each needing both steps below: 2^40 paths, 80 steps.
	var layers []verify.Step
	for i := range 40 {
		for _, side := range []string{"l", "r"} {
			s := verify.Step{ID: verify.StepID(fmt.Sprint(side, i)), Establishes: st(verify.State(fmt.Sprint("s", i)))}
			if i > 0 {
				s.Requires = st(verify.State(fmt.Sprint("s", i-1)))
			}
			layers = append(layers, s)
		}
	}
	wf, done := build(layers...), make(chan bool, 1)
	go func() { done <- len(personSteps(wf, "l39")) > 0 }()
	select {
	case got := <-done:
		if got {
			t.Error("no person in these steps")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still walking the same steps after 5s")
	}
}

const twoApprovals = `{"workflows":{"two":{"steps":[
	{"id":"ok-restart","by":"person","establishes":["restart_ok"]},
	{"id":"restart","requires":["restart_ok"],"establishes":["restarted"]},
	{"id":"ok-wipe","by":"person","establishes":["wipe_ok"]},
	{"id":"wipe","requires":["wipe_ok"],"establishes":["wiped"]}]}}}`

func TestUsingOneApprovalKeepsTheOther(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	runbooks, rules := filepath.Join(dir, "runbooks.json"), filepath.Join(dir, "rules.json")
	for file, text := range map[string]string{runbooks: twoApprovals, rules: `{"rules":[{"match":"^restart","workflow":"two","step":"restart"},{"match":"wipe","workflow":"two","step":"wipe"}]}`} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(cmd string) (int, string) {
		code, _, msg := hookRun(t, dir, "h1", cmd, "--enforce", "--rules", rules, "--runbooks", runbooks)
		return code, msg
	}
	both := "restart x && wipe x"
	for _, cmd := range []string{"restart x", "wipe x", both} {
		code, msg := run(cmd)
		if code != 2 {
			t.Fatalf("%s ran with no approval", cmd)
		}
		approve(t, msg)
	}
	for _, cmd := range []string{"restart x", "wipe x"} {
		if code, msg := run(cmd); code != 0 {
			t.Errorf("the yes for %q was lost: %s", cmd, msg)
		}
		if code, _ := run(cmd); code != 2 {
			t.Errorf("one yes covered %q twice", cmd)
		}
	}
	// One line that needs both approvals. A refused line did not run, so it must
	// not use up the yes for restart.
	code, msg := run(both)
	if code != 2 || !strings.Contains(msg, " ok-wipe") {
		t.Fatalf("one approval let two steps through: %d %s", code, msg)
	}
	approve(t, msg)
	if code, msg = run(both); code != 0 {
		t.Errorf("a refused line used up a yes: %s", msg)
	}
	if code, msg = run(both); code != 2 || !strings.Contains(msg, " ok-restart") {
		t.Fatalf("the first yes was used twice: %d %s", code, msg)
	}
	approve(t, msg)
	if code, msg = run(both); code != 2 || !strings.Contains(msg, " ok-wipe") {
		t.Error("the approvals covered the line twice")
	}
}
