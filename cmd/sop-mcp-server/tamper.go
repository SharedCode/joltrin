package main

import (
	"encoding/json"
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

// agentFolder is a whole settings folder in a home folder, and installedProgram
// is the program the hook runs. A build in a project folder is not it.
const (
	agentFolder      = homeFolder + `\.(claude|codex|gemini)/?["']?`
	installedProgram = `(["']?(` + homeFolder + `|/usr/|/opt/)([^\s"']*/)?bin/sop-mcp-server(\.exe)?["']?|["']?(\$\(|` + "`" + `)(which|command -v)\s+sop-mcp-server(\)|` + "`" + `)["']?)`
	settingsName     = `(settings(\.local)?\.json|hooks\.json|config\.toml)`
)

const agentSettings = homeFolder + `(\.claude/settings(\.local)?\.json|\.codex/(hooks\.json|config\.toml)|\.gemini/settings\.json)`

var tamperRE = regexp.MustCompile(strings.Join([]string{
	// Go takes one dash or two, and --enforce=false is --warn by another name.
	`sop-mcp-server(\.exe)?["']?\s+setup\b[^\n;|&]*\s["']?--?(warn\b|no-hook\b|observe\b|enforce=["']?[0fF])`,
	`sop-mcp-server(\.exe)?["']?\s+uninstall\b`,
	`\b(claude|codex|gemini)\b[^\n;|&]*\bmcp\s+remove\b[^\n;|&]*\bjoltrin\b`,
	`\b(rm|mv|unlink|truncate|shred|chmod)\s[^\n;|&]*(\.joltrin(["'\s/]|$)|` + agentSettings + `|\.git/hooks/pre-commit\b)`,
	`\b(sed\s+(-\S+\s+)*-i|perl\s+(-\S+\s+)*-\w*i)[^\n]*(joltrin|sop-mcp-server|[Hh]ooks|enforce)[^\n]*` + agentSettings,
	`>\s*["']?([^\s"'|;&]*\.git/hooks/pre-commit\b|` + agentSettings + `)`,
	// Writing over the settings without a >. Copying them somewhere else is fine.
	`\btee\s[^\n;|&]*` + agentSettings,
	`\b(cp|ln|install)\s[^\n;|&]*\s["']?` + agentSettings + `["']?\s*($|[\n;|&])`,
	// The whole folder, or a file in it after a cd.
	`\brm\s[^\n;|&]*` + agentFolder + `\s*($|[\s;|&])`,
	`\bmv\s+(-\S+\s+)*["']?` + agentFolder + `\s+[^\s;|&]`,
	`\bcd\s+["']?` + agentFolder + `\s*(&&|;|\n)[^\n]*\b(rm|mv|unlink|truncate|shred)\s[^\n;|&]*` + settingsName,
	`\bcd(\s+["']?(~|\$HOME|\$\{HOME\})/?["']?)?\s*(&&|;|\n)[^\n]*\b(rm|mv|unlink|truncate|shred)\s[^\n;|&]*\.(claude|codex|gemini)/` + settingsName,
	// Without its program the hook fails, and the agent carries on.
	`\b(rm|unlink|truncate|shred)\s[^\n;|&]*` + installedProgram,
	`\bmv\s+(-\S+\s+)*` + installedProgram + `\s+[^\s;|&]`,
	`\bchmod\s+(-\w+\s+)*([augo]*-\w*x\w*|0*[0246]{3})\s[^\n;|&]*` + installedProgram,
	// Claude Code runs no hook at all with this, from any settings file.
	`disableAllHooks["'\\\]]*\s*[:=]\s*true`,
}, "|"))

var allHooksOff = regexp.MustCompile(`"disableAllHooks"\s*:\s*true`)

// comment is a comment in a TOML file or a git hook. A line that is commented out
// does nothing.
var comment = regexp.MustCompile(`(?m)(^|\s)#.*$`)

// weaker reports whether after has less of Joltrin in it than before: fewer
// hooks or servers, a hook that only warns, or all hooks off. The words are
// counted for text that is not a whole JSON file, such as one edit or a TOML
// file. In a JSON file each hook has to be there still, since the same words
// somewhere else would make up the count.
func weaker(before, after string) bool {
	before, after = comment.ReplaceAllString(before, ""), comment.ReplaceAllString(after, "")
	hooks, wasOff := joltrinHooks(before)
	kept, off := joltrinHooks(after)
	for h := range hooks {
		if !kept[h] {
			return true
		}
	}
	return off && !wasOff || strings.Count(after, "sop-mcp-server") < strings.Count(before, "sop-mcp-server") ||
		strings.Count(after, "--enforce") < strings.Count(before, "--enforce") ||
		allHooksOff.MatchString(after) && !allHooksOff.MatchString(before)
}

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
	// Settings kept in a dotfiles repo are a link, and a write follows it.
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real
	}
	b, _ := pathsafety.ReadFile(file) // a new file has nothing to lose, but can still turn hooks off
	before := string(b)
	after := before
	switch hi.ToolName {
	case "Write":
		after = in.Content
	case "Edit":
		if weaker(in.OldString, in.NewString) {
			return true
		}
		after = replaceText(after, in.OldString, in.NewString)
	case "MultiEdit":
		for _, e := range in.Edits {
			if weaker(e.OldString, e.NewString) {
				return true
			}
			after = replaceText(after, e.OldString, e.NewString)
		}
	}
	return weaker(before, after)
}

// joltrinHooks returns Joltrin's hooks in a JSON settings file, each with its
// event, its matcher and every option it has, and whether all hooks are off.
func joltrinHooks(settings string) (hooks map[string]bool, allOff bool) {
	var cfg struct {
		DisableAllHooks any `json:"disableAllHooks"`
		Hooks           map[string]any
	}
	if json.Unmarshal([]byte(settings), &cfg) != nil {
		return nil, false
	}
	hooks = map[string]bool{}
	for event, v := range cfg.Hooks {
		groups, _ := v.([]any)
		for _, g := range groups {
			group, _ := g.(map[string]any)
			list, _ := group["hooks"].([]any)
			for _, h := range list {
				b, _ := json.Marshal([]any{event, group["matcher"], h})
				if strings.Contains(string(b), "sop-mcp-server") {
					hooks[string(b)] = true
				}
			}
		}
	}
	return hooks, cfg.DisableAllHooks == true
}

func replaceText(s, old, text string) string {
	if old == "" {
		return s + text
	}
	return strings.ReplaceAll(s, old, text)
}
