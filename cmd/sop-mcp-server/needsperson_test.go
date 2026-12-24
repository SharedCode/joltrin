package main

import (
	"fmt"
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
	if needsPerson(build(circle...), "a") {
		t.Error("a circle with no person in it needs nobody")
	}
	circle[1].Requires = st("a", "yes")
	if !needsPerson(build(append(circle, verify.Step{ID: "ok", Establishes: st("yes"), ByPerson: true})...), "a") {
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
	go func() { done <- needsPerson(wf, "l39") }()
	select {
	case got := <-done:
		if got {
			t.Error("no person in these steps")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still walking the same steps after 5s")
	}
}
