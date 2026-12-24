package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

// A line in a settings file does not show that a hook works: its program may be
// gone, or its rules may not load, and the agent carries on without a word. So
// status hands the installed hook two sample commands and reads the answer. The
// hook only judges the text. Nothing in the samples is run, and with no session
// id nothing is saved.

// hookWord is a word as shellQuote writes it: '...' with each inner quote as
// '\”, or plain.
var hookWord = regexp.MustCompile(`'(?:[^']|'\\'')*'|[^' ]+`)

// hookArgs undoes what setup does to write a hook command. status only runs
// Joltrin's own hook, never what else a settings file may say, so ok is true
// only when writing the words again gives the exact same command. Shell syntax,
// double quotes and extra spaces are refused.
func hookArgs(command string) (args []string, ok bool) {
	for _, w := range hookWord.FindAllString(command, -1) {
		if w[0] == '\'' {
			w = strings.ReplaceAll(w[1:len(w)-1], `'\''`, `'`)
		}
		args = append(args, w)
	}
	if len(args) < 2 || filepath.Base(args[0]) != "sop-mcp-server" || args[1] != "hook" {
		return nil, false
	}
	return args, commandLine(quoteFor("sh", args[0]), args[1:]) == command
}

// runInstalledHook runs Joltrin's hook with a sample, without a shell.
func runInstalledHook(args []string, payload string) (code int, output string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, args[0], args[1:]...)
	c.Stdin = strings.NewReader(payload)
	c.WaitDelay = time.Second
	b, err := c.CombinedOutput()
	if err != nil && c.ProcessState == nil {
		return 127, err.Error() // what a shell answers when it cannot start a program
	}
	return c.ProcessState.ExitCode(), string(b)
}

// hookProblem returns what is wrong with an installed hook, or "".
func (env statusEnv) hookProblem(client, command string) string {
	if env.runHook == nil {
		return ""
	}
	args, ok := hookArgs(command)
	if !ok {
		return "installed, but not with the command setup writes, so status did not try it. Run setup again"
	}
	sample := func(cmd string) string {
		b, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "tool_input": map[string]string{"command": cmd}})
		return string(b)
	}
	refused := func(code int, out string) bool {
		if client == "antigravity" {
			return code == 0 && strings.Contains(out, `"deny"`)
		}
		return code == 2
	}
	code, out := env.runHook(args, sample("sop-mcp-server setup --no-hook"))
	switch {
	case code == 126 || code == 127:
		return "installed, but its program is missing, so nothing is checked. Run setup again"
	case !refused(code, out):
		return "installed, but it let through a command it must refuse. Run setup again"
	}
	code, out = env.runHook(args, sample("true"))
	if refused(code, out) || strings.Contains(out, "rules not loaded") {
		why, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
		return "on, but its rules do not load: " + why
	}
	return ""
}

func realRunHook() func([]string, string) (int, string) {
	if runtime.GOOS == "windows" {
		return nil // agents there do not share one way to start a hook
	}
	return runInstalledHook
}

// findHookCommand returns the first command in a hooks config that has mark.
func findHookCommand(v any, mark string) string {
	switch v := v.(type) {
	case map[string]any:
		if c, _ := v["command"].(string); strings.Contains(c, mark) {
			return c
		}
		for _, x := range v {
			if c := findHookCommand(x, mark); c != "" {
				return c
			}
		}
	case []any:
		for _, x := range v {
			if c := findHookCommand(x, mark); c != "" {
				return c
			}
		}
	}
	return ""
}

// hookEvents names the event that checks a command and the one that runs
// testguard at the end. Plain setup only installs the second for these agents.
var hookEvents = map[string]struct{ command, finish string }{
	"codex":  {"PreToolUse", "Stop"},
	"gemini": {"BeforeTool", "AfterAgent"},
}

// eventHook returns Joltrin's command for one event in a hooks config, or "".
func eventHook(cfg map[string]any, client, event string) string {
	hooks, _ := cfg["hooks"].(map[string]any)
	return findHookCommand(hooks[event], managedHookFlag(client))
}

// commandsNotChecked is what to say when only the finish check is installed.
func commandsNotChecked(client, exe string) string {
	return "risky commands are not checked. To refuse them, run: " + exe + " " + refuseSetup(client)
}

// refuseSetup is the setup that makes an agent's command hook refuse. Plain
// setup does that for Claude Code only and leaves the other hooks as they are.
func refuseSetup(client string) string {
	if client == "claude" {
		return "setup"
	}
	return "setup --" + client + "-hook"
}

// notJSON reports whether a config file is there but cannot be read as JSON.
func notJSON(path string) bool {
	b, err := pathsafety.ReadFile(path)
	return err == nil && len(strings.TrimSpace(string(b))) > 0 && !json.Valid(b)
}

type hookHome struct{ name, client, dir, file string }

func (env statusEnv) otherHooks() []hookHome {
	codex := env.getenv("CODEX_HOME")
	if codex == "" {
		codex = filepath.Join(env.home, ".codex")
	}
	gemini := filepath.Join(env.home, ".gemini")
	return []hookHome{
		{"Codex hooks", "codex", codex, filepath.Join(codex, "hooks.json")},
		{"Gemini CLI hooks", "gemini", filepath.Join(gemini, "settings.json"), filepath.Join(gemini, "settings.json")},
		{"Antigravity hooks", "antigravity", filepath.Join(gemini, "antigravity"), filepath.Join(gemini, "config", "hooks.json")},
	}
}

// otherHook describes one agent's hook. ok is false when it needs fixing, and
// msg is "" when that agent is not on this machine.
func (env statusEnv) otherHook(h hookHome) (msg string, ok bool) {
	if _, err := os.Stat(h.dir); err != nil {
		if _, err := os.Stat(h.file); err != nil {
			return "", true
		}
	}
	if notJSON(h.file) {
		return h.file + " is not valid JSON, so no hook runs. Fix it, then run setup", false
	}
	cfg := readJSON(h.file)
	cmd, finishOnly := "", false
	if ev, ok := hookEvents[h.client]; !ok {
		cmd = findHookCommand(cfg, managedHookFlag(h.client))
	} else if cmd = eventHook(cfg, h.client, ev.command); cmd == "" {
		cmd = eventHook(cfg, h.client, ev.finish)
		finishOnly = true
	}
	if cmd == "" {
		return "off. Run setup", true
	}
	if p := env.hookProblem(h.client, cmd); p != "" {
		return p, false
	}
	exe := "sop-mcp-server"
	if args, ok := hookArgs(cmd); ok {
		exe = shellQuote(args[0])
	}
	if finishOnly {
		return "on for tests when it finishes, but " + commandsNotChecked(h.client, exe), true
	}
	if strings.Contains(cmd, " --enforce") {
		return "on, refusing risky commands", true
	}
	if strings.Contains(cmd, " --log ") {
		return "on, observing: risky commands run and are counted. To refuse them, run: " + exe + " " + refuseSetup(h.client), true
	}
	return "on, warning about risky commands. To refuse them, run: " + exe + " " + refuseSetup(h.client), true
}
