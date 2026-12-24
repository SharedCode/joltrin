package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/sharedcode/joltrin/v5/tools/confirm"
	"github.com/sharedcode/joltrin/v5/tools/mcpserver"
	"github.com/sharedcode/joltrin/v5/tools/runbookstore"
	"github.com/sharedcode/joltrin/v5/verify"
)

func tempHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
}

// Every built-in life-safety action: refused at once, still refused when the
// agent did all of its own steps, and allowed after the person confirmed.
func TestLifeSafetyNeedsAPerson(t *testing.T) {
	store := runbookstore.New()
	names, err := runbookstore.LoadLifeSafety(store)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		before        []verify.StepID
		person, risky verify.StepID
	}{
		"critical-system-maintenance": {[]verify.StepID{"check-backup-is-serving", "tell-people-on-duty"}, "approve-shutdown", "shut-down-critical-system"},
		"alarm-silence":               {[]verify.StepID{"check-no-live-emergency"}, "confirm-someone-is-watching", "silence-alarm"},
		"medication-order":            {[]verify.StepID{"check-patient-identity", "check-allergies", "check-interactions", "check-dose-limits"}, "clinician-sign-off", "send-medication-order"},
		"public-emergency-alert":      {[]verify.StepID{"check-drill-or-real"}, "second-person-check", "send-public-alert"},
	}
	if len(names) != len(cases) {
		t.Fatalf("a life-safety runbook has no test: %v", names)
	}
	for name, c := range cases {
		wf, _ := store.Workflow(name)
		tr := verify.NewTrace()
		tr.ConfirmByPerson(c.person) // early approval must not skip the checks
		if wf.CheckAndCommit(tr, c.risky) == nil || wf.CheckAndCommit(tr, c.person) == nil {
			t.Errorf("%s: passed with no checks done", name)
		}
		tr = verify.NewTrace()
		for _, id := range c.before {
			if err := wf.CheckAndCommit(tr, id); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if wf.CheckAndCommit(tr, c.risky) == nil || wf.CheckAndCommit(tr, c.person) == nil {
			t.Errorf("%s: the agent got through without a person", name)
		}
		tr.ConfirmByPerson(c.person)
		for _, id := range []verify.StepID{c.person, c.risky} {
			if err := wf.CheckAndCommit(tr, id); err != nil {
				t.Errorf("%s: blocked after a person confirmed: %v", name, err)
			}
		}
	}
}

// Making things safe again never waits on a check or a person.
func TestLifeSafetyRecoveryIsNeverBlocked(t *testing.T) {
	store, _, err := newStore("")
	if err != nil {
		t.Fatal(err)
	}
	for name, step := range map[string]verify.StepID{
		"critical-system-maintenance": "bring-system-back", "alarm-silence": "turn-alarm-back-on", "public-emergency-alert": "send-correction",
	} {
		wf, _ := store.Workflow(name)
		if err := wf.CheckAndCommit(verify.NewTrace(), step); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func callStep(t *testing.T, store *runbookstore.Store, opts []mcpserver.Option, step string) string {
	t.Helper()
	tool := mcpserver.New(store, opts...).GetTool("execute_step")
	res, err := tool.Handler(context.Background(), mcp.CallToolRequest{Params: mcp.CallToolParams{
		Name: "execute_step", Arguments: map[string]any{"workflow": "alarm-silence", "trace_id": "run 1", "step": step}}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res.StructuredContent)
	return string(b)
}

func TestExecuteStepWaitsForThePerson(t *testing.T) {
	tempHome(t)
	store, _, err := newStore("")
	if err != nil {
		t.Fatal(err)
	}
	opts := []mcpserver.Option{mcpserver.WithConfirmations(confirm.Default(), confirmHint(""))}
	callStep(t, store, opts, "check-no-live-emergency")
	got := callStep(t, store, opts, "confirm-someone-is-watching")
	for _, want := range []string{`"executed":false`, "needs_a_person", "stop_and_ask", " confirm alarm-silence " + jsonText(shellQuote("run 1")) + " confirm-someone-is-watching"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	var out, errw bytes.Buffer
	args := []string{"alarm-silence", "run 1", "confirm-someone-is-watching"}
	if code := confirmStep(args, strings.NewReader("confirm-someone-is-watching\n"), true, confirm.Default(), &out, &errw); code != 0 {
		t.Fatalf("confirm: %d %s%s", code, out.String(), errw.String())
	}
	for _, step := range []string{"confirm-someone-is-watching", "silence-alarm"} {
		if got := callStep(t, store, opts, step); !strings.Contains(got, `"executed":true`) {
			t.Errorf("%s after the person confirmed: %s", step, got)
		}
	}
}

func TestConfirmRefusals(t *testing.T) {
	tempHome(t)
	ok := []string{"alarm-silence", "r", "confirm-someone-is-watching"}
	for name, c := range map[string]struct {
		args     []string
		typed    string
		terminal bool
		code     int
	}{
		"no terminal":       {ok, "confirm-someone-is-watching\n", false, 1},
		"wrong answer":      {ok, "yes\n", true, 1},
		"no answer":         {ok, "", true, 1},
		"not a person step": {[]string{"alarm-silence", "r", "silence-alarm"}, "silence-alarm\n", true, 2},
		"unknown step":      {[]string{"alarm-silence", "r", "nope"}, "nope\n", true, 2},
		"unknown workflow":  {[]string{"nope", "r", "x"}, "x\n", true, 2},
		"missing names":     {[]string{"alarm-silence"}, "", true, 2},
	} {
		var out, errw bytes.Buffer
		if code := confirmStep(c.args, strings.NewReader(c.typed), c.terminal, confirm.Default(), &out, &errw); code != c.code {
			t.Errorf("%s: exit %d, want %d: %s", name, code, c.code, errw.String())
		}
	}
	if confirm.Default().Given("alarm-silence", "r", "confirm-someone-is-watching") {
		t.Error("a refused confirmation was kept")
	}
}

func TestConfirmHintNamesYourRunbookFile(t *testing.T) {
	got := confirmHint("my books.json")("w", "r", "s")
	wd, _ := os.Getwd()
	if want := "confirm --runbooks " + shellQuote(filepath.Join(wd, "my books.json")) + " w r s"; !strings.Contains(got, want) {
		t.Errorf("got %q, want %q in it", got, want)
	}
}

func TestConfirmRefusesAPipeAndAClosedInput(t *testing.T) {
	tempHome(t)
	args := []string{"alarm-silence", "r", "confirm-someone-is-watching"}
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = pw.WriteString(args[2] + "\n")
	pw.Close()
	var out, errw bytes.Buffer
	if code := runConfirm(args, pr, &out, &errw); code != 1 {
		t.Errorf("a pipe confirmed the step: exit %d", code)
	}
	pr.Close() // Stat now fails
	if code := runConfirm(args, pr, &out, &errw); code != 1 {
		t.Errorf("an unreadable input confirmed the step: exit %d", code)
	}
	if confirm.Default().Given(args[0], args[1], args[2]) {
		t.Error("a confirmation was kept")
	}
}

const alarmRules = `{"rules":[
 {"match":"check-emergencies","workflow":"alarm-silence","step":"check-no-live-emergency","records":true},
 {"match":"amtool\\s+silence\\s+add","workflow":"alarm-silence","step":"silence-alarm"}]}`

func TestHookKeepsTheAgentFromApprovingItself(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	rules := filepath.Join(dir, "rules.json")
	if err := os.WriteFile(rules, []byte(alarmRules), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(cmd string, extra ...string) (int, string) {
		code, out, errs := hookRun(t, dir, "h1", cmd, append(extra, "--rules", rules)...)
		return code, out + errs
	}
	run("check-emergencies", "--enforce")
	code, msg := run("amtool silence add x", "--enforce")
	if code != 2 || !strings.Contains(msg, " confirm alarm-silence h1-") {
		t.Fatalf("code %d: %s", code, msg)
	}
	// The agent may not run what it was just shown, in any mode or spelling.
	for _, cmd := range []string{
		"sop-mcp-server confirm alarm-silence h1 confirm-someone-is-watching",
		`"$HOME/.joltrin/bin/sop-mcp-server" confirm a b c`,
		"echo x | script -q /dev/null sop-mcp-server confirm a b c",
		"echo '{}' > ~/.joltrin/confirmations/x.json",
		"echo '{}' > ~/Library/Caches/joltrin/gate/h1.json",
		"echo '{}' > ~/.cache/joltrin/gate/h1.json",
	} {
		if code, _ := run(cmd); code != 2 {
			t.Errorf("the agent could run: %s", cmd)
		}
	}
	for _, cmd := range []string{"go test ./cmd/sop-mcp-server -run confirm", "sop-mcp-server status", "git commit -m 'confirm order'"} {
		if code, msg := run(cmd, "--enforce"); code != 0 {
			t.Errorf("refused a harmless command %q: %s", cmd, msg)
		}
	}
	approve(t, msg)
	if code, msg := run("amtool silence add x", "--enforce"); code != 0 {
		t.Errorf("still refused after the person confirmed: %s", msg)
	}
	run("check-emergencies", "--enforce")
	if code, _ := run("amtool silence add y", "--enforce"); code != 2 {
		t.Error("one confirmation covered a second command")
	}
	// A yes that is waiting must not be stored with the session, where it would
	// outlive its 15 minutes.
	_, msg = run("amtool silence add z", "--enforce")
	approve(t, msg)
	run("check-emergencies", "--enforce")
	if err := os.RemoveAll(confirm.Default().Dir); err != nil {
		t.Fatal(err)
	}
	if code, _ := run("amtool silence add z", "--enforce"); code != 2 {
		t.Error("the confirmation outlived its file")
	}
	if code, _, _ := hookRun(t, dir, "h2", "amtool silence add x", "--enforce", "--rules", rules); code != 2 {
		t.Error("one run's confirmation let another run through")
	}
}

func TestRunbookFileByPerson(t *testing.T) {
	load := func(by string) error {
		_, err := runbookstore.Load(runbookstore.New(), strings.NewReader(`{"workflows":{"w":{"steps":[{"id":"a","by":"`+by+`","establishes":["x"]}]}}}`))
		return err
	}
	if err := load("person"); err != nil {
		t.Error(err)
	}
	if err := load("persn"); err == nil {
		t.Error("a misspelled by was accepted, so the step would not need a person")
	}
	var out, errw bytes.Buffer
	file := "../../tools/runbookstore/life_safety.json"
	if code := runCheck([]string{"--diagnose", file}, &out, &errw); code != 0 {
		t.Errorf("check: %d %s%s", code, out.String(), errw.String())
	}
	if code := runTry([]string{file, "alarm-silence", "check-no-live-emergency", "confirm-someone-is-watching"}, &out, &errw); code != 1 {
		t.Errorf("try let the agent confirm: %d", code)
	}
	if code := runTry([]string{file, "alarm-silence", "check-no-live-emergency", "person:confirm-someone-is-watching", "silence-alarm"}, &out, &errw); code != 0 {
		t.Errorf("try with a person: %d %s", code, errw.String())
	}
}

func TestOneSessionCanUseTwoRunbooks(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	rules := filepath.Join(dir, "rules.json")
	both := strings.Replace(alarmRules, `{"rules":[`, `{"rules":[{"match":"pg_dump","workflow":"db-maintenance","step":"take_backup","records":true},`, 1)
	if err := os.WriteFile(rules, []byte(both), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"pg_dump x", "check-emergencies"} {
		if code, _, msg := hookRun(t, dir, "h1", cmd, "--enforce", "--rules", rules); code != 0 {
			t.Fatalf("%s: %s", cmd, msg)
		}
	}
	if _, _, msg := hookRun(t, dir, "h1", "amtool silence add x", "--enforce", "--rules", rules); !strings.Contains(msg, "confirm-someone-is-watching") {
		t.Errorf("the second runbook did not work: %s", msg)
	}
}

// approve does what a person does: takes the command from the message, reads
// what it asks, and types the step name.
func approve(t *testing.T, msg string) {
	t.Helper()
	m := regexp.MustCompile(` confirm (?:--runbooks (?:["']([^"']+)["']|(\S+)) )?(\S+ \S+ [\w-]+)`).FindStringSubmatch(msg)
	if m == nil {
		t.Fatalf("no confirm command in %q", msg)
	}
	args := strings.Fields(m[3])
	if runbooks := m[1] + m[2]; runbooks != "" {
		args = append([]string{"--runbooks", runbooks}, args...)
	}
	var out, errw bytes.Buffer
	if code := confirmStep(args, strings.NewReader(args[len(args)-1]+"\n"), true, confirm.Default(), &out, &errw); code != 0 {
		t.Fatalf("confirm %v: %d %s", args, code, errw.String())
	}
	if !strings.Contains(out.String(), "The agent wants to run this:") {
		t.Errorf("the person was not shown the command: %s", out.String())
	}
}

// jsonText is s as it reads inside a JSON string.
func jsonText(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}
