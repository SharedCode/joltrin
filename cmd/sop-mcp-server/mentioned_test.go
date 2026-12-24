package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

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
		{"env which %s", false},
		{"nohup which %s", false},
		{"PATH=/opt/bin which %s", false},
		{"sudo env A=1 /usr/bin/which %s", false},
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
		{"env PGHOST=db %s prod > b", true},
		{"nohup nice -n 5 %s prod > b", true},
		{"time /usr/local/bin/%s prod > b", true},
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
