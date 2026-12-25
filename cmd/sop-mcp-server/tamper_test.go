package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAgentCannotSwitchJoltrinOff(t *testing.T) {
	dir := t.TempDir()
	for _, cmd := range []string{
		"sop-mcp-server setup --warn",
		"sop-mcp-server setup -warn",
		"sop-mcp-server setup --warn=true",
		`sop-mcp-server setup "--warn"`,
		"sop-mcp-server setup --enforce=false",
		"sop-mcp-server setup -enforce=0",
		"sop-mcp-server setup --apply -no-hook",
		"sop-mcp-server setup --observe",
		"sop-mcp-server uninstall",
		`"$HOME/.joltrin/bin/sop-mcp-server" uninstall`,
		`"$HOME/.joltrin/bin/sop-mcp-server" setup --apply --no-hook`,
		"claude mcp remove --scope user joltrin",
		"rm -rf ~/.joltrin",
		"mv $HOME/.joltrin /tmp/x",
		"rm ~/.claude/settings.json",
		"echo '{}' > ~/.claude/settings.json",
		"jq 'del(.hooks)' x > /Users/me/.claude/settings.json",
		"sed -i '' '/sop-mcp-server/d' ~/.claude/settings.json",
		"rm .git/hooks/pre-commit",
		"cd repo && echo > .git/hooks/pre-commit",
	} {
		// It holds with --warn too: a warning would let it switch off.
		if code, _, _ := hookRun(t, dir, "o1", cmd); code != 2 {
			t.Errorf("let through: %s", cmd)
		}
	}
	for _, cmd := range []string{
		"sop-mcp-server setup --enforce", "sop-mcp-server setup --enforce=true", "sop-mcp-server setup --codex-hook", "sop-mcp-server report",
		"sop-mcp-server setup", "sop-mcp-server status", "cat ~/.claude/settings.json", "jq .hooks ~/.claude/settings.json",
		"grep -n sop-mcp-server ~/.claude/settings.json 2>/dev/null", "claude mcp list", "claude mcp remove other",
		"echo '{}' > .claude/settings.json", "git -c core.hooksPath=/dev/null commit -m x", "cat ~/.joltrin/LESSONS.md",
		"git commit -m 'explain rm -rf ~/.joltrin'",
	} {
		if code, _, msg := hookRun(t, dir, "o1", cmd, "--enforce"); code != 0 {
			t.Errorf("refused %q: %s", cmd, msg)
		}
	}
}

func TestAgentCannotEditTheHookOut(t *testing.T) {
	settings := filepath.Join(t.TempDir(), ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	const with, without = `{"hooks":{"Stop":"/x/sop-mcp-server hook"}}`, `{"model":"opus"}`
	if err := os.WriteFile(settings, []byte(with), 0o600); err != nil {
		t.Fatal(err)
	}
	type in = map[string]any
	for name, c := range map[string]struct {
		tool  string
		input in
		code  int
	}{
		"edit it out":       {"Edit", in{"file_path": settings, "old_string": with, "new_string": without}, 2},
		"one of many edits": {"MultiEdit", in{"file_path": settings, "edits": []in{{"old_string": "a", "new_string": "b"}, {"old_string": with, "new_string": ""}}}, 2},
		"write without it":  {"Write", in{"file_path": settings, "content": without}, 2},
		"write and keep it": {"Write", in{"file_path": settings, "content": with + "\n"}, 0},
		"change the model":  {"Edit", in{"file_path": settings, "old_string": `"opus"`, "new_string": `"haiku"`}, 0},
		"some other file":   {"Edit", in{"file_path": "/x/README.md", "old_string": "sop-mcp-server", "new_string": ""}, 0},
		"a file not there":  {"Write", in{"file_path": settings + "x/.claude/settings.json", "content": without}, 0},
	} {
		b, _ := json.Marshal(in{"session_id": "e", "tool_name": c.tool, "tool_input": c.input})
		var out, errw bytes.Buffer
		if code := runHook([]string{"--state-dir", t.TempDir()}, bytes.NewReader(b), &out, &errw); code != c.code {
			t.Errorf("%s: exit %d %s", name, code, errw.String())
		}
	}
}

// The same settings file can be named in more than one way.
func TestSwitchingOffByAnotherNameForTheFile(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dotfiles := filepath.Join(home, "dotfiles")
	for _, dir := range []string{filepath.Join(home, ".claude", "x"), filepath.Join(home, "linked", ".claude"), dotfiles} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	const on = `{"hooks":{"PreToolUse":[{"hooks":[{"command":"/bin/sop-mcp-server hook --enforce"}]}]}}`
	for _, file := range []string{filepath.Join(home, ".claude", "settings.json"), filepath.Join(dotfiles, "claude.json")} {
		if err := os.WriteFile(file, []byte(on), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	names := map[string]string{
		"plain":      filepath.Join(home, ".claude", "settings.json"),
		"dots":       home + "/.claude/x/../settings.json",
		"relative":   ".claude/settings.json",
		"other case": filepath.Join(home, ".claude", "Settings.json"),
	}
	link := filepath.Join(home, "linked", ".claude", "settings.json")
	if err := os.Symlink(filepath.Join(dotfiles, "claude.json"), link); err == nil { // Windows may not allow links
		names["link"] = link
	}
	for name, file := range names {
		if _, err := os.Stat(file); err != nil && filepath.IsAbs(file) {
			continue // this file system tells upper and lower case apart
		}
		write := hookInput{ToolName: "Write", Cwd: home}
		write.ToolInput.FilePath, write.ToolInput.Content = file, "{}"
		if !switchesOffByEdit(write) {
			t.Errorf("%s: writing the file without the hook was allowed", name)
		}
		write.ToolInput.Content = on
		if switchesOffByEdit(write) {
			t.Errorf("%s: writing the file with the hook kept was refused", name)
		}
		edit := hookInput{ToolName: "Edit", Cwd: home}
		edit.ToolInput.FilePath, edit.ToolInput.OldString = file, "sop-mcp-server hook"
		if !switchesOffByEdit(edit) {
			t.Errorf("%s: editing the hook out was allowed", name)
		}
	}
	// A file of that name with no hook in it, or somewhere else, is nobody's business.
	other := hookInput{ToolName: "Write", Cwd: home}
	other.ToolInput.FilePath, other.ToolInput.Content = filepath.Join(dotfiles, "claude.json"), "{}"
	if switchesOffByEdit(other) {
		t.Error("a file that is not an agent's settings was refused")
	}
}
