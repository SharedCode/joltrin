package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testStatusEnv(t *testing.T) (statusEnv, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows reads this for the home folder
	return statusEnv{
		home:     home,
		cwd:      t.TempDir(),
		getenv:   func(string) string { return "" },
		hooksDir: func() (string, error) { return "", errors.New("no repo") },
	}, home
}

func status(t *testing.T, env statusEnv) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := writeStatus(env, &out)
	return code, out.String()
}

func fakeExe(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "sop-mcp-server")
	if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStatusNothingSetUp(t *testing.T) {
	env, _ := testStatusEnv(t)
	code, out := status(t, env)
	if code != 1 || !strings.Contains(out, "Joltrin is not set up. Run: sop-mcp-server setup") {
		t.Errorf("code=%d out=%s", code, out)
	}
	if !strings.Contains(out, "off. Run setup") {
		t.Errorf("hooks should read off:\n%s", out)
	}
}

func TestStatusAfterSetupFiles(t *testing.T) {
	env, home := testStatusEnv(t)
	exe := fakeExe(t)
	if _, err := installMCPConfig(filepath.Join(home, ".cursor", "mcp.json"), "mcpServers", false, exe, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := installVSCodeConfig(env.cwd, exe, nil); err != nil {
		t.Fatal(err)
	}
	if err := installClaudeHook(exe, nil); err != nil {
		t.Fatal(err)
	}
	hooks := t.TempDir()
	if _, err := installPreCommitHook(hooks, exe); err != nil {
		t.Fatal(err)
	}
	env.hooksDir = func() (string, error) { return hooks, nil }

	code, out := status(t, env)
	if code != 0 {
		t.Fatalf("code=%d\n%s", code, out)
	}
	for _, want := range []string{"Cursor             yes (" + exe, "in this folder", "warning about risky Bash commands", "on in this repo", "registered with 2 agent(s)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestStatusEnforceAndPartialHooks(t *testing.T) {
	env, _ := testStatusEnv(t)
	exe := fakeExe(t)
	if err := installClaudeHook(exe, []string{"--enforce"}); err != nil {
		t.Fatal(err)
	}
	if _, out := status(t, env); !strings.Contains(out, "on, refusing risky Bash commands") {
		t.Errorf("enforce not shown:\n%s", out)
	}
}

func TestStatusMissingBinaryIsNotCounted(t *testing.T) {
	env, home := testStatusEnv(t)
	gone := filepath.Join(t.TempDir(), "gone")
	if _, err := installMCPConfig(filepath.Join(home, ".cursor", "mcp.json"), "mcpServers", false, gone, nil); err != nil {
		t.Fatal(err)
	}
	code, out := status(t, env)
	if code != 1 || !strings.Contains(out, "is missing. Run setup again") {
		t.Errorf("code=%d\n%s", code, out)
	}
}

func TestStatusReportsBadRunbooks(t *testing.T) {
	env, _ := testStatusEnv(t)
	bad := filepath.Join(t.TempDir(), "rb.json")
	os.WriteFile(bad, []byte("{nope"), 0o600)
	env.getenv = func(k string) string {
		if k == "SOP_RUNBOOKS" {
			return bad
		}
		return ""
	}
	if _, out := status(t, env); !strings.Contains(out, "does not load") {
		t.Errorf("bad runbooks not reported:\n%s", out)
	}
}

func TestStatusRejectsArguments(t *testing.T) {
	var out, errw bytes.Buffer
	if code, _ := dispatch([]string{"status", "extra"}, &out, &errw); code != 2 {
		t.Errorf("code=%d, want 2", code)
	}
}

func TestStatusCodexChecksTheBinary(t *testing.T) {
	env, home := testStatusEnv(t)
	cfg := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "gone")
	write := func(cmd string) {
		body := "[other]\ncommand = \"/not/joltrin\"\n\n[mcp_servers.joltrin]\ncommand = \"" + filepath.ToSlash(cmd) + "\"\n"
		if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(gone)
	if code, out := status(t, env); code != 1 || !strings.Contains(out, "is missing. Run setup again") {
		t.Errorf("a missing Codex binary was counted: code=%d\n%s", code, out)
	}
	write(fakeExe(t))
	if code, out := status(t, env); code != 0 || !strings.Contains(out, "Codex              yes (") {
		t.Errorf("a real Codex binary was not counted: code=%d\n%s", code, out)
	}
}
