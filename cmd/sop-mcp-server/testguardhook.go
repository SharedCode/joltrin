package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

const preCommitMarker = "# joltrin testguard"

// The hook is these two around one line that names the program. uninstall
// deletes a hook only when all of it is this text.
const (
	preCommitHead = "#!/bin/sh\n" + preCommitMarker + "\n"
	preCommitTail = " testguard --staged\n" +
		"case $? in\n" +
		"0) exit 0 ;;\n" +
		"1) echo \"A test was removed, skipped or loosened. Fix the code. If the requirement changed, say why in the commit and use git commit --no-verify.\" >&2 ;;\n" +
		"126 | 127) echo \"testguard did not run: the program this hook names is gone. Install Joltrin again, then run: sop-mcp-server testguard --install-hook\" >&2 ;;\n" +
		"*) echo \"testguard could not check this commit. The reason is above.\" >&2 ;;\n" +
		"esac\n" +
		"exit 1\n"
	// preCommitTailV5 is what v5.20.0 and older wrote. uninstall still knows it.
	preCommitTailV5 = " testguard --staged || {\n" +
		"  echo \"A test was removed, skipped or loosened. Fix the code. If the requirement changed, say why in the commit and use git commit --no-verify.\" >&2\n" +
		"  exit 1\n}\n"
)

// installPreCommitHook writes a git pre-commit hook that runs testguard on the
// staged changes. Every coding agent commits through git, so one hook holds
// Claude Code, Codex, the Gemini CLI, Copilot and Cursor to the same check. It
// never overwrites a pre-commit hook that is not its own. An agent can skip it
// with git commit --no-verify, so CI is the backstop.
func installPreCommitHook(hooksDir, exe string) (string, error) {
	path := filepath.Join(hooksDir, "pre-commit")
	// Git runs the hook with sh on Windows too, and sh keeps a Windows path as it
	// is inside single quotes.
	program := quoteFor("sh", exe)
	if b, err := pathsafety.ReadFile(path); err == nil && !strings.Contains(string(b), preCommitMarker) {
		return path, fmt.Errorf("%s already exists and is not Joltrin's. Add this line to it by hand: %s testguard --staged", path, program)
	}
	script := preCommitHead + program + preCommitTail
	if err := os.MkdirAll(hooksDir, 0o700); err != nil {
		return path, err
	}
	f, err := os.CreateTemp(hooksDir, ".pre-commit-*")
	if err != nil {
		return path, err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(script); err != nil {
		f.Close()
		return path, err
	}
	if err := f.Chmod(0o700); err != nil {
		f.Close()
		return path, err
	}
	if err := f.Close(); err != nil {
		return path, err
	}
	return path, os.Rename(f.Name(), path)
}

func installPreCommitHookHere(exe string) (string, error) {
	b, err := exec.Command("git", "rev-parse", "--git-path", "hooks").Output()
	if err != nil {
		return "", fmt.Errorf("this folder is not a git repository")
	}
	return installPreCommitHook(strings.TrimSpace(string(b)), exe)
}
