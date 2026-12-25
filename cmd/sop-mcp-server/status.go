package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

// status answers one question after setup: is Joltrin on? It reads files and
// tries the installed hooks on sample text. It starts no agent and needs no
// network, so it is quick and safe to run often.

type statusEnv struct {
	home, cwd string
	getenv    func(string) string
	hooksDir  func() (string, error)
	// runHook tries an installed hook. nil skips that.
	runHook func(args []string, payload string) (int, string)
}

func realStatusEnv() (statusEnv, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return statusEnv{}, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return statusEnv{}, err
	}
	return statusEnv{home: home, cwd: cwd, getenv: os.Getenv, runHook: realRunHook(), hooksDir: func() (string, error) {
		b, err := exec.Command("git", "rev-parse", "--git-path", "hooks").Output()
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}}, nil
}

func readJSON(path string) map[string]any {
	b, err := pathsafety.ReadFile(path)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

// serverCommand returns the command registered under key.joltrin in a JSON
// config, or "" if there is none.
func serverCommand(cfg map[string]any, key string) string {
	servers, _ := cfg[key].(map[string]any)
	entry, _ := servers["joltrin"].(map[string]any)
	cmd, _ := entry["command"].(string)
	return cmd
}

// codexCommand returns the command in the [mcp_servers.joltrin] table of a
// Codex config.toml, or "" if there is none. It reads only that table.
func codexCommand(toml string) string {
	in := false
	for _, l := range strings.Split(toml, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			in = l == "[mcp_servers.joltrin]"
			continue
		}
		if !in {
			continue
		}
		if k, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == "command" {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}

// registration describes one agent's entry for the status report.
func registration(cmd string) (string, bool) {
	if cmd == "" {
		return "no", false
	}
	if _, err := os.Stat(cmd); err != nil {
		return "registered, but " + cmd + " is missing. Run setup again", false
	}
	return "yes (" + cmd + ")", true
}

func runStatus(args []string, out, errw io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(errw, "usage: sop-mcp-server status")
		return 2
	}
	env, err := realStatusEnv()
	if err != nil {
		fmt.Fprintln(errw, "status:", err)
		return 1
	}
	return writeStatus(env, out)
}

func writeStatus(env statusEnv, out io.Writer) int {
	on, broken := 0, false
	line := func(name, msg string, ok bool) {
		if ok {
			on++
		}
		fmt.Fprintf(out, "  %-18s %s\n", name, msg)
	}

	fmt.Fprintln(out, "Agents that can call Joltrin:")
	msg, ok := registration(serverCommand(readJSON(filepath.Join(env.home, ".claude.json")), "mcpServers"))
	line("Claude Code", msg, ok)

	codexHome := env.getenv("CODEX_HOME")
	if codexHome == "" {
		codexHome = filepath.Join(env.home, ".codex")
	}
	codex, _ := pathsafety.ReadFile(filepath.Join(codexHome, "config.toml"))
	msg, ok = registration(codexCommand(string(codex)))
	line("Codex", msg, ok)
	inFile := func(path, key string) (string, bool) {
		if notJSON(path) {
			return "cannot tell, " + path + " is not plain JSON", false
		}
		return registration(serverCommand(readJSON(path), key))
	}
	msg, ok = inFile(filepath.Join(env.home, ".gemini", "settings.json"), "mcpServers")
	line("Gemini CLI", msg, ok)
	msg, ok = inFile(filepath.Join(env.home, ".cursor", "mcp.json"), "mcpServers")
	line("Cursor", msg, ok)
	// setup writes to the VS Code user profile, setup --vscode to the folder.
	msg, ok = inFile(filepath.Join(vscodeUserDir(runtime.GOOS, env.home), "mcp.json"), "servers")
	if !ok {
		if here, hereOK := inFile(filepath.Join(env.cwd, ".vscode", "mcp.json"), "servers"); hereOK {
			msg, ok = here+" in this folder", true
		} else if msg == "no" {
			msg = here
		}
	}
	line("VS Code", msg, ok)
	// These have a line only when they are on this machine, as in setup.
	desktop := claudeDesktopDir(runtime.GOOS, env.home)
	for _, a := range []struct{ name, dir, file string }{
		{"Claude app", desktop, "claude_desktop_config.json"},
		{"Copilot", filepath.Join(env.home, ".copilot"), "mcp-config.json"},
		{"Antigravity", filepath.Join(env.home, ".gemini", "antigravity"), "mcp_config.json"},
		{"Antigravity CLI", filepath.Join(env.home, ".gemini", "antigravity-cli"), "mcp_config.json"},
	} {
		if _, err := os.Stat(a.dir); err != nil {
			continue
		}
		msg, ok := inFile(filepath.Join(a.dir, a.file), "mcpServers")
		if a.dir == desktop && !ok {
			if found, _ := filepath.Glob(filepath.Join(desktop, "Claude Extensions", "*joltrin*")); len(found) > 0 {
				msg, ok = "yes, as the Joltrin bundle", true
			}
		}
		line(a.name, msg, ok)
	}

	fmt.Fprintln(out, "\nGuards:")
	guard := func(name, msg string) { fmt.Fprintf(out, "  %-18s %s\n", name, msg) }
	settingsFile := filepath.Join(env.home, ".claude", "settings.json")
	settings := readJSON(settingsFile)
	hooks, _ := settings["hooks"].(map[string]any)
	cmdOf := func(event string) (string, bool) {
		entries, _ := hooks[event].([]any)
		for _, e := range entries {
			if !isJoltrinHookEntry(e) {
				continue
			}
			m, _ := e.(map[string]any)
			hs, _ := m["hooks"].([]any)
			for _, h := range hs {
				hm, _ := h.(map[string]any)
				if c, _ := hm["command"].(string); strings.Contains(c, "sop-mcp-server") {
					return c, true
				}
			}
		}
		return "", false
	}
	pre, preOn := cmdOf("PreToolUse")
	_, stopOn := cmdOf("Stop")
	problem := ""
	if preOn && stopOn {
		problem = env.hookProblem("claude", pre)
	}
	switch {
	case notJSON(settingsFile):
		broken = true
		guard("Claude Code hooks", settingsFile+" is not valid JSON, so no hook runs. Fix it, then run setup")
	case problem != "":
		broken = true
		guard("Claude Code hooks", problem)
	case preOn && stopOn && strings.Contains(pre, " --enforce"):
		guard("Claude Code hooks", "on, refusing risky Bash commands")
	case preOn && stopOn && strings.Contains(pre, " --log "):
		guard("Claude Code hooks", "on, observing: risky Bash commands run and are counted. See them with report, refuse them with setup")
	case preOn && stopOn:
		guard("Claude Code hooks", "on, warning about risky Bash commands (run setup again without --warn to refuse them)")
	case preOn || stopOn:
		broken = true
		guard("Claude Code hooks", "only partly installed. Run setup again")
	default:
		guard("Claude Code hooks", "off. Run setup")
	}
	for _, h := range env.otherHooks() {
		msg, ok := env.otherHook(h)
		if msg != "" {
			guard(h.name, msg)
		}
		broken = broken || !ok
	}
	if dir, err := env.hooksDir(); err != nil {
		guard("git pre-commit", "not a git repository here")
	} else if b, err := pathsafety.ReadFile(filepath.Join(dir, "pre-commit")); err == nil && strings.Contains(string(b), preCommitMarker) {
		guard("git pre-commit", "on in this repo (testguard)")
	} else {
		guard("git pre-commit", "off in this repo. Run: sop-mcp-server testguard --install-hook")
	}

	fmt.Fprintln(out, "\nRunbooks:")
	if path := env.getenv("SOP_RUNBOOKS"); path == "" {
		fmt.Fprintln(out, "  built-in database and life-safety runbooks (set SOP_RUNBOOKS or setup --runbooks FILE for your own)")
	} else if _, names, err := loadRunbooks(path); err != nil {
		fmt.Fprintf(out, "  %s does not load: %v\n", path, err)
	} else {
		fmt.Fprintf(out, "  %s (%d: %s)\n", path, len(names), strings.Join(names, ", "))
	}

	fmt.Fprintln(out)
	if on == 0 {
		fmt.Fprintln(out, "Joltrin is not set up. Run: sop-mcp-server setup")
		return 1
	}
	if broken {
		fmt.Fprintln(out, "Joltrin is registered, but a guard above is not working. Fix that line first.")
		return 1
	}
	fmt.Fprintf(out, "Joltrin is registered with %d agent(s). To see it block something, run: sop-mcp-server demo\n", on)
	return 0
}
