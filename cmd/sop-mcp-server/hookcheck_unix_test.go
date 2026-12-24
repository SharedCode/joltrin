//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusTriesTheInstalledHooks(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "sop-mcp-server")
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
	if code, out := runInstalledHook("cat; exit 2", "hi"); code != 2 || out != "hi" {
		t.Errorf("code=%d out=%q", code, out)
	}
}
