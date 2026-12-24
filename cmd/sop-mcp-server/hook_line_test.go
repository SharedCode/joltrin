package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sharedcode/joltrin/v5/tools/confirm"
)

const backupLine = "pg_dump -Fc prod > b.dump && pg_restore --list b.dump"

// A line that was refused never ran, so nothing in it counts as done.
func TestARefusedLineCountsForNothing(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	if code, _, _ := hookRun(t, dir, "s", backupLine+" && terraform destroy", "--enforce"); code != 2 {
		t.Fatalf("terraform destroy without approval: exit %d, want 2", code)
	}
	if code, _, _ := hookRun(t, dir, "s", "dropdb prod", "--enforce"); code != 2 {
		t.Errorf("the backup never ran, but dropdb was let through: exit %d, want 2", code)
	}
}

// With --warn the line does run, so its steps count.
func TestAWarnedLineStillCounts(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	if _, out, _ := hookRun(t, dir, "s", "terraform destroy; "+backupLine); !strings.Contains(out, "Warn only") {
		t.Fatalf("no warning: %q", out)
	}
	if code, out, errs := hookRun(t, dir, "s", "dropdb prod", "--enforce"); code != 0 {
		t.Errorf("the backup ran, but dropdb was refused: %s%s", out, errs)
	}
}

func TestStepsOnOneLineCountInOrder(t *testing.T) {
	for cmd, want := range map[string]int{
		backupLine + " && dropdb prod":                                                  0,
		"pg_restore --list old.dump; " + backupLine + "; dropdb prod":                   0,
		"pg_restore -d dev old.dump; ls --list; pg_dump -Fc prod > b.dump; dropdb prod": 2,
		"dropdb prod; " + backupLine:                                                    2,
		"dropdb a; " + backupLine + "; dropdb b":                                        2,
		"pg_restore --list b.dump; dropdb prod":                                         2,
		"pg_dump -Fc prod > b.dump && dropdb prod":                                      2,
		"pg_dump -Fc prod > b.dump; pg_restore -l b.dump":                               0,
	} {
		tempHome(t)
		if code, _, _ := hookRun(t, t.TempDir(), "s", cmd, "--enforce"); code != want {
			t.Errorf("%s: exit %d, want %d", cmd, code, want)
		}
	}
}

// Two dangerous commands on one line need one yes each, and each yes works once.
func TestTwoDangersOnOneLineNeedOneYesEach(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	hookRun(t, dir, "s", "terraform plan -destroy", "--enforce")
	hookRun(t, dir, "s", "kubectl get all -n prod", "--enforce")
	const cmd = "terraform destroy && kubectl delete namespace prod"
	hint := regexp.MustCompile(` confirm (\S+) (\S+) ([\w-]+)`)
	for _, want := range []string{"approve-destroy", "approve-delete"} {
		code, _, msg := hookRun(t, dir, "s", cmd, "--enforce")
		m := hint.FindStringSubmatch(msg)
		if code != 2 || m == nil || m[3] != want {
			t.Fatalf("exit %d, asked for %v, want %s", code, m, want)
		}
		if err := confirm.Default().Give(m[1], m[2], m[3]); err != nil {
			t.Fatal(err)
		}
	}
	if code, _, msg := hookRun(t, dir, "s", cmd, "--enforce"); code != 0 {
		t.Fatalf("both were approved, exit %d: %s", code, msg)
	}
	if code, _, _ := hookRun(t, dir, "s", cmd, "--enforce"); code != 2 {
		t.Errorf("the same approvals worked twice: exit %d, want 2", code)
	}
}

// Both commands wait for the same step. The person saw the whole line, so one
// yes covers it, once.
func TestOneYesCoversTheLineThePersonSaw(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	runbooks, rules := filepath.Join(dir, "runbooks.json"), filepath.Join(dir, "rules.json")
	for file, text := range map[string]string{runbooks: twoApprovals, rules: `{"rules":[{"match":"wipe a","workflow":"two","step":"wipe"},{"match":"wipe b","workflow":"two","step":"wipe"}]}`} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func() (int, string) {
		code, _, msg := hookRun(t, dir, "s", "wipe a && wipe b", "--enforce", "--rules", rules, "--runbooks", runbooks)
		return code, msg
	}
	code, msg := run()
	if code != 2 {
		t.Fatal("ran with no approval")
	}
	approve(t, msg)
	if code, msg = run(); code != 0 {
		t.Errorf("refused after the yes: %s", msg)
	}
	if code, _ = run(); code != 2 {
		t.Error("one yes covered the line twice")
	}
}

// Looking a tool up, installing it or writing about it is not using it. After
// any of these there is still no backup, so the drop is refused.
func TestOnlyRunningAStepCountsAsDoingIt(t *testing.T) {
	tempHome(t)
	for _, c := range []struct {
		format string
		counts bool
	}{
		{"which %s", false},
		{"command -v %s && python3 x.py", false},
		{"python3 x.py && type %s", false},
		{"bash -c 'which %s'", false},
		{"sudo -u postgres which %s", false},
		{"/usr/bin/which %s", false},
		{"%s --version", false},
		{"%s -V | python3 x.py", false},
		{"%s --help", false},
		{"man %s", false},
		{"sudo apt-get install -y %s", false},
		{"python3 x.py # %s prod", false},
		{"python3 x.py; # it's time to\n# run %s", false},
		{`python3 x.py && echo "%s done"`, false},
		{"make && git commit -m 'add %s script'", false},
		{"python3 x.py && chmod +x %s", false},
		{"%s prod > b", true},
		{"which %[1]s && %[1]s prod > b", true},
		{"command %s prod > b", true},
		{"PGPASSWORD='a #1' %s prod > b", true},
		{"echo 'it # starts' && %s prod > b", true},
		{"echo a#b && %s prod > b", true},
		{"python3 x.py # note\n%s prod > b", true},
		{"docker exec db %s prod > b", true},
		{"sudo -u postgres %s prod | gzip > b", true},
		{"ssh db '%s prod' > b", true},
		{"%s --verbose -h which prod > b", true},
		{"%s prod > b && psql --version", true},
	} {
		want := 2
		if c.counts {
			want = 0
		}
		dir := t.TempDir()
		hookRun(t, dir, "s", fmt.Sprintf(c.format, "pg_dump"), "--enforce")
		hookRun(t, dir, "s", "pg_restore --list b", "--enforce")
		if code, _, _ := hookRun(t, dir, "s", "dropdb prod", "--enforce"); code != want {
			t.Errorf("dropdb after %q: exit %d, want %d", c.format, code, want)
		}
	}
}

// A rule you wrote yourself counts wherever its text appears, as before.
func TestYourOwnRulesCountAsWritten(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	runbooks, rules := filepath.Join(dir, "runbooks.json"), filepath.Join(dir, "rules.json")
	for file, text := range map[string]string{
		runbooks: `{"workflows":{"w":{"steps":[{"id":"read","establishes":["read"]},{"id":"go","requires":["read"]}]}}}`,
		rules:    `{"rules":[{"match":"RUNBOOK\\.md","workflow":"w","step":"read","records":true},{"match":"launch","workflow":"w","step":"go"}]}`,
	} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mine := []string{"--enforce", "--rules", rules, "--runbooks", runbooks}
	hookRun(t, dir, "s", "less RUNBOOK.md && head RUNBOOK.md", mine...)
	if code, _, msg := hookRun(t, dir, "s", "launch", mine...); code != 0 {
		t.Errorf("reading the runbook did not count: %s", msg)
	}
}
