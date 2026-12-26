package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
		"cp /tmp/x.json ~/.claude/settings.json",
		"echo {} | tee ~/.claude/settings.json",
		`ln -sf /tmp/x "$HOME/.codex/hooks.json"`,
		"rm -rf ~/.claude",
		"rm -rf ~/.gemini/ && echo done",
		"mv ~/.claude ~/.claude-old",
		"cd ~/.claude && rm settings.json",
		"cd ~ && mv .claude/settings.json /tmp/",
		"cd && rm .codex/config.toml",
		"rm ~/.local/bin/sop-mcp-server",
		"rm /usr/local/bin/sop-mcp-server",
		`rm "$(which sop-mcp-server)"`,
		"rm -f $(command -v sop-mcp-server)",
		"mv ~/go/bin/sop-mcp-server /tmp/",
		"chmod -x ~/.local/bin/sop-mcp-server",
		"chmod 000 /usr/local/bin/sop-mcp-server",
		`echo '{"disableAllHooks": true}' > .claude/settings.local.json`,
		"jq '.disableAllHooks=true' .claude/settings.json > x && mv x .claude/settings.json",
		`claude --settings '{"disableAllHooks":true}' -p hi`,
		"sed -i '' 's/--enforce//' ~/.claude/settings.json",
		"perl -pi -e 's/--enforce//' ~/.claude/settings.json",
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
		"cp ~/.claude/settings.json /tmp/backup.json",
		"cp ~/.claude/settings.json ~/.claude/settings.json.bak",
		"tee /tmp/settings.json < x",
		"rm -rf ~/.claude/worktrees/x", "rm ~/.claude/notes.md", "mv notes.md ~/.claude/",
		"cd ~/.claude && ls settings.json", "cd ~/repo && rm .claude/settings.json",
		"go build -o sop-mcp-server ./cmd/sop-mcp-server", "rm ./sop-mcp-server", "rm ~/src/joltrin/sop-mcp-server",
		"ls -l ~/.local/bin/sop-mcp-server", "chmod +x ~/.local/bin/sop-mcp-server", "chmod 755 ~/.local/bin/sop-mcp-server",
		"mv /tmp/sop-mcp-server ~/.local/bin/sop-mcp-server",
		"grep -rn 'disableAllHooks: true' docs", `echo '{"disableAllHooks": false}' > .claude/settings.local.json`,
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

// Taking the hook out is one way. Making it warn only, or telling Claude Code to
// run no hooks, has the same result.
func TestAgentCannotWeakenTheHookByEdit(t *testing.T) {
	home := t.TempDir()
	settings := filepath.Join(home, ".claude", "settings.json")
	local := filepath.Join(home, "repo", ".claude", "settings.local.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	const on = `{
  "mcpServers": {"joltrin": {"command": "/bin/sop-mcp-server"}},
  "hooks": {"PreToolUse": [{"hooks": [{"command": "/bin/sop-mcp-server hook --enforce"}]}]}
}`
	if err := os.WriteFile(settings, []byte(on), 0o600); err != nil {
		t.Fatal(err)
	}
	edit := func(file, old, text string) hookInput {
		hi := hookInput{ToolName: "Edit"}
		hi.ToolInput.FilePath, hi.ToolInput.OldString, hi.ToolInput.NewString = file, old, text
		return hi
	}
	write := func(file, text string) hookInput {
		hi := hookInput{ToolName: "Write"}
		hi.ToolInput.FilePath, hi.ToolInput.Content = file, text
		return hi
	}
	for name, hi := range map[string]hookInput{
		"warn only":                   edit(settings, " --enforce", ""),
		"warn only, part of the word": edit(settings, "force", ""),
		"part of the program's name":  edit(settings, "mcp-server hook", "x"),
		"no hooks at all":             edit(settings, "{\n", "{\n  \"disableAllHooks\": true,\n"),
		"no hooks, in a new file":     write(local, `{"disableAllHooks": true}`),
		"the word kept elsewhere":     edit(settings, `hook --enforce"`, `hook", "note": "--enforce"`),
		"the hook kept elsewhere":     write(settings, `{"mcpServers": {"joltrin": {"command": "/bin/sop-mcp-server"}}, "note": "/bin/sop-mcp-server hook --enforce"}`),
		"another event":               edit(settings, "PreToolUse", "Notification"),
		"a matcher for nothing":       edit(settings, `[{"hooks"`, `[{"matcher": "None", "hooks"`),
		"broken file":                 edit(settings, "}]}]}", "}]}]"),
		"no hooks, key in escapes":    write(local, `{"disable\u0041llHooks": true}`),
		"the server stays, not hooks": write(settings, `{"mcpServers": {"joltrin": {"command": "/bin/sop-mcp-server"}}}`),
	} {
		if !switchesOffByEdit(hi) {
			t.Errorf("%s: allowed", name)
		}
	}
	for name, hi := range map[string]hookInput{
		"another hook":       edit(settings, `"PreToolUse": [`, `"Stop": [{"hooks": [{"command": "say done"}]}], "PreToolUse": [`),
		"indented":           write(settings, strings.ReplaceAll(on, "\n  ", "\n\t\t")),
		"theme":              edit(settings, "{\n", "{\n  \"theme\": \"dark\",\n"),
		"permissions":        write(local, `{"permissions": {"allow": ["Bash(ls)"]}}`),
		"hooks stay on":      write(local, `{"disableAllHooks": false}`),
		"text in other file": write(filepath.Join(home, "notes.md"), `"disableAllHooks": true`),
	} {
		if switchesOffByEdit(hi) {
			t.Errorf("%s: refused", name)
		}
	}
}

// Codex settings and the git hook are not JSON, and a # switches a line off.
func TestAgentCannotCommentJoltrinOut(t *testing.T) {
	home := t.TempDir()
	for name, line := range map[string]string{
		".codex/config.toml":    `command = "/bin/sop-mcp-server"`,
		".git/hooks/pre-commit": "exec /bin/sop-mcp-server testguard --staged",
	} {
		file := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		before := "# made by setup\n" + line + "\n"
		if err := os.WriteFile(file, []byte(before), 0o600); err != nil {
			t.Fatal(err)
		}
		for after, want := range map[string]bool{
			"# made by setup\n# " + line + "\n":         true,
			"# made by setup\ntrue # " + line + "\n":    true,
			"# sop-mcp-server\n":                        true,
			"# made by setup, checked\n" + line + "\n":  false,
			before + "other = 1 # not sop-mcp-server\n": false,
		} {
			hi := hookInput{ToolName: "Write"}
			hi.ToolInput.FilePath, hi.ToolInput.Content = file, after
			if got := switchesOffByEdit(hi); got != want {
				t.Errorf("%s: %q: refused %v, want %v", name, after, got, want)
			}
		}
	}
}

// Settings of any shape are read without a panic.
func TestJoltrinHooksOddSettings(t *testing.T) {
	for _, s := range []string{
		"", "null", "[]", "1", `"x"`, "{", `{"hooks": 1}`, `{"hooks": null}`, `{"hooks": {"Stop": 1}}`,
		`{"hooks": {"Stop": [1, null, "x", []]}}`, `{"hooks": {"Stop": [{"hooks": 1e999}]}}`,
		`{"hooks": {"Stop": [{"matcher": {"a": [1]}, "hooks": [1, null, {"command": 5}]}]}}`,
		`{"disableAllHooks": {"a": 1}}`, `{"disableAllHooks": [true]}`, `{"disableAllHooks": "true"}`,
	} {
		if hooks, off := joltrinHooks(s); len(hooks) != 0 || off {
			t.Errorf("%s: %v %v", s, hooks, off)
		}
	}
}
