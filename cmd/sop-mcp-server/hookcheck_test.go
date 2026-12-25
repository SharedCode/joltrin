package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusNamesABrokenSettingsFile(t *testing.T) {
	env, home := testStatusEnv(t)
	p := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, out := status(t, env); !strings.Contains(out, p+" is not valid JSON") {
		t.Errorf("the broken file is not named:\n%s", out)
	}
}

// An older setup gave Codex and Gemini CLI only the check at the end. status
// has to say so, and running plain setup again has to add the command check.
func TestFinishHookIsNotACommandCheck(t *testing.T) {
	for _, c := range []struct {
		client, name    string
		finish, command func(string, []string) (string, error)
	}{
		{"codex", "Codex", installCodexFinishGuard, installCodexHook},
		{"gemini", "Gemini CLI", installGeminiFinishGuard, installGeminiHook},
	} {
		t.Run(c.client, func(t *testing.T) {
			env, _ := testStatusEnv(t)
			t.Setenv("CODEX_HOME", "")
			exe := fakeExe(t)
			line := func() string {
				_, out := status(t, env)
				for _, l := range strings.Split(out, "\n") {
					if strings.Contains(l, c.name+" hooks") {
						return l
					}
				}
				t.Fatalf("no %s hooks line in:\n%s", c.name, out)
				return ""
			}
			notChecked := "risky commands are not checked. To refuse them, run: "
			fix := " setup --" + c.client + "-hook"

			if _, err := c.finish(exe, nil); err != nil {
				t.Fatal(err)
			}
			if l := line(); !strings.Contains(l, notChecked) || !strings.HasSuffix(l, fix) || strings.Contains(l, "warning") {
				t.Errorf("only the finish check is on, but status says:\n%s", l)
			}
			rec := &recorder{have: map[string]bool{"codex": true, "gemini": true}}
			if _, out, _ := setup(t, exe, rec, "--apply"); !strings.Contains(out, c.name) || !strings.Contains(out, "risky shell commands refused") {
				t.Errorf("setup does not say it refuses risky commands:\n%s", out)
			}
			if l := line(); !strings.Contains(l, "on, refusing risky commands") {
				t.Errorf("plain setup left the command check off:\n%s", l)
			}

			if _, err := c.command(exe, []string{"--enforce"}); err != nil {
				t.Fatal(err)
			}
			if l := line(); !strings.Contains(l, "on, refusing risky commands") {
				t.Errorf("the command check is on, but status says:\n%s", l)
			}
			if _, out, _ := setup(t, exe, rec, "--apply"); strings.Contains(out, fix) {
				t.Errorf("setup asks for a check that is already on:\n%s", out)
			}
		})
	}
}
