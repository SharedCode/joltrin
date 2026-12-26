package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

// claudeHookCommand is the hook as Claude Code runs it: with sh, which is Git
// Bash on Windows. An unquoted backslash is lost there, so a Windows path is
// written with forward slashes, which PowerShell runs too.
func claudeHookCommand(goos, exe string, args []string) string {
	if goos == "windows" {
		exe = strings.ReplaceAll(exe, `\`, "/")
	}
	cmd := quoteFor("sh", exe) + " hook"
	for _, a := range args {
		cmd += " " + quoteFor("sh", a)
	}
	return cmd
}

// installClaudeHook adds Joltrin's PreToolUse hook for Bash to Claude Code's
// user settings. Running it again replaces its own entry and leaves every other
// setting and hook alone. The file is copied to settings.json.joltrin-bak the
// first time, and a file that is not valid JSON is never touched.
func installClaudeHook(exe string, hookArgs []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := filepath.Join(home, ".claude", "settings.json")
	settings := map[string]any{}
	data, err := pathsafety.ReadFile(path)
	switch {
	case err == nil:
		if len(strings.TrimSpace(string(data))) > 0 {
			if err := decodeSettings(data, &settings); err != nil {
				return fmt.Errorf("%s is not valid JSON, left alone", path)
			}
		}
		if _, err := os.Stat(path + ".joltrin-bak"); errors.Is(err, os.ErrNotExist) {
			if err := pathsafety.WriteFile(path+".joltrin-bak", data, 0o600); err != nil {
				return err
			}
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return err
	}

	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	cmd := claudeHookCommand(runtime.GOOS, exe, hookArgs)
	// PreToolUse checks Bash commands against the runbook order, and edits only
	// for taking Joltrin out of an agent's settings. Stop runs
	// testguard when the agent says it is done, so an edited-to-pass test is
	// sent back to the agent instead of reaching a commit.
	for _, ev := range []struct{ name, matcher string }{{"PreToolUse", "Bash|Edit|MultiEdit|Write"}, {"Stop", ""}} {
		existing, _ := hooks[ev.name].([]any)
		var kept []any
		for _, e := range existing {
			if !isJoltrinHookEntry(e) {
				kept = append(kept, e)
			}
		}
		entry := map[string]any{
			"hooks": []any{map[string]any{"type": "command", "command": cmd}},
		}
		if ev.matcher != "" {
			entry["matcher"] = ev.matcher
		}
		hooks[ev.name] = append(kept, entry)
	}
	settings["hooks"] = hooks

	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".joltrin-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(append(out, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// isJoltrinHookEntry recognizes an entry this program wrote earlier: a command
// that runs sop-mcp-server with the hook word.
func isJoltrinHookEntry(e any) bool {
	m, _ := e.(map[string]any)
	hs, _ := m["hooks"].([]any)
	for _, h := range hs {
		hm, _ := h.(map[string]any)
		c, _ := hm["command"].(string)
		if strings.Contains(c, "sop-mcp-server") && strings.Contains(c, " hook") {
			return true
		}
	}
	return false
}
