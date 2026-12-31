package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/sharedcode/joltrin/v5/tools/confirm"
	"github.com/sharedcode/joltrin/v5/tools/mcpserver"
)

const personStep = "confirm-someone-is-watching"

func TestValidateStepDoesNotKeepAnExpiredConfirmation(t *testing.T) {
	tempHome(t)
	store, _, err := newStore("")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	given := confirm.Default()
	given.Now = func() time.Time { return now }
	opts := []mcpserver.Option{mcpserver.WithConfirmations(given, confirmHint(""))}
	callStep(t, store, opts, "check-no-live-emergency")
	if err := given.Give("alarm-silence", "run 1", personStep); err != nil {
		t.Fatal(err)
	}
	res, err := mcpserver.New(store, opts...).GetTool("validate_step").Handler(context.Background(), mcp.CallToolRequest{Params: mcp.CallToolParams{
		Name: "validate_step", Arguments: map[string]any{"workflow": "alarm-silence", "trace_id": "run 1", "step": personStep}}})
	if err != nil || res.IsError {
		t.Fatal(err, res)
	}
	// Another protocol sharing the trace does not read the confirmation store.
	wf, _ := store.Workflow("alarm-silence")
	if wf.CheckSafety(store.TraceFor("run 1"), personStep) == nil {
		t.Error("validate_step left the confirmation on the trace")
	}
	now = now.Add(confirm.TTL + time.Minute)
	if got := callStep(t, store, opts, personStep); !strings.Contains(got, `"executed":false`) {
		t.Errorf("an expired confirmation still counted: %s", got)
	}
}

func TestExecuteStepUsesUpTheConfirmation(t *testing.T) {
	tempHome(t)
	store, _, err := newStore("")
	if err != nil {
		t.Fatal(err)
	}
	opts := []mcpserver.Option{mcpserver.WithConfirmations(confirm.Default(), confirmHint(""))}
	callStep(t, store, opts, "check-no-live-emergency")
	if err := confirm.Default().Give("alarm-silence", "run 1", personStep); err != nil {
		t.Fatal(err)
	}
	if got := callStep(t, store, opts, personStep); !strings.Contains(got, `"executed":true`) {
		t.Fatalf("first run: %s", got)
	}
	if got := callStep(t, store, opts, personStep); !strings.Contains(got, `"executed":false`) {
		t.Errorf("one confirmation allowed two runs: %s", got)
	}
}
