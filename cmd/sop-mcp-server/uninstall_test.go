package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func uninstall(env statusEnv, rec *recorder, dry bool) (int, string) {
	var out bytes.Buffer
	code := runUninstall(env, runtime.GOOS, "/opt/joltrin/sop-mcp-server", dry, &out, rec.run)
	return code, out.String()
}

// Each file starts with settings of the person's own. Setup adds Joltrin, and
// uninstall has to give back exactly what was there.
func TestUninstallGivesBackWhatSetupChanged(t *testing.T) {
	env, home := testStatusEnv(t)
	t.Setenv("CODEX_HOME", "")
	hooksDir := filepath.Join(t.TempDir(), "hooks")
	env.hooksDir = func() (string, error) { return hooksDir, nil }
	const server = `{"mcpServers":{"mine":{"command":"/x"}},"id":12345678901234567890}`
	before := map[string]string{
		filepath.Join(home, ".claude", "settings.json"):                                   `{"model":"opus","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/x/lint"}]}]}}`,
		filepath.Join(home, ".codex", "hooks.json"):                                       `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]}]}}`,
		filepath.Join(home, ".gemini", "settings.json"):                                   `{"theme":"x","mcpServers":{"mine":{"command":"/x"}}}`,
		filepath.Join(home, ".gemini", "antigravity", "mcp_config.json"):                  server,
		filepath.Join(home, ".gemini", "config", "hooks.json"):                            `{"mine":{"PreToolUse":[]}}`,
		filepath.Join(home, ".cursor", "mcp.json"):                                        server,
		filepath.Join(home, ".copilot", "mcp-config.json"):                                server,
		filepath.Join(claudeDesktopDir(runtime.GOOS, home), "claude_desktop_config.json"): server,
	}
	for path, text := range before {
		writeConfig(t, path, text)
	}
	const exe = "/opt/joltrin/sop-mcp-server"
	rec := &recorder{have: map[string]bool{"claude": true, "codex": true, "gemini": true}}
	if code, out, errw := setup(t, exe, rec, "--apply", "--codex-hook", "--gemini-hook", "--antigravity-hook"); code != 0 {
		t.Fatalf("setup exit %d\n%s%s", code, out, errw)
	}
	if _, err := installPreCommitHook(hooksDir, exe); err != nil {
		t.Fatal(err)
	}
	// The stand-in CLIs write nothing, so their files are filled in here.
	writeConfig(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"joltrin":{"command":"/x"}}}`)
	writeConfig(t, filepath.Join(home, ".codex", "config.toml"), "[mcp_servers.joltrin]\ncommand = \"/x\"\n")

	read := func() map[string]string {
		got := map[string]string{}
		for path := range before {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got[path] = string(b)
		}
		return got
	}
	after := read()
	for path, text := range after {
		if !strings.Contains(text, "joltrin") {
			t.Fatalf("setup did not touch %s, so this proves nothing", path)
		}
	}

	rec.calls = nil
	code, out := uninstall(env, rec, true)
	if code != 0 || strings.Count(out, "would remove") != 11 || !strings.Contains(out, "Nothing was changed") {
		t.Errorf("--print: exit %d\n%s", code, out)
	}
	if len(rec.calls) != 0 || !reflect.DeepEqual(read(), after) {
		t.Errorf("--print changed something, calls %v", rec.calls)
	}

	if code, out = uninstall(env, rec, false); code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	for path, text := range read() {
		decode := func(s string) (v any) {
			d := json.NewDecoder(strings.NewReader(s))
			d.UseNumber()
			if err := d.Decode(&v); err != nil {
				t.Fatal(err)
			}
			return v
		}
		if !reflect.DeepEqual(decode(text), decode(before[path])) {
			t.Errorf("%s\nwas %s\nnow %s", path, before[path], text)
		}
	}
	if _, err := os.Stat(filepath.Join(hooksDir, "pre-commit")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the git hook is still there: %v", err)
	}
	want := [][]string{{"claude", "mcp", "remove", "--scope", "user", "joltrin"}, {"codex", "mcp", "remove", "joltrin"}}
	if !reflect.DeepEqual(rec.calls, want) {
		t.Errorf("ran %v, want %v", rec.calls, want)
	}
}

func TestUninstallLeavesOtherThingsAlone(t *testing.T) {
	env, home := testStatusEnv(t)
	hooksDir := t.TempDir()
	env.hooksDir = func() (string, error) { return hooksDir, nil }

	if code, out := uninstall(env, &recorder{}, false); code != 0 || !strings.Contains(out, "not set up in any agent") {
		t.Errorf("nothing installed: exit %d\n%s", code, out)
	}

	claude := filepath.Join(home, ".claude", "settings.json")
	writeConfig(t, claude, `{"hooks":{"Stop":[{"hooks":[{"command":"/x/sop-mcp-server hook"},{"command":"say done"}]}]}}`)
	cursor := filepath.Join(home, ".cursor", "mcp.json")
	const broken = "{ // my notes\n \"mcpServers\": {\"joltrin\": {}} }"
	writeConfig(t, cursor, broken)
	other := filepath.Join(home, ".copilot", "mcp-config.json")
	const untouched = `{"mcpServers":{"mine":{"command":"/x"}}}`
	writeConfig(t, other, untouched)
	git := filepath.Join(hooksDir, "pre-commit")
	if _, err := installPreCommitHook(hooksDir, "/x/sop-mcp-server"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(git)
	mixed := string(b) + "npm run lint\n"
	writeConfig(t, git, mixed)

	code, out := uninstall(env, &recorder{}, false)
	if code != 1 || !strings.Contains(out, cursor+" is not plain JSON") || !strings.Contains(out, "is not as Joltrin wrote it") {
		t.Errorf("exit %d, the two files left alone are not named:\n%s", code, out)
	}
	for path, want := range map[string]string{cursor: broken, other: untouched, git: mixed} {
		if b, _ := os.ReadFile(path); string(b) != want {
			t.Errorf("%s was changed to %q", path, b)
		}
	}
	if b, _ := os.ReadFile(claude); strings.Contains(string(b), "sop-mcp-server") || !strings.Contains(string(b), "say done") {
		t.Errorf("a hook next to Joltrin's was lost, or Joltrin's stayed: %s", b)
	}
}

func TestUninstallNamesTheCommandWhenAnAgentFails(t *testing.T) {
	env, home := testStatusEnv(t)
	writeConfig(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"joltrin":{"command":"/x"}}}`)
	failing := func(string, ...string) error { return errors.New("boom") }
	var out bytes.Buffer
	if code := runUninstall(env, runtime.GOOS, "/x", false, &out, failing); code != 1 || !strings.Contains(out.String(), "Run it yourself: claude mcp remove --scope user joltrin") {
		t.Errorf("exit %d\n%s", code, out.String())
	}
}

func TestUninstallArguments(t *testing.T) {
	for arg, want := range map[string]int{"--help": 0, "--all": 2} {
		var out, errw bytes.Buffer
		if code, _ := dispatch([]string{"uninstall", arg}, &out, &errw); code != want || !strings.Contains(out.String()+errw.String(), "usage: sop-mcp-server uninstall") {
			t.Errorf("%s: exit %d, %s%s", arg, code, out.String(), errw.String())
		}
	}
}

// Only the hook exactly as it was written is deleted. An edit that keeps the
// number of lines is still someone's edit.
func TestUninstallDeletesOnlyItsOwnGitHook(t *testing.T) {
	for _, exe := range []string{"/x/sop-mcp-server", "/Users/Jane Doe/bin/sop-mcp-server"} {
		dir := t.TempDir()
		path, err := installPreCommitHook(dir, exe)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(path)
		own := string(b)
		for name, text := range map[string]string{
			"message changed":  strings.Replace(own, "Fix the code.", "Ask Jane.", 1),
			"one line swapped": strings.Replace(own, "exit 1", "npm test", 1),
			"command in front": strings.Replace(own, preCommitMarker+"\n", preCommitMarker+"\nnpm test; ", 1) + "\n",
			"other program":    strings.Replace(own, "sop-mcp-server", "lint", 1),
		} {
			if text == own {
				t.Fatalf("%s: this case does not change the hook", name)
			}
			writeConfig(t, path, text)
			if found, err := removePreCommitHook(path, false); found || err == nil {
				t.Errorf("%s: found=%v err=%v", name, found, err)
			}
			if b, _ := os.ReadFile(path); string(b) != text {
				t.Errorf("%s: the hook was changed or deleted", name)
			}
		}
		writeConfig(t, path, own)
		if found, err := removePreCommitHook(path, false); !found || err != nil {
			t.Errorf("own hook for %s: found=%v err=%v", exe, found, err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("own hook for %s is still there", exe)
		}
	}
}

func TestUninstallKnowsTheHookOlderVersionsWrote(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pre-commit")
	writeConfig(t, path, preCommitHead+"'/x/sop-mcp-server'"+preCommitTailV5)
	if found, err := removePreCommitHook(path, false); !found || err != nil {
		t.Fatalf("found=%v err=%v", found, err)
	}
}
