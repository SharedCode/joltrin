package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	// setup writes to the home folder, so tests never see the real one.
	home, err := os.MkdirTemp("", "joltrin-home")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	code := m.Run()
	os.RemoveAll(home)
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
