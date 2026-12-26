package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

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
		"pg_restore --list old.dump; " + backupLine + " && dropdb prod":                 0,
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

// Agents write long commands over several lines, with a backslash at the end of
// each. The shell runs them as one, so the rules must read them as one.
func TestACommandSplitOverLinesIsStillChecked(t *testing.T) {
	tempHome(t)
	for _, cmd := range []string{
		"terraform \\\n  destroy -auto-approve",
		"aws --profile p \\\n  rds \\\n  delete-db-instance --db-instance-identifier prod",
		"git push \\\n  --force \\\n  origin main",
		"rm -rf \\\n  ~",
		"drop\\\ndb prod",
		"sop-mcp-server \\\n  confirm infrastructure-destroy r approve-destroy",
		"sop-mcp-server setup \\\n  --warn",
		// A comment ends at the end of its line, whatever its last character is.
		"# clean up\\\ndropdb prod",
		"ls # clean up\\\ndropdb prod",
	} {
		if code, _, _ := hookRun(t, t.TempDir(), "s", cmd, "--enforce"); code != 2 {
			t.Errorf("%q ran: exit %d, want 2", cmd, code)
		}
	}
	dir := t.TempDir()
	for _, cmd := range []string{
		"terraform \\\n  plan",
		"git push \\\n  --force \\\n  origin feature",
		"git push origin main \\\n  && rm \\\n  -f x",
		"pg_dump \\\n  -Fc prod > b",
		"pg_restore \\\n  --list b",
		"dropdb \\\n  prod",
	} {
		if code, _, msg := hookRun(t, dir, "s", cmd, "--enforce"); code != 0 {
			t.Errorf("%q refused: %s", cmd, msg)
		}
	}
}

// The wanted lines are what bash makes of them.
func TestJoinLines(t *testing.T) {
	for in, want := range map[string]string{
		"a b":                            "a b",
		"a \\\n b":                       "a  b",
		"drop\\\ndb":                     "dropdb",
		"a # one\nb\nte\\\nrraform":      "a # one\nb\nterraform",
		"a # one\\\nb":                   "a # one b",
		"a # one\\\nb\\\nc":              "a # one b c",
		"a # one\\\nb\nte\\\nrraform":    "a # one b\nterraform",
		"a\nb # two\\\ndropdb":           "a\nb # two dropdb",
		"a \\\r\n b":                     "a \\\r\n b",
		"te\\\nrraform # x\nrm \\\n -rf": "terraform # x\nrm  -rf",
	} {
		if got := joinLines(in); got != want {
			t.Errorf("joinLines(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestJoiningLinesStaysFast(t *testing.T) {
	long := strings.Repeat("x\\\n", 300_000)
	start := time.Now()
	if got := joinLines(long); len(got) != 300_000 {
		t.Fatalf("joined to %d characters", len(got))
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %s", d)
	}
}
