package main

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

// The shortest way past a guard is to switch it off. These are the ways an
// agent does that from its own tools: Joltrin's own setup, removing its files
// or its registration, and editing the hook out of the agent's settings. A
// person can still do every one of them in a terminal.

const tamperMsg = "Joltrin: this would switch off a check that is on for this person, so an agent may not do it. Fix what was blocked instead. If they want it off, ask them to do it in their own terminal."

// Only the settings in a home folder hold Joltrin's hooks. A project's or a test
// folder's own copy is left alone.
const homeFolder = `(~|\$HOME|\$\{HOME\}|/Users/[^/\s"']+|/home/[^/\s"']+|/root)["']?/`

const agentSettings = homeFolder + `(\.claude/settings(\.local)?\.json|\.codex/(hooks\.json|config\.toml)|\.gemini/settings\.json)`

var tamperRE = regexp.MustCompile(strings.Join([]string{
	// Go takes one dash or two, and --enforce=false is --warn by another name.
	`sop-mcp-server(\.exe)?["']?\s+setup\b[^\n;|&]*\s["']?--?(warn\b|no-hook\b|observe\b|enforce=["']?[0fF])`,
	`sop-mcp-server(\.exe)?["']?\s+uninstall\b`,
	`\b(claude|codex|gemini)\b[^\n;|&]*\bmcp\s+remove\b[^\n;|&]*\bjoltrin\b`,
	`\b(rm|mv|unlink|truncate|shred|chmod)\s[^\n;|&]*(\.joltrin(["'\s/]|$)|` + agentSettings + `|\.git/hooks/pre-commit\b)`,
	`\bsed\s+(-\S+\s+)*-i[^\n]*(joltrin|sop-mcp-server|[Hh]ooks)[^\n]*` + agentSettings,
	`>\s*["']?([^\s"'|;&]*\.git/hooks/pre-commit\b|` + agentSettings + `)`,
}, "|"))

var agentSettingsFile = regexp.MustCompile(`(?i)(\.claude/settings(\.local)?\.json|\.codex/(hooks\.json|config\.toml)|\.gemini/settings\.json|\.git/hooks/pre-commit)$`)

// switchesOffByEdit reports whether a file edit takes Joltrin out of an agent's
// settings. Every other edit to those files is fine.
func switchesOffByEdit(hi hookInput) bool {
	in := hi.ToolInput
	// The same file can be named with dots, from the agent's folder or in other
	// letters. Nothing but an agent's settings file is read.
	file := in.FilePath
	if !filepath.IsAbs(file) {
		file = filepath.Join(hi.Cwd, file)
	}
	file = filepath.Clean(file)
	if !agentSettingsFile.MatchString(filepath.ToSlash(file)) {
		return false
	}
	const mark = "sop-mcp-server"
	switch hi.ToolName {
	case "Edit":
		return strings.Contains(in.OldString, mark) && !strings.Contains(in.NewString, mark)
	case "MultiEdit":
		for _, e := range in.Edits {
			if strings.Contains(e.OldString, mark) && !strings.Contains(e.NewString, mark) {
				return true
			}
		}
	case "Write":
		if strings.Contains(in.Content, mark) {
			return false
		}
		// Settings kept in a dotfiles repo are a link, and a write follows it.
		if real, err := filepath.EvalSymlinks(file); err == nil {
			file = real
		}
		b, err := pathsafety.ReadFile(file)
		return err == nil && strings.Contains(string(b), mark)
	}
	return false
}
