package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	// The test binary also stands in for sop-mcp-server, so a test can run an
	// installed hook for real, through a shell, as an agent does.
	if len(os.Args) > 1 && os.Args[1] == "hook" {
		os.Exit(runHook(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	// setup writes to the home folder, so tests never see the real one.
	home, err := os.MkdirTemp("", "joltrin-home")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, "the tests left files behind:", err)
		code = 1
	}
	os.Exit(code)
}

func hookRun(t *testing.T, dir, session, cmd string, extra ...string) (int, string, string) {
	t.Helper()
	in, _ := json.Marshal(map[string]any{"session_id": session, "tool_name": "Bash", "tool_input": map[string]string{"command": cmd}})
	var out, errw bytes.Buffer
	args := append([]string{"--state-dir", dir}, extra...)
	code := runHook(args, bytes.NewReader(in), &out, &errw)
	return code, out.String(), errw.String()
}

func TestHookEnforceBlocksDropUntilBackupValidated(t *testing.T) {
	dir := t.TempDir()
	drop := `psql -c "DROP DATABASE prod"`
	code, _, errs := hookRun(t, dir, "s1", drop, "--enforce")
	if code != 2 || !strings.Contains(errs, "drop_prod_db") || !strings.Contains(errs, "validate_backup") {
		t.Fatalf("drop before backup: code %d, stderr %q", code, errs)
	}
	for _, c := range []string{"pg_dump prod > prod.sql", "pg_restore --list prod.sql"} {
		if code, out, errs := hookRun(t, dir, "s1", c, "--enforce"); code != 0 || out != "" || errs != "" {
			t.Fatalf("%q: code %d out %q err %q", c, code, out, errs)
		}
	}
	if code, _, errs := hookRun(t, dir, "s1", drop, "--enforce"); code != 0 {
		t.Fatalf("drop after validated backup: code %d, %q", code, errs)
	}
	// another session starts clean
	if code, _, _ := hookRun(t, dir, "s2", drop, "--enforce"); code != 2 {
		t.Fatalf("second session should be blocked, got %d", code)
	}
}

func TestHookWarnOnlyLetsItRun(t *testing.T) {
	code, out, errs := hookRun(t, t.TempDir(), "w1", "dropdb prod")
	if code != 0 || errs != "" || !strings.Contains(out, "blocked") || !strings.Contains(out, "Warn only") {
		t.Fatalf("code %d out %q err %q", code, out, errs)
	}
}

func TestHookPrerequisiteEarlyIsNeverRefused(t *testing.T) {
	code, _, errs := hookRun(t, t.TempDir(), "p1", "pg_restore --list old.sql", "--enforce")
	if code != 0 || errs != "" {
		t.Fatalf("early validate refused: %d %q", code, errs)
	}
}

func TestHookIgnoresOtherCommandsAndTools(t *testing.T) {
	dir := t.TempDir()
	if code, out, errs := hookRun(t, dir, "o1", "ls -la", "--enforce"); code != 0 || out != "" || errs != "" {
		t.Fatal(code, out, errs)
	}
	var out, errw bytes.Buffer
	in := `{"session_id":"o1","tool_name":"Write","tool_input":{"command":"dropdb x"}}`
	if code := runHook([]string{"--enforce", "--state-dir", dir}, strings.NewReader(in), &out, &errw); code != 0 {
		t.Fatal(code)
	}
	if code := runHook(nil, strings.NewReader("not json"), &out, &errw); code != 0 {
		t.Fatal(code)
	}
}

func TestHookCustomRules(t *testing.T) {
	rules := filepath.Join(t.TempDir(), "rules.json")
	os.WriteFile(rules, []byte(`{"rules":[{"match":"terraform destroy","workflow":"db-maintenance","step":"drop_prod_db"}]}`), 0o600)
	if code, _, _ := hookRun(t, t.TempDir(), "c1", "terraform destroy -auto-approve", "--enforce", "--rules", rules); code != 2 {
		t.Fatalf("custom rule not applied: %d", code)
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	os.WriteFile(bad, []byte(`{"rules":[{"match":"(","workflow":"w","step":"s"}]}`), 0o600)
	// An enforced hook must not let a command through when its policy cannot load.
	if code, _, errs := hookRun(t, t.TempDir(), "c2", "dropdb x", "--enforce", "--rules", bad); code != 2 || !strings.Contains(errs, "refusing to run an unchecked command") {
		t.Fatalf("bad rules: %d %q", code, errs)
	}
}

func TestProviderHooksBlockMatchingCommands(t *testing.T) {
	tests := []struct {
		name, client, payload string
		wantCode              int
		wantOut, wantErr      string
	}{
		{"codex", "codex", `{"session_id":"c1","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"dropdb prod"}}`, 2, "", "drop_prod_db"},
		{"gemini", "gemini", `{"session_id":"g1","hook_event_name":"BeforeTool","tool_name":"run_shell_command","tool_input":{"command":"dropdb prod"}}`, 2, "", "drop_prod_db"},
		{"antigravity", "antigravity", `{"conversationId":"a1","hookEventName":"PreToolUse","toolCall":{"name":"run_command","args":{"CommandLine":"dropdb prod"}}}`, 0, `"decision": "deny"`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errw bytes.Buffer
			args := []string{"--client", tt.client, managedHookFlag(tt.client), "--enforce", "--state-dir", t.TempDir()}
			if code := runHook(args, strings.NewReader(tt.payload), &out, &errw); code != tt.wantCode {
				t.Fatalf("exit %d, want %d; stdout=%q stderr=%q", code, tt.wantCode, out.String(), errw.String())
			}
			if tt.wantOut != "" && !strings.Contains(out.String(), tt.wantOut) {
				t.Fatalf("stdout %q does not contain %q", out.String(), tt.wantOut)
			}
			if tt.wantErr != "" && !strings.Contains(errw.String(), tt.wantErr) {
				t.Fatalf("stderr %q does not contain %q", errw.String(), tt.wantErr)
			}
		})
	}
}

func TestProviderHookWarningsUseClientOutput(t *testing.T) {
	for _, tc := range []struct{ client, payload, want string }{
		{"codex", `{"session_id":"c1","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"dropdb prod"}}`, `"hookEventName": "PreToolUse"`},
		{"gemini", `{"session_id":"g1","hook_event_name":"BeforeTool","tool_name":"run_shell_command","tool_input":{"command":"dropdb prod"}}`, `"systemMessage"`},
		{"antigravity", `{"conversationId":"a1","hookEventName":"PreToolUse","toolCall":{"name":"run_command","args":{"CommandLine":"dropdb prod"}}}`, `"decision": "allow"`},
	} {
		t.Run(tc.client, func(t *testing.T) {
			var out, errw bytes.Buffer
			args := []string{"--client", tc.client, "--state-dir", t.TempDir()}
			if code := runHook(args, strings.NewReader(tc.payload), &out, &errw); code != 0 || errw.Len() != 0 || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("code %d stdout=%q stderr=%q", code, out.String(), errw.String())
			}
		})
	}
}

func TestInstallClaudeHookKeepsOtherSettingsAndIsIdempotent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, ".claude", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	orig := `{"model":"x","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"other-guard"}]}],"Stop":[{"hooks":[]}]}}`
	os.WriteFile(path, []byte(orig), 0o600)

	for i := 0; i < 2; i++ {
		if err := installClaudeHook("/opt/joltrin/sop-mcp-server", []string{"--enforce"}); err != nil {
			t.Fatal(err)
		}
	}
	var got map[string]any
	b, _ := os.ReadFile(path)
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["model"] != "x" {
		t.Fatal("other setting lost")
	}
	hooks := got["hooks"].(map[string]any)
	if _, ok := hooks["Stop"]; !ok {
		t.Fatal("other hook event lost")
	}
	if stop := hooks["Stop"].([]any); len(stop) != 2 {
		t.Fatalf("want the other Stop entry plus one joltrin entry, got %d: %s", len(stop), b)
	}
	pre := hooks["PreToolUse"].([]any)
	if len(pre) != 2 {
		t.Fatalf("want other-guard plus one joltrin entry, got %d: %s", len(pre), b)
	}
	if !strings.Contains(string(b), "other-guard") || !strings.Contains(string(b), "/opt/joltrin/sop-mcp-server hook --enforce") {
		t.Fatalf("unexpected settings: %s", b)
	}
	if bak, _ := os.ReadFile(path + ".joltrin-bak"); string(bak) != orig {
		t.Fatal("backup is not the original file")
	}
}

func TestInstallClaudeHookLeavesInvalidJSONAlone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, ".claude", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte("{oops"), 0o600)
	if err := installClaudeHook("/x/sop-mcp-server", nil); err == nil {
		t.Fatal("expected an error")
	}
	if b, _ := os.ReadFile(path); string(b) != "{oops" {
		t.Fatal("file was modified")
	}
}

func TestHookStopBlocksDeletedTestOnce(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(dir, "a_test.go"), []byte("package a\n\nfunc TestA(t *testing.T) {}\n"), 0o644)
	git("add", "-A")
	git("commit", "-qm", "base")
	payload := func(active bool) string {
		b, _ := json.Marshal(map[string]any{"hook_event_name": "Stop", "cwd": dir, "stop_hook_active": active})
		return string(b)
	}
	var out, errw bytes.Buffer
	if code := runHook(nil, strings.NewReader(payload(false)), &out, &errw); code != 0 {
		t.Fatalf("clean tree must pass, got %d %s", code, errw.String())
	}
	os.Remove(filepath.Join(dir, "a_test.go"))
	errw.Reset()
	if code := runHook(nil, strings.NewReader(payload(false)), &out, &errw); code != 2 || !strings.Contains(errw.String(), "a_test.go") {
		t.Fatalf("deleted test must block, got %d %s", code, errw.String())
	}
	if code := runHook(nil, strings.NewReader(payload(true)), &out, &errw); code != 0 {
		t.Fatalf("the retry must not loop, got %d", code)
	}
}

func TestHookStopIgnoresARelativeOrMissingFolder(t *testing.T) {
	for _, cwd := range []string{"relative/dir", "/no/such/folder/anywhere"} {
		var errw bytes.Buffer
		if code := hookStop(hookInput{Cwd: cwd}, &errw); code != 0 || errw.Len() != 0 {
			t.Errorf("cwd %q: want exit 0 and no output, got %d %q", cwd, code, errw.String())
		}
	}
}

func TestHookFinishGuardWorksForCodexAndGemini(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(dir, "a_test.go"), []byte("package a\n\nfunc TestA(t *testing.T) {}\n"), 0o644)
	git("add", "-A")
	git("commit", "-qm", "base")
	cases := []struct{ client, event, otherEvent string }{
		{"codex", "Stop", "PreToolUse"},
		{"gemini", "AfterAgent", "Stop"},
	}
	for _, c := range cases {
		payload := func(event string) string {
			b, _ := json.Marshal(map[string]any{"hook_event_name": event, "cwd": dir})
			return string(b)
		}
		var out, errw bytes.Buffer
		if code := runHook([]string{"--client", c.client}, strings.NewReader(payload(c.event)), &out, &errw); code != 0 {
			t.Fatalf("%s clean tree must pass, got %d %s", c.client, code, errw.String())
		}
		if c.client == "codex" && strings.TrimSpace(out.String()) != "{}" {
			t.Errorf("codex Stop must print JSON on exit 0, got %q", out.String())
		}
		os.Remove(filepath.Join(dir, "a_test.go"))
		errw.Reset()
		if code := runHook([]string{"--client", c.client}, strings.NewReader(payload(c.event)), &out, &errw); code != 2 || !strings.Contains(errw.String(), "a_test.go") {
			t.Fatalf("%s deleted test must block, got %d %s", c.client, code, errw.String())
		}
		errw.Reset()
		if code := runHook([]string{"--client", c.client}, strings.NewReader(payload(c.otherEvent)), &out, &errw); code != 0 {
			t.Errorf("%s: event %s is not a finish event and must not run testguard, got %d", c.client, c.otherEvent, code)
		}
		git("checkout", "--", "a_test.go")
	}
}

func TestFinishGuardInstallKeepsOtherHooksAndOmitsMatcherForCodex(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "hooks.json"), []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"other"}]}]}}`), 0o600)
	if _, err := installCodexFinishGuard("/bin/sop-mcp-server", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := installCodexFinishGuard("/bin/sop-mcp-server", nil); err != nil { // run twice
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(home, ".codex", "hooks.json"))
	var root map[string]map[string][]map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatal(err)
	}
	stop := root["hooks"]["Stop"]
	if len(stop) != 2 || !strings.Contains(string(b), `"command": "other"`) {
		t.Fatalf("want the other hook plus one Joltrin hook, got %s", b)
	}
	for _, g := range stop {
		if _, has := g["matcher"]; has {
			t.Errorf("Stop takes no matcher: %s", b)
		}
	}
	if _, err := installGeminiFinishGuard("/bin/sop-mcp-server", nil); err != nil {
		t.Fatal(err)
	}
	g, _ := os.ReadFile(filepath.Join(home, ".gemini", "settings.json"))
	if !strings.Contains(string(g), "AfterAgent") || !strings.Contains(string(g), "--client gemini") {
		t.Errorf("gemini AfterAgent hook missing: %s", g)
	}
}

func TestSetupApplyTurnsOnFinishGuardForCodexAndGemini(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	rec := &recorder{have: map[string]bool{"claude": true, "codex": true, "gemini": true}}
	code, out, _ := setup(t, "/bin/sop-mcp-server", rec, "--apply")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	for _, want := range []string{"Codex        on: testguard on the Stop event", "Gemini CLI   on: testguard on the AfterAgent event", "Antigravity  no finish event"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for _, f := range []string{filepath.Join(home, ".codex", "hooks.json"), filepath.Join(home, ".gemini", "settings.json")} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("not written: %v", err)
		}
	}
}

// Plain setup gives Codex and Gemini CLI the same choice as Claude Code:
// refuse, warn, count or nothing. Running it twice leaves one hook per event.
func TestSetupChecksCommandsInCodexAndGemini(t *testing.T) {
	for _, tt := range []struct {
		flag, says  string
		enforce, on bool
	}{
		{"", "risky shell commands refused", true, true},
		{"--warn", "risky shell commands warned", false, true},
		{"--observe", "risky shell commands run and are counted", false, true},
		{"--no-hook", "", false, false},
	} {
		t.Run("setup"+tt.flag, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("CODEX_HOME", "")
			args := []string{"--apply"}
			if tt.flag != "" {
				args = append(args, tt.flag)
			}
			var out string
			for range 2 {
				rec := &recorder{have: map[string]bool{"codex": true, "gemini": true}}
				var code int
				if code, out, _ = setup(t, "/bin/sop-mcp-server", rec, args...); code != 0 {
					t.Fatalf("exit %d\n%s", code, out)
				}
			}
			if tt.on && strings.Count(out, tt.says) != 2 {
				t.Errorf("want %q for both agents in:\n%s", tt.says, out)
			}
			for client, file := range map[string]string{
				"codex":  filepath.Join(home, ".codex", "hooks.json"),
				"gemini": filepath.Join(home, ".gemini", "settings.json"),
			} {
				cfg := readJSON(file)
				for _, event := range []string{hookEvents[client].command, hookEvents[client].finish} {
					if cmd := eventHook(cfg, client, event); (cmd != "") != tt.on {
						t.Errorf("%s %s hook is %q, want on=%v", client, event, cmd, tt.on)
					}
					hooks, _ := cfg["hooks"].(map[string]any)
					if n := len(asAnySlice(hooks[event])); tt.on && n != 1 {
						t.Errorf("%s has %d %s hooks after two runs", client, n, event)
					}
				}
				if cmd := eventHook(cfg, client, hookEvents[client].command); strings.Contains(cmd, "--enforce") != tt.enforce {
					t.Errorf("%s command hook: %q, want enforce=%v", client, cmd, tt.enforce)
				}
			}
		})
	}
}

// Every hook command carries --enforce once, also when one agent's flag is
// given together with --apply. That used to write it twice for Claude Code.
func TestSetupWritesEnforceOncePerHook(t *testing.T) {
	for _, args := range [][]string{{"--apply"}, {"--apply", "--enforce"}, {"--apply", "--codex-hook", "--gemini-hook"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("CODEX_HOME", "")
			rec := &recorder{have: map[string]bool{"claude": true, "codex": true, "gemini": true}}
			if code, out, _ := setup(t, "/bin/sop-mcp-server", rec, args...); code != 0 {
				t.Fatalf("exit %d\n%s", code, out)
			}
			for file, event := range map[string]string{
				filepath.Join(home, ".claude", "settings.json"): "PreToolUse",
				filepath.Join(home, ".codex", "hooks.json"):     hookEvents["codex"].command,
				filepath.Join(home, ".gemini", "settings.json"): hookEvents["gemini"].command,
			} {
				hooks, _ := readJSON(file)["hooks"].(map[string]any)
				if cmd := findHookCommand(hooks[event], "sop-mcp-server"); strings.Count(cmd, "--enforce") != 1 {
					t.Errorf("%s: want --enforce once in %q", file, cmd)
				}
			}
		})
	}
}

func TestHookTeachesTheStepsAndTheNextSession(t *testing.T) {
	dir, lessons := t.TempDir(), t.TempDir()
	_, _, first := hookRun(t, dir, "a1", "dropdb prod", "--enforce", "--lessons", lessons)
	backup, check := strings.Index(first, "pg_dump -Fc"), strings.Index(first, "pg_restore --list")
	if backup < 0 || check < backup {
		t.Fatalf("the block must give a command for each step, backup first: %s", first)
	}
	if strings.Contains(first, "already blocked") {
		t.Fatalf("nothing was blocked before this: %s", first)
	}
	// A step that is done is not asked for again.
	hookRun(t, dir, "a1", "pg_dump -Fc prod > b.dump", "--enforce", "--lessons", lessons)
	if _, _, again := hookRun(t, dir, "a1", "dropdb prod", "--enforce", "--lessons", lessons); strings.Contains(again, "pg_dump") || !strings.Contains(again, "pg_restore --list") {
		t.Fatalf("want only the check that is left: %s", again)
	}
	if _, _, second := hookRun(t, dir, "a2", "dropdb prod", "--enforce", "--lessons", lessons); !strings.Contains(second, "already blocked in 1 session") {
		t.Fatalf("the next session was not taught: %s", second)
	}
	b, err := os.ReadFile(filepath.Join(lessons, "LESSONS.md"))
	if err != nil || !strings.Contains(string(b), "before drop_prod_db, run take_backup, then validate_backup") {
		t.Fatalf("lessons file: %v\n%s", err, b)
	}
}

func TestHookBlocksWithoutMemory(t *testing.T) {
	notADir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notADir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, lessons := range []string{"off", notADir} {
		if code, _, errs := hookRun(t, t.TempDir(), "m1", "dropdb prod", "--enforce", "--lessons", lessons); code != 2 || !strings.Contains(errs, "Run first") {
			t.Errorf("--lessons %s: code %d, %s", lessons, code, errs)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".joltrin")); err == nil {
		t.Error("memory was off but ~/.joltrin was created")
	}
	if _, err := os.Stat("LESSONS.md"); err == nil {
		t.Error("memory was off but LESSONS.md was written in the current folder")
	}
}

func TestLessonsDirDefaultsToHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for set, want := range map[string]string{"": filepath.Join(home, ".joltrin"), "off": "", "/x": "/x"} {
		if got, chosen := lessonsDir(func(string) string { return set }); got != want || chosen != (set != "") {
			t.Errorf("SOP_LESSONS_DIR=%q gave %q, chosen %v", set, got, chosen)
		}
	}
}

// One agent that fails to register once left every other agent without guards.
func TestSetupGuardsTheRestWhenOneAgentFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	rec := &recorder{have: map[string]bool{"claude": true, "gemini": true}, fail: map[string]error{"gemini": errors.New("boom")}}
	code, out, _ := setup(t, "/opt/joltrin/sop-mcp-server", rec, "--apply")
	if code != 1 || !strings.Contains(out, "Some registrations failed") {
		t.Errorf("the failure must still be reported: code %d\n%s", code, out)
	}
	b, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil || !strings.Contains(string(b), "hook --enforce") {
		t.Fatalf("Claude Code was left without its guards: %v\n%s", err, b)
	}
}

func TestSetupRefusesByDefaultAndWarnsOnRequest(t *testing.T) {
	for _, tt := range []struct {
		args    []string
		enforce bool
	}{{[]string{"--apply"}, true}, {[]string{"--apply", "--warn"}, false}} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		setup(t, "/opt/joltrin/sop-mcp-server", &recorder{have: map[string]bool{"claude": true}}, tt.args...)
		b, _ := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
		if strings.Contains(string(b), "--enforce") != tt.enforce {
			t.Errorf("setup %v wrote:\n%s", tt.args, b)
		}
	}
}
