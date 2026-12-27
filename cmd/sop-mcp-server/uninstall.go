package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

// uninstall takes back what setup wrote: the server registrations, the agent
// hooks and this repo's git check. Only Joltrin's own entries are touched, and
// a file without one is not written at all. The program and ~/.joltrin stay,
// since the memory in there belongs to the person.

const uninstallUsage = `usage: sop-mcp-server uninstall [--print]
  --print   only list what would be removed, change nothing
`

func uninstallMain(args []string, out, errw io.Writer) int {
	dry := false
	for _, a := range args {
		switch strings.TrimLeft(a, "-") {
		case "print":
			dry = true
		case "h", "help":
			fmt.Fprint(out, uninstallUsage)
			return 0
		default:
			fmt.Fprintf(errw, "uninstall: unknown argument %q\n%s", a, uninstallUsage)
			return 2
		}
	}
	env, err := realStatusEnv()
	if err != nil {
		fmt.Fprintln(errw, "uninstall:", err)
		return 1
	}
	exe, err := os.Executable()
	if err != nil {
		exe = "sop-mcp-server"
	}
	return runUninstall(env, runtime.GOOS, exe, dry, out, runAgentCLI)
}

func runUninstall(env statusEnv, goos, exe string, dry bool, out io.Writer, run func(name string, args ...string) error) int {
	removed, failed := 0, false
	report := func(name, what string, found bool, err error) {
		switch {
		case err != nil:
			fmt.Fprintf(out, "  %-18s failed: %v\n", name, err)
			failed = true
		case found && dry:
			fmt.Fprintf(out, "  %-18s would remove %s\n", name, what)
			removed++
		case found:
			fmt.Fprintf(out, "  %-18s removed %s\n", name, what)
			removed++
		}
	}

	// Claude Code and Codex keep their servers in files that hold much more, so
	// their own command does the removing.
	codexHome := env.getenv("CODEX_HOME")
	if codexHome == "" {
		codexHome = filepath.Join(env.home, ".codex")
	}
	toml, _ := pathsafety.ReadFile(filepath.Join(codexHome, "config.toml"))
	for _, a := range []struct {
		name, cli string
		found     bool
		args      []string
	}{
		{"Claude Code", "claude", serverCommand(readJSON(filepath.Join(env.home, ".claude.json")), "mcpServers") != "", []string{"mcp", "remove", "--scope", "user", "joltrin"}},
		{"Codex", "codex", codexCommand(string(toml)) != "", []string{"mcp", "remove", "joltrin"}},
	} {
		if !a.found {
			continue
		}
		var err error
		if !dry {
			if err = run(a.cli, a.args...); err != nil {
				err = fmt.Errorf("%w. Run it yourself: %s", err, commandLine(a.cli, a.args))
			}
		}
		report(a.name, "the joltrin server", true, err)
	}

	vscode := filepath.Join(env.home, ".config", "Code", "User")
	switch goos {
	case "darwin":
		vscode = filepath.Join(env.home, "Library", "Application Support", "Code", "User")
	case "windows":
		vscode = filepath.Join(env.home, "AppData", "Roaming", "Code", "User")
	}
	gemini := filepath.Join(env.home, ".gemini")
	desktop := claudeDesktopDir(goos, env.home)
	// key is where the file lists its servers. It is "" for a file that holds only
	// hooks: the servers of Claude Code and Codex were removed above, and
	// Antigravity keeps its own in mcp_config.json.
	type file struct{ name, path, key string }
	files := []file{
		{"Claude Code hooks", filepath.Join(env.home, ".claude", "settings.json"), ""},
		{"Codex hooks", filepath.Join(codexHome, "hooks.json"), ""},
		{"Gemini CLI", filepath.Join(gemini, "settings.json"), "mcpServers"},
		{"Antigravity hooks", filepath.Join(gemini, "config", "hooks.json"), ""},
		{"Antigravity", filepath.Join(gemini, "antigravity", "mcp_config.json"), "mcpServers"},
		{"Antigravity CLI", filepath.Join(gemini, "antigravity-cli", "mcp_config.json"), "mcpServers"},
		{"VS Code", filepath.Join(vscode, "mcp.json"), "servers"},
		{"Cursor", filepath.Join(env.home, ".cursor", "mcp.json"), "mcpServers"},
		{"Claude app", filepath.Join(desktop, "claude_desktop_config.json"), "mcpServers"},
		{"Copilot", filepath.Join(env.home, ".copilot", "mcp-config.json"), "mcpServers"},
	}
	if env.cwd != env.home {
		files = append(files,
			file{"VS Code, here", filepath.Join(env.cwd, ".vscode", "mcp.json"), "servers"},
			file{"Cursor, here", filepath.Join(env.cwd, ".cursor", "mcp.json"), "mcpServers"})
	}
	for _, f := range files {
		what, err := removeFromConfig(f.path, f.key, dry)
		report(f.name, what+" from "+f.path, what != "", err)
	}
	if found, _ := filepath.Glob(filepath.Join(desktop, "Claude Extensions", "*joltrin*")); len(found) > 0 {
		fmt.Fprintf(out, "  %-18s has the Joltrin bundle. Remove it in the app: Settings, Extensions\n", "Claude app")
	}
	if hooks, err := env.hooksDir(); err == nil {
		path := filepath.Join(hooks, "pre-commit")
		found, err := removePreCommitHook(path, dry)
		report("git, this repo", path, found, err)
	}

	switch {
	case removed == 0 && !failed:
		fmt.Fprintln(out, "Joltrin is not set up in any agent here.")
	case dry:
		fmt.Fprintf(out, "\nNothing was changed. To remove these: %s uninstall\n", shellQuote(exe))
		return 0
	case removed > 0:
		fmt.Fprintln(out, "\nRestart your agents. Your other settings are as they were.")
	}
	fmt.Fprintln(out, "The git check is per repo: run this again inside any other repo where you added it.")
	fmt.Fprintf(out, "Still on this machine: the program (%s) and, if you used it, its memory in %s. Delete them when you are done.\n", exe, filepath.Join(env.home, ".joltrin"))
	if failed {
		return 1
	}
	return 0
}

// removeFromConfig takes the joltrin server (under key) and Joltrin's hooks out
// of one JSON settings file. what names what was there, "" when nothing was.
func removeFromConfig(path, key string, dry bool) (what string, err error) {
	b, err := pathsafety.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if !bytes.Contains(b, []byte("joltrin")) && !bytes.Contains(b, []byte("sop-mcp-server")) {
		return "", nil
	}
	cfg := map[string]any{}
	if err := decodeSettings(b, &cfg); err != nil {
		return "", fmt.Errorf("%s is not plain JSON, left alone. Take the joltrin entries out by hand", path)
	}
	var parts []string
	if servers, _ := cfg[key].(map[string]any); servers["joltrin"] != nil {
		delete(servers, "joltrin")
		if len(servers) == 0 {
			delete(cfg, key)
		}
		parts = append(parts, "the joltrin server")
	}
	hooks, _ := cfg["hooks"].(map[string]any)
	hadHooks := false
	for event, v := range hooks {
		groups, ok := v.([]any)
		if !ok {
			continue
		}
		kept := removeJoltrinHandlers(groups)
		if kept == nil {
			continue
		}
		hadHooks = true
		if hooks[event] = kept; len(kept) == 0 {
			delete(hooks, event)
		}
	}
	if hadHooks && len(hooks) == 0 {
		delete(cfg, "hooks")
	}
	if _, ok := cfg["joltrin-risk-gate"]; ok { // Antigravity's own form
		delete(cfg, "joltrin-risk-gate")
		hadHooks = true
	}
	if hadHooks {
		parts = append(parts, "the joltrin hooks")
	}
	if len(parts) == 0 {
		return "", nil
	}
	what = strings.Join(parts, " and ")
	if dry {
		return what, nil
	}
	return what, writeHookConfig(path, cfg)
}

// removeJoltrinHandlers drops Joltrin's handlers and any group left empty by
// that. It returns nil when there was none, so the caller can leave the file.
func removeJoltrinHandlers(groups []any) []any {
	kept, found := []any{}, false
	for _, g := range groups {
		m, _ := g.(map[string]any)
		handlers, ok := m["hooks"].([]any)
		if !ok {
			kept = append(kept, g)
			continue
		}
		var others []any
		for _, h := range handlers {
			if !isJoltrinHookEntry(map[string]any{"hooks": []any{h}}) {
				others = append(others, h)
			}
		}
		if len(others) == len(handlers) {
			kept = append(kept, g)
			continue
		}
		found = true
		if len(others) > 0 {
			m["hooks"] = others
			kept = append(kept, m)
		}
	}
	if !found {
		return nil
	}
	return kept
}

// removePreCommitHook deletes the git hook that installPreCommitHook wrote. One
// that was changed since, in any way, is left alone.
func removePreCommitHook(path string, dry bool) (bool, error) {
	b, err := pathsafety.ReadFile(path)
	if err != nil || !strings.Contains(string(b), preCommitMarker) {
		return false, nil
	}
	program, head := strings.CutPrefix(string(b), preCommitHead)
	program, tail := strings.CutSuffix(program, preCommitTail)
	if !tail {
		program, tail = strings.CutSuffix(program, preCommitTailV5)
	}
	if !head || !tail || strings.Contains(program, "\n") || !strings.Contains(program, "sop-mcp-server") {
		return false, fmt.Errorf("%s is not as Joltrin wrote it, left alone. Take the testguard lines out by hand", path)
	}
	if dry {
		return true, nil
	}
	return true, os.Remove(path)
}
