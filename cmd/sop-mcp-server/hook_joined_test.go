package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The hook sees a line before it runs. A step on that line is only sure to have
// worked by the time a later command runs when && joins them.
func TestAStepOnTheSameLineCountsOnlyWhenAndJoinsIt(t *testing.T) {
	const dump, check = "pg_dump -Fc prod > b.dump", "pg_restore --list b.dump"
	for cmd, want := range map[string]int{
		// A failed backup or check stops the line before dropdb.
		dump + " && " + check + " && dropdb prod":                         0,
		dump + " 2>&1 && " + check + " &>/dev/null && dropdb prod":        0,
		dump + " && " + check + " && psql -c 'a; b || c' && dropdb prod":  0,
		"cd /srv; " + dump + " && " + check + " && dropdb prod":           0,
		dump + " &&\n" + check + " &&\ndropdb prod":                       0,
		"ssh db \"" + dump + " && " + check + "\" && dropdb prod":         0,
		"cat b.dump | validate_backup; " + dump + " && dropdb prod":       2,
		dump + " ; " + check + " ; dropdb prod":                           2,
		dump + " && " + check + "; dropdb prod":                           2,
		dump + "; " + check + " && dropdb prod":                           2,
		dump + "\n" + check + "\ndropdb prod":                             2,
		dump + " || true; " + check + " || true; dropdb prod":             2,
		dump + " && " + check + " || dropdb prod":                         2,
		dump + " && " + check + " || true && dropdb prod":                 2,
		dump + " & " + check + " & dropdb prod":                           2,
		dump + " && " + check + " | head -5 && dropdb prod":               2,
		"bash -c \"" + dump + "; " + check + "\" && dropdb prod":          2,
		dump + " && " + check + " # it's fine\n true # it's\ndropdb prod": 2,
		dump + " && " + check + " $'\\'' ; dropdb prod '":                 2,
		"git fetch origin; git push --force origin main":                  2,
	} {
		tempHome(t)
		code, _, msg := hookRun(t, t.TempDir(), "s", cmd, "--enforce")
		if code != want {
			t.Errorf("%q: exit %d, want %d", cmd, code, want)
		}
		if tip := strings.Contains(msg, "&&"); code == 2 && strings.Contains(cmd, check) && !tip {
			t.Errorf("%q: the refusal does not say how to fix the line: %s", cmd, msg)
		}
	}
}

// Steps of an earlier command are not touched by how this line is joined.
func TestStepsOfAnEarlierCommandStillCount(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	for _, cmd := range []string{"pg_dump -Fc prod > b.dump", "pg_restore --list b.dump", "date; dropdb prod"} {
		if code, _, msg := hookRun(t, dir, "s", cmd, "--enforce"); code != 0 {
			t.Fatalf("%q: exit %d: %s", cmd, code, msg)
		}
	}
	if code, _, msg := hookRun(t, t.TempDir(), "s", "dropdb prod", "--enforce"); code != 2 || strings.Contains(msg, "&&") {
		t.Errorf("a lone command got the tip about joining: exit %d: %s", code, msg)
	}
}

// A real shell is the judge: on a line that is let through, dropdb never runs
// after a backup or a check that failed.
func TestTheShellAgreesWithWhatIsLetThrough(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal("this test needs a real sh, on Windows the one from Git: ", err)
	}
	joins := []string{" && ", " ; ", " || ", " | ", " & ", "\n", " &&\n ", " && true && ", " && true ; ", " || true && ", " | cat && ", " 2>&1 && ", "; true && "}
	rules, err := loadHookRules("")
	if err != nil {
		t.Fatal(err)
	}
	let := 0
	for _, a := range joins {
		for _, b := range joins {
			line := "pg_dump prod" + a + "pg_restore --list b" + b + "dropdb prod"
			safe := true
			for _, r := range inLineOrder(rules, line) {
				safe = safe && !r.notJoined
			}
			var script strings.Builder
			for _, fails := range []string{"10", "01", "11"} {
				script.WriteString("(pg_dump() { return " + fails[:1] + "; }; pg_restore() { return " + fails[1:] + "; }; dropdb() { echo DROPPED; }\n" + line + "\n)\n")
			}
			out, _ := exec.Command(sh, "-c", script.String()).Output()
			if dropped := strings.Contains(string(out), "DROPPED"); safe && dropped {
				t.Errorf("let through, but the shell dropped the database after a failure: %q", line)
			}
			tempHome(t)
			code, _, _ := hookRun(t, t.TempDir(), "s", line, "--enforce")
			if (code == 0) != safe {
				t.Errorf("%q: exit %d, joined all the way: %v", line, code, safe)
			}
			if safe {
				let++
			}
		}
	}
	if let != 16 { // " && ", " &&\n ", " && true && " and " 2>&1 && ", twice
		t.Errorf("%d lines were let through, want 16", let)
	}
}
