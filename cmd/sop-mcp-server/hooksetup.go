package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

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
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if len(strings.TrimSpace(string(data))) > 0 {
			if err := json.Unmarshal(data, &settings); err != nil {
				return fmt.Errorf("%s is not valid JSON, left alone", path)
			}
		}
		if _, err := os.Stat(path + ".joltrin-bak"); errors.Is(err, os.ErrNotExist) {
			if err := os.WriteFile(path+".joltrin-bak", data, 0o600); err != nil {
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
	existing, _ := hooks["PreToolUse"].([]any)
	var kept []any
	for _, e := range existing {
		if !isJoltrinHookEntry(e) {
			kept = append(kept, e)
		}
	}
	cmd := commandLine(exe, append([]string{"hook"}, hookArgs...))
	kept = append(kept, map[string]any{
		"matcher": "Bash",
		"hooks":   []any{map[string]any{"type": "command", "command": cmd}},
	})
	hooks["PreToolUse"] = kept
	settings["hooks"] = hooks

	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".joltrin-tmp"
	if err := os.WriteFile(tmp, append(out, '\n'), 0o600); err != nil {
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
