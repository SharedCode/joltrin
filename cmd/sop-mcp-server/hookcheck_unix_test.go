//go:build !windows

package main

import (
	"encoding/json"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestStatusTriesTheInstalledHooks(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "Jane Doe") // a space in the path must not matter
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "sop-mcp-server")
	if err := os.Symlink(self, exe); err != nil {
		t.Fatal(err)
	}
	badRules := filepath.Join(t.TempDir(), "rules.json")
	if err := os.WriteFile(badRules, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		exe    string
		args   []string
		want   string
		broken bool
	}{
		"works":              {exe, []string{"--enforce"}, "on, refusing risky", false},
		"warns":              {exe, nil, "on, warning about risky", false},
		"program gone":       {exe + "-gone/sop-mcp-server", []string{"--enforce"}, "its program is missing", true},
		"rules do not load":  {exe, []string{"--enforce", "--rules", badRules}, "its rules do not load", true},
		"same, only warning": {exe, []string{"--rules", badRules}, "its rules do not load", true},
	} {
		t.Run(name, func(t *testing.T) {
			env, home := testStatusEnv(t)
			env.runHook = runInstalledHook
			t.Setenv("CODEX_HOME", "")
			for _, d := range []string{".codex", ".gemini/antigravity"} {
				if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := installClaudeHook(c.exe, c.args); err != nil {
				t.Fatal(err)
			}
			for _, install := range []func(string, []string) (string, error){installCodexHook, installGeminiHook, installAntigravityHook} {
				if _, err := install(c.exe, c.args); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := installMCPConfig(filepath.Join(home, ".cursor", "mcp.json"), "mcpServers", false, exe, nil); err != nil {
				t.Fatal(err)
			}
			code, out := status(t, env)
			if n := strings.Count(out, c.want); n != 4 || (code != 0) != c.broken {
				t.Errorf("want %q 4 times and broken=%v, got %d, exit %d:\n%s", c.want, c.broken, n, code, out)
			}
			if _, err := os.Stat(filepath.Join(home, ".joltrin")); err == nil {
				t.Error("looking at the status saved something")
			}
		})
	}
}

func TestRunInstalledHookKeepsTheExitCode(t *testing.T) {
	if code, out := runInstalledHook([]string{"/bin/sh", "-c", "cat; exit 2"}, "hi"); code != 2 || out != "hi" {
		t.Errorf("code=%d out=%q", code, out)
	}
}

func TestStatusRunsNothingButJoltrinsHook(t *testing.T) {
	for _, args := range [][]string{
		{"/bin/sop-mcp-server", "hook", "--enforce"},
		{"/Users/Jane Doe/it's here/sop-mcp-server", "hook", "--rules", "/a b/$(x);'r'.json"},
	} {
		if got, ok := hookArgs(hookCommandLine(args[0], args[1:])); !ok || !slices.Equal(got, args) {
			t.Errorf("setup wrote %q, status read %q %v", args, got, ok)
		}
	}
	mark := filepath.Join(t.TempDir(), "ran")
	env, home := testStatusEnv(t)
	env.runHook = runInstalledHook
	for _, extra := range []string{
		"touch " + mark + "; /bin/sop-mcp-server hook --enforce",
		"/bin/sop-mcp-server hook --enforce; touch " + mark,
		"/bin/sop-mcp-server hook $(touch " + mark + ")",
		"/bin/sop-mcp-server hook `touch " + mark + "`",
		"/bin/sop-mcp-server hook > " + mark,
		"/bin/sop-mcp-server hook\ntouch " + mark,
		"/usr/bin/touch " + mark + " sop-mcp-server hook",
		"/bin/sop-mcp-server run hook",
		"'/bin/sop-mcp-server hook",
		`"/bin/sop-mcp-server" hook --enforce`,
		"/bin/sop-mcp-server  hook --enforce",
	} {
		if err := installClaudeHook("/bin/sop-mcp-server", []string{"--enforce"}); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(home, ".claude", "settings.json")
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		quoted, _ := json.Marshal(extra)
		edited := regexp.MustCompile(`"command": *"[^"]*"`).ReplaceAllLiteral(b, append([]byte(`"command": `), quoted...))
		if err := os.WriteFile(file, edited, 0o600); err != nil {
			t.Fatal(err)
		}
		if code, out := status(t, env); code == 0 || !strings.Contains(out, "status did not try it") {
			t.Errorf("%q: exit %d\n%s", extra, code, out)
		}
		if _, err := os.Stat(mark); err == nil {
			t.Fatalf("status ran %q", extra)
		}
	}
}

// Every agent hands the command to a shell, so it has to work there too.
func TestInstalledHooksRunInAShellFromAFolderWithASpace(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "Jane Doe's", "sop-mcp-server")
	if err := os.Mkdir(filepath.Dir(exe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, exe); err != nil {
		t.Fatal(err)
	}
	for name, line := range map[string]string{
		"claude": claudeHookCommand(runtime.GOOS, exe, []string{"--enforce"}),
		"others": hookCommandLine(exe, []string{"hook", "--enforce"}),
	} {
		c := exec.Command("/bin/sh", "-c", line)
		c.Stdin = strings.NewReader(`{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"sop-mcp-server setup --no-hook"}}`)
		if out, _ := c.CombinedOutput(); c.ProcessState.ExitCode() != 2 {
			t.Errorf("%s: %s\nexit %d, want 2: %s", name, line, c.ProcessState.ExitCode(), out)
		}
	}
}

// Whatever setup writes reads back to the same words, and a shell agrees.
func TestHookArgsUndoesWhatSetupWrites(t *testing.T) {
	program := filepath.Join(t.TempDir(), "sop-mcp-server")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '%s\\001' \"$a\"; done\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	pieces := []string{"a", " ", "'", `\`, `\'`, `'\''`, `"`, "$HOME", "$(echo x)", "`", ";", "&", "|", "*", "~", "#", "\n", "=", "-"}
	r := rand.New(rand.NewSource(1))
	for i := range 20_000 {
		args := []string{program, "hook"}
		for range r.Intn(4) {
			arg := ""
			for range r.Intn(6) {
				arg += pieces[r.Intn(len(pieces))]
			}
			args = append(args, arg)
		}
		line := hookCommandLine(program, args[1:])
		if got, ok := hookArgs(line); !ok || !slices.Equal(got, args) {
			t.Fatalf("wrote %q as %s, read %q %v", args, line, got, ok)
		}
		if i%200 != 0 {
			continue
		}
		out, err := exec.Command("/bin/sh", "-c", line).Output()
		if want := strings.Join(args[1:], "\x01") + "\x01"; err != nil || string(out) != want {
			t.Fatalf("sh read %s as %q, want %q: %v", line, out, want, err)
		}
	}
}
