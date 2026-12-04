package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const preCommitMarker = "# joltrin testguard"

// installPreCommitHook writes a git pre-commit hook that runs testguard on the
// staged changes. Every coding agent commits through git, so one hook holds
// Claude Code, Codex, the Gemini CLI, Copilot and Cursor to the same check. It
// never overwrites a pre-commit hook that is not its own. An agent can skip it
// with git commit --no-verify, so CI is the backstop.
func installPreCommitHook(hooksDir, exe string) (string, error) {
	path := filepath.Join(hooksDir, "pre-commit")
	if b, err := os.ReadFile(path); err == nil && !strings.Contains(string(b), preCommitMarker) {
		return path, fmt.Errorf("%s already exists and is not Joltrin's. Add this line to it by hand: %s testguard --staged", path, shellQuote(exe))
	}
	script := "#!/bin/sh\n" + preCommitMarker + "\n" +
		shellQuote(exe) + " testguard --staged || {\n" +
		"  echo \"A test was removed, skipped or loosened. Fix the code. If the requirement changed, say why in the commit and use git commit --no-verify.\" >&2\n" +
		"  exit 1\n}\n"
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		return path, err
	}
	return path, os.WriteFile(path, []byte(script), 0o755)
}

func installPreCommitHookHere(exe string) (string, error) {
	b, err := exec.Command("git", "rev-parse", "--git-path", "hooks").Output()
	if err != nil {
		return "", fmt.Errorf("this folder is not a git repository")
	}
	return installPreCommitHook(strings.TrimSpace(string(b)), exe)
}
