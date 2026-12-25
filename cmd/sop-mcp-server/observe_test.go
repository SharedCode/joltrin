package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// A pilot runs on these three commands: setup --observe, report, setup.
func TestPilotCountsWhatWouldHaveBeenRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	rec := &recorder{have: map[string]bool{"claude": true}}
	report := func() (int, string) {
		var out, errw bytes.Buffer
		code := runReport(nil, &out, &errw)
		return code, out.String() + errw.String()
	}
	if code, out := report(); code != 1 || !strings.Contains(out, "setup --observe") {
		t.Fatalf("report before a pilot: code %d, %s", code, out)
	}
	if code, out, errs := setup(t, "/bin/sop-mcp-server", rec, applyByDefault([]string{"--observe"})...); code != 0 || !strings.Contains(out, "run and are counted") {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	settings := filepath.Join(home, ".claude", "settings.json")
	log := filepath.Join(home, ".joltrin", "decisions.log")
	installed, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(installed), "--log") || !strings.Contains(string(installed), "decisions.log") || strings.Contains(string(installed), "--enforce") {
		t.Fatalf("setup --observe installed: %s", installed)
	}

	dir := t.TempDir()
	const secret = "hunter2"
	for _, c := range []string{"ls -la", "pg_dump prod > a.sql", "PGPASSWORD=" + secret + " dropdb prod", "pulumi destroy --yes; dropdb other"} {
		if code, _, errs := hookRun(t, dir, "s1", c, "--log", log); code != 0 {
			t.Errorf("%q was refused in a pilot: %s", c, errs)
		}
	}
	if code, out := report(); code != 0 || !strings.Contains(out, "Decisions: 4 across 1 traces") ||
		!strings.Contains(out, "allowed:  1") || !strings.Contains(out, "would have been blocked (observe mode): 3") {
		t.Errorf("report: code %d\n%s", code, out)
	}
	b, _ := os.ReadFile(log)
	if strings.Contains(string(b), secret) || strings.Contains(string(b), "dropdb") {
		t.Errorf("the log holds the command: %s", b)
	}
	var first reportLine
	if err := json.Unmarshal(bytes.SplitN(b, []byte("\n"), 2)[0], &first); err != nil || first.Time == "" || first.Step != "take_backup" {
		t.Errorf("first line %+v, %v", first, err)
	}

	// Plain setup ends the pilot.
	if code, out, _ := setup(t, "/bin/sop-mcp-server", rec, applyByDefault(nil)...); code != 0 {
		t.Fatal(out)
	}
	if installed, _ = os.ReadFile(settings); strings.Contains(string(installed), "--log") || !strings.Contains(string(installed), "--enforce") {
		t.Errorf("setup after a pilot does not refuse again: %s", installed)
	}
}

func TestRefusedLineCountsOnlyTheRefusal(t *testing.T) {
	log := filepath.Join(t.TempDir(), "new", "d.log")
	if code, _, _ := hookRun(t, t.TempDir(), "s1", "pg_dump prod > a.sql; dropdb prod", "--enforce", "--log", log); code != 2 {
		t.Fatalf("code %d", code)
	}
	f, err := os.Open(log)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if r, err := buildReport(f, log); err != nil || r.Decisions != 1 || r.Blocked != 1 {
		t.Errorf("%+v %v", r, err)
	}
}

func TestPilotSaysWhenItCannotCount(t *testing.T) {
	folder := t.TempDir() // a folder cannot be opened as the log
	code, out, _ := hookRun(t, t.TempDir(), "s1", "pg_dump prod > a.sql", "--log", folder)
	if code != 0 || !strings.Contains(out, "could not count") {
		t.Errorf("code %d, %s", code, out)
	}
	// It is said next to what would have been refused, not instead of it.
	code, out, _ = hookRun(t, t.TempDir(), "s1", "dropdb prod", "--log", folder)
	if code != 0 || !strings.Contains(out, "could not count") || !strings.Contains(out, "drop_prod_db is blocked") {
		t.Errorf("code %d, %s", code, out)
	}
}

// Someone who asked for a pilot must not be told to run the setup that refuses.
func TestNextStepKeepsTheFlagsThatWereAsked(t *testing.T) {
	const exe = "/opt/joltrin/sop-mcp-server"
	const goRun, installed = "/tmp/go-build1/b001/exe/sop-mcp-server", `"$(go env GOPATH)/bin/sop-mcp-server"`
	for _, c := range []struct {
		exe, want string
		args      []string
	}{
		{exe, exe + " setup --apply --observe\n", []string{"--observe"}},
		{exe, exe + " setup --apply --warn --runbooks 'my rules.json'\n", []string{"--warn", "--runbooks", "my rules.json"}},
		{exe, exe + " setup --apply --lessons 'a $(id) b'\n", []string{"--lessons", "a $(id) b"}}, // a name the shell would run comes back quoted
		{exe, exe + " setup --apply\n", nil},
		{goRun, installed + " setup --print\n", []string{"--print"}},
		{goRun, installed + " setup --apply --observe\n", []string{"--observe"}},
	} {
		if strings.Contains(strings.Join(c.args, " "), "my rules") {
			t.Chdir(t.TempDir())
			if err := os.WriteFile("my rules.json", []byte(goodRunbook), 0o600); err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS == "windows" {
				c.want = strings.ReplaceAll(c.want, "'", `"`)
			}
		}
		_, out, errw := setup(t, c.exe, &recorder{}, applyByDefault(c.args)...)
		if !strings.Contains(out+errw, c.want) {
			t.Errorf("%q: want the next step %q:\n%s%s", c.args, c.want, out, errw)
		}
	}
}

func TestSetupDoesTheWorkUnlessAskedToPrint(t *testing.T) {
	for args, want := range map[string]bool{
		"": true, "--warn": true, "-warn": true, "--observe": true, "--no-hook": true, "--enforce=false": true,
		"--lessons off": true, "--runbooks print": true, "--warn --rules r.json": true,
		"--print": false, "--observe --print": false, "--vscode": false, "--cursor": false, "--vscode-user": false,
		"--codex-hook": false, "--codex-hook --observe": false, "--help": false, "-h": false,
	} {
		in := strings.Fields(args)
		out := applyByDefault(in)
		if got := len(out) == len(in)+1 && out[0] == "--apply"; got != want {
			t.Errorf("setup %s: applies %v, want %v (%q)", args, got, want, out)
		}
	}
	if out := applyByDefault([]string{"--apply"}); len(out) != 1 {
		t.Errorf("--apply twice: %q", out)
	}
}

// Agents run hooks at the same time. Each opens the log for itself, like a
// separate hook process does, and no line may be lost or mixed with another.
func TestHooksAtTheSameTimeKeepTheirLines(t *testing.T) {
	log := filepath.Join(t.TempDir(), "decisions.log")
	const hooks, each = 32, 25
	var wg sync.WaitGroup
	for h := range hooks {
		wg.Go(func() {
			for range each {
				d := reportLine{Event: "execute_step", Trace: strconv.Itoa(h), Step: "drop_prod_db", Outcome: "observed"}
				if err := logDecisions(log, d, d); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	f, err := os.Open(log)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if r, err := buildReport(f, log); err != nil || r.Observed != hooks*each*2 || r.Skipped != 0 || r.Traces != hooks {
		t.Errorf("%+v %v", r, err)
	}
}

// The advice has to work: plain setup does not change a Codex or Gemini hook,
// so telling those users to run it left them with warnings only.
func TestAdviceToRefuseWorksForEachAgent(t *testing.T) {
	for _, c := range []struct {
		client, name string
		install      func(string, []string) (string, error)
	}{
		{"codex", "Codex", installCodexHook},
		{"gemini", "Gemini CLI", installGeminiHook},
	} {
		for mode, args := range map[string][]string{"warning": nil, "observing": {"--log", "/x/decisions.log"}} {
			t.Run(c.client+" "+mode, func(t *testing.T) {
				env, _ := testStatusEnv(t)
				t.Setenv("CODEX_HOME", "")
				exe := fakeExe(t)
				if _, err := c.install(exe, args); err != nil {
					t.Fatal(err)
				}
				line := func() string {
					_, out := status(t, env)
					for _, l := range strings.Split(out, "\n") {
						if strings.Contains(l, c.name+" hooks") {
							return l
						}
					}
					return ""
				}
				flag := "--" + c.client + "-hook"
				if l := line(); !strings.Contains(l, "on, "+mode) || !strings.HasSuffix(l, " setup "+flag) {
					t.Fatalf("status says:\n%s", l)
				}
				if code, _, errs := setup(t, exe, &recorder{}, flag); code != 0 {
					t.Fatal(errs)
				}
				if l := line(); !strings.Contains(l, "on, refusing risky commands") {
					t.Errorf("after following the advice, status says:\n%s", l)
				}
			})
		}
	}
	for client, want := range map[string]string{"claude": "sop-mcp-server setup", "codex": "sop-mcp-server setup --codex-hook"} {
		_, out, errs := hookRun(t, t.TempDir(), "s1", "dropdb prod", "--client", client)
		if !strings.Contains(out+errs, "run: "+want) || client == "claude" && strings.Contains(out+errs, "-hook") {
			t.Errorf("%s is told: %s%s", client, out, errs)
		}
	}
}

// Steps that cannot be saved are never silent, with or without refusing.
func TestHookSaysWhenItCannotSaveAStep(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "probe"), nil, 0o600); err == nil {
		t.Log("this system lets the test write to a read-only folder, nothing to check")
		return
	}
	log := filepath.Join(t.TempDir(), "d.log")
	if code, _, errs := hookRun(t, dir, "s1", "pg_dump prod > a.sql", "--enforce"); code != 2 || !strings.Contains(errs, "could not save") {
		t.Errorf("enforce: code %d, %s", code, errs)
	}
	for _, args := range [][]string{nil, {"--log", log}} {
		if code, out, _ := hookRun(t, dir, "s1", "pg_dump prod > a.sql", args...); code != 0 || !strings.Contains(out, "could not save") {
			t.Errorf("%q: code %d, %s", args, code, out)
		}
		code, out, _ := hookRun(t, dir, "s1", "dropdb prod; pg_dump prod > a.sql", args...)
		if code != 0 || !strings.Contains(out, "could not save") || !strings.Contains(out, "drop_prod_db is blocked") {
			t.Errorf("%q: one warning hides the other: code %d, %s", args, code, out)
		}
	}
}
