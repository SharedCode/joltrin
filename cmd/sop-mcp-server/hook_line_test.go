package main

import (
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
