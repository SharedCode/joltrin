package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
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

// hookArgs reads back the words of a hook command that setup wrote. ok is false
// for any other command, double quotes and shell syntax included, since status
// only runs Joltrin's own hook and never what else a settings file may say. This
// does not have to understand the shell: writing the words again must give the
// same command.
func hookArgs(command string) (args []string, ok bool) {
	var word strings.Builder
	quoted := false
	for i := 0; i < len(command); i++ {
		switch c := command[i]; {
		case c == '\'':
			quoted = !quoted
		case !quoted && strings.HasPrefix(command[i:], `\'`):
			word.WriteByte('\'')
			i++
		case !quoted && c == ' ':
			args = append(args, word.String())
			word.Reset()
		default:
			word.WriteByte(c)
		}
	}
	args = append(args, word.String())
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
	cmd := findHookCommand(readJSON(h.file), managedHookFlag(h.client))
	if cmd == "" {
		return "off. Run setup", true
	}
	if p := env.hookProblem(h.client, cmd); p != "" {
		return p, false
	}
	if strings.Contains(cmd, " --enforce") {
		return "on, refusing risky commands", true
	}
	return "on, warning about risky commands (run setup again without --warn to refuse them)", true
}
