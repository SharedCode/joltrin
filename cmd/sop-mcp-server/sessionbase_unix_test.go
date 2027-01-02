//go:build unix

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The hook runs before every command, so it must not start git again and again.
func TestHookStartsGitAtMostOnce(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("this test needs git: ", err)
	}
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=a", "-c", "user.email=a@b.c", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "x"}} {
		c := exec.Command(git, args...)
		c.Dir = repo
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	inner := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(inner, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, cwd string
		want      int
	}{
		{"not a repository", t.TempDir(), 0},
		{"repository", repo, 1},
		{"folder inside one", inner, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin, state := t.TempDir(), t.TempDir()
			calls := filepath.Join(bin, "calls")
			fake := "#!/bin/sh\necho x >> '" + calls + "'\nexec '" + git + "' \"$@\"\n"
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(fake), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin)
			in, _ := json.Marshal(map[string]any{"session_id": "s1", "cwd": tc.cwd, "tool_name": "Bash", "tool_input": map[string]string{"command": "make"}})
			for range 3 {
				var out, errb bytes.Buffer
				if code := runHook([]string{"--state-dir", state, "--lessons", "off"}, bytes.NewReader(in), &out, &errb); code != 0 {
					t.Fatal(errb.String())
				}
			}
			b, _ := os.ReadFile(calls)
			if got := strings.Count(string(b), "x"); got != tc.want {
				t.Errorf("git ran %d times in 3 calls, want %d", got, tc.want)
			}
		})
	}
}
