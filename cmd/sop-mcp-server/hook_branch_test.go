package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

// "git push -f" names no branch, so it overwrites the one you are on.
func TestABareForcePushIsRefusedOnMainOnly(t *testing.T) {
	tempHome(t)
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	push := func(cwd, cmd string) (int, string) {
		in, _ := json.Marshal(map[string]any{"session_id": "s", "cwd": cwd, "tool_name": "Bash", "tool_input": map[string]string{"command": cmd}})
		var out, errw bytes.Buffer
		return runHook([]string{"--state-dir", t.TempDir(), "--enforce"}, bytes.NewReader(in), &out, &errw), errw.String()
	}
	force := []string{
		"git push -f",
		"git push --force",
		"git push --force-with-lease",
		"git push -f origin",
		"git push origin --force",
		"git push -f origin HEAD",
		"git push -uf origin HEAD",
		"git commit --amend --no-edit && git push --force --quiet; ls",
	}
	for _, branch := range []string{"main", "master"} {
		git(t, repo, "symbolic-ref", "HEAD", "refs/heads/"+branch)
		for _, cmd := range force {
			if code, _ := push(repo, cmd); code != 2 {
				t.Errorf("on %s, %q ran without a question", branch, cmd)
			}
		}
		for _, cmd := range []string{"git push", "git push origin", "git push -u origin HEAD", "git push -f origin feature", "git push --follow-tags"} {
			if code, msg := push(repo, cmd); code != 0 {
				t.Errorf("on %s, %q refused: %s", branch, cmd, msg)
			}
		}
	}
	git(t, repo, "symbolic-ref", "HEAD", "refs/heads/feature")
	for _, cmd := range force {
		if code, msg := push(repo, cmd); code != 0 {
			t.Errorf("on a feature branch, %q refused: %s", cmd, msg)
		}
		if code, msg := push(t.TempDir(), cmd); code != 0 {
			t.Errorf("outside a repository, %q refused: %s", cmd, msg)
		}
	}
}
