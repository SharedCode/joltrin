package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallCodexHookPreservesOtherHooksAndIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := os.WriteFile(path, []byte(`{"hooks":{"PreToolUse":[{"matcher":".*","hooks":[{"type":"command","command":"other-hook"}]}],"Stop":[{"hooks":[]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := installCodexHookAt(path, "/opt/joltrin/sop-mcp-server hook --client codex --joltrin-managed-codex-hook --enforce"); err != nil {
			t.Fatal(err)
		}
	}
	got := readJSONMap(t, path)
	hooks := got["hooks"].(map[string]any)
	if hooks["Stop"] == nil {
		t.Fatal("existing event was removed")
	}
	groups := hooks["PreToolUse"].([]any)
	if len(groups) != 2 {
		t.Fatalf("got %d groups, want the existing hook and one Joltrin hook", len(groups))
	}
	if !hasClientHook(groups, "codex") {
		t.Fatalf("Codex hook missing: %#v", groups)
	}
}

func TestRemoveClientHookRequiresJoltrinMarkerAndExactClient(t *testing.T) {
	groups := []any{
		map[string]any{"hooks": []any{
			map[string]any{"command": "/opt/sop-mcp-server hook --client codex"},
			map[string]any{"command": "/opt/sop-mcp-server hook --client gemini --joltrin-managed-gemini-hook"},
			map[string]any{"command": "/opt/sop-mcp-server hook --client codex --joltrin-managed-codex-hook --rules \"C:\\Users\\Jane Doe\\rules.json\""},
		}},
	}
	got := removeClientHook(groups, "codex")
	if len(got) != 1 {
		t.Fatalf("groups lost unrelated hooks: %#v", got)
	}
	hooks := got[0].(map[string]any)["hooks"].([]any)
	if len(hooks) != 2 {
		t.Fatalf("removed unrelated or retained managed Codex hook: %#v", hooks)
	}
}

func TestWindowsHookCommandQuotesExecutableAndPaths(t *testing.T) {
	got := windowsCommandLine(`C:\Program Files\Joltrin\sop-mcp-server.exe`, []string{"hook", "--client", "codex", "--rules", `C:\Users\Jane Doe\rules.json`})
	want := `"C:\Program Files\Joltrin\sop-mcp-server.exe" hook --client codex --rules "C:\Users\Jane Doe\rules.json"`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestInstallGeminiHookUsesBeforeToolAndKeepsSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"theme":"dark","hooks":{"BeforeTool":[{"matcher":"write_file","hooks":[{"type":"command","command":"other-hook"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := installGeminiHookAt(path, "/opt/joltrin/sop-mcp-server hook --client gemini --joltrin-managed-gemini-hook"); err != nil {
			t.Fatal(err)
		}
	}
	got := readJSONMap(t, path)
	if got["theme"] != "dark" {
		t.Fatal("unrelated setting was removed")
	}
	groups := got["hooks"].(map[string]any)["BeforeTool"].([]any)
	if len(groups) != 2 || !hasClientHook(groups, "gemini") {
		t.Fatalf("expected one existing and one Joltrin hook, got %#v", groups)
	}
}

func TestInstallAntigravityHookPreservesOtherEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	orig := `{"other-agent":{"Stop":[{"hooks":[]}]},"joltrin-risk-gate":{"SessionStart":[{"hooks":[{"type":"command","command":"warm-cache"}]}],"PreToolUse":[{"matcher":"run_command","hooks":[{"type":"command","command":"/opt/sop-mcp-server hook --client antigravity --joltrin-managed-antigravity-hook"}]}]}}`
	if err := os.WriteFile(path, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := installAntigravityHookAt(path, "/opt/joltrin/sop-mcp-server hook --client antigravity --joltrin-managed-antigravity-hook --enforce"); err != nil {
			t.Fatal(err)
		}
	}
	got := readJSONMap(t, path)
	if got["other-agent"] == nil {
		t.Fatal("other agent was removed")
	}
	config := got["joltrin-risk-gate"].(map[string]any)
	if config["SessionStart"] == nil || !hasClientHook(config["PreToolUse"], "antigravity") {
		t.Fatalf("existing event or Joltrin hook missing: %#v", config)
	}
}

func TestInstallAntigravityHookAddsToExistingJoltrinGroup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	orig := `{"joltrin-risk-gate":{"SessionStart":[{"hooks":[{"type":"command","command":"warm-cache"}]}],"PreToolUse":[{"matcher":"write_file","hooks":[{"type":"command","command":"review-write"}]}]}}`
	if err := os.WriteFile(path, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := installAntigravityHookAt(path, "/opt/joltrin/sop-mcp-server hook --client antigravity --joltrin-managed-antigravity-hook"); err != nil {
		t.Fatal(err)
	}
	got := readJSONMap(t, path)
	config := got["joltrin-risk-gate"].(map[string]any)
	if config["SessionStart"] == nil {
		t.Fatal("existing SessionStart hook was removed")
	}
	groups := config["PreToolUse"].([]any)
	if len(groups) != 2 || !hasClientHook(groups, "antigravity") {
		t.Fatalf("existing hooks were not preserved alongside Joltrin: %#v", groups)
	}
}

func TestInstallAntigravityHookLeavesInvalidTargetAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	orig := []byte(`{"joltrin-risk-gate":{"PreToolUse":"keep this value"}}`)
	if err := os.WriteFile(path, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := installAntigravityHookAt(path, "/opt/joltrin/sop-mcp-server hook --client antigravity --joltrin-managed-antigravity-hook"); err == nil || !strings.Contains(err.Error(), "must be an array") {
		t.Fatalf("expected a target-type error, got %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(orig) {
		t.Fatalf("invalid config changed: %q, %v", after, err)
	}
}

func TestHookInstallLeavesInvalidJSONAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	orig := []byte("{broken")
	if err := os.WriteFile(path, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := installCodexHookAt(path, "/opt/sop-mcp-server hook --client codex"); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("expected invalid JSON error, got %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(orig) {
		t.Fatalf("invalid config changed: %q, %v", after, err)
	}
}

func TestWriteHookConfigPreservesExistingPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := os.WriteFile(path, []byte(`{"existing":true}`), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	want := before.Mode().Perm()
	if err := writeHookConfig(path, map[string]any{"existing": true, "updated": true}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("got permissions %04o, want existing permissions %04o", got, want)
	}
}

func TestWriteHookConfigCreatesMissingFileAndParent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "hooks.json")
	if err := writeHookConfig(path, map[string]any{"hooks": map[string]any{}}); err != nil {
		t.Fatalf("create first-run config: %v", err)
	}
	got := readJSONMap(t, path)
	if _, ok := got["hooks"]; !ok {
		t.Fatalf("hooks were not written: %#v", got)
	}
}

func TestSetupInstallsSelectedCommandHooks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex-home"))
	code, out, errw := setup(t, "/opt/joltrin/sop-mcp-server", &recorder{}, "--codex-hook", "--gemini-hook", "--antigravity-hook", "--enforce")
	if code != 0 || errw != "" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errw)
	}
	for _, path := range []string{
		filepath.Join(home, "codex-home", "hooks.json"),
		filepath.Join(home, ".gemini", "settings.json"),
		filepath.Join(home, ".gemini", "config", "hooks.json"),
	} {
		b, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(b), "--enforce") {
			t.Fatalf("enforced hook not written to %s: %q, %v", path, b, err)
		}
	}
}

func TestSetupCommandHookComposesWithVSCodeRegistration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	project := t.TempDir()
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(project); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	code, out, errw := setup(t, "/opt/joltrin/sop-mcp-server", &recorder{}, "--codex-hook", "--vscode")
	if code != 0 || errw != "" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errw)
	}
	for _, path := range []string{
		filepath.Join(home, ".codex", "hooks.json"),
		filepath.Join(project, ".vscode", "mcp.json"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("expected setup output %s: %v", path, err)
		}
	}
}

func readJSONMap(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	return got
}
