package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

// sessionBase is where a repository stood before an agent's first shell command
// in a session. The finish check compares with it, so a weakened test that was
// already committed, with --no-verify for example, is still seen.
type sessionBase struct {
	Head string `json:"head"`
	At   int64  `json:"at"` // unix seconds
}

func sessionBaseFile(stateDir, session, cwd string) string {
	sum := sha256.Sum256([]byte(cwd))
	return filepath.Join(stateDir, session+"."+hex.EncodeToString(sum[:6])+".base")
}

func gitIn(dir string, args ...string) (string, error) {
	// The folder may be a repository the user has not vetted, so the settings
	// that make git run a program are off.
	cmd := exec.Command("git", append([]string{"-c", "core.fsmonitor=false", "-c", "diff.external="}, args...)...)
	cmd.Dir = dir
	b, err := cmd.Output()
	return strings.TrimSpace(string(b)), err
}

// inRepository says whether git would find a repository from dir, without
// starting git. A worktree and a submodule have a .git file, not a folder.
func inRepository(dir string) bool {
	if os.Getenv("GIT_DIR") != "" {
		return true
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// rememberBase saves the commit a session starts from, once per folder. A
// failure only means the finish check falls back to uncommitted changes.
func rememberBase(stateDir, session, cwd string) {
	if !filepath.IsAbs(cwd) {
		return
	}
	file := sessionBaseFile(stateDir, session, cwd)
	if _, err := os.Stat(file); err == nil {
		return
	}
	// This runs before every command, and starting git takes longer than the rest
	// of the check. Outside a repository nothing is saved, so it would start git
	// every time.
	if !inRepository(cwd) {
		return
	}
	head, err := gitIn(cwd, "rev-parse", "--verify", "HEAD")
	if err != nil || os.MkdirAll(stateDir, 0o700) != nil {
		return
	}
	b, _ := json.Marshal(sessionBase{head, time.Now().Unix()})
	_ = pathsafety.WriteFile(file, b, 0o600)
}

// sessionDiff is what this session changed in the repository at cwd: the
// uncommitted changes, plus the files in commits made here since the session
// began. Commits that came in with a pull have another committer and are left
// out, so nobody is asked to answer for a teammate's change.
func sessionDiff(stateDir, session, cwd string) (string, error) {
	diff := []string{"diff", "-U0", "--no-ext-diff", "--no-textconv"}
	uncommitted := func() (string, error) { return gitIn(cwd, append(diff, "HEAD", "--")...) }

	b, err := pathsafety.ReadFile(sessionBaseFile(stateDir, session, cwd))
	var base sessionBase
	if err != nil || json.Unmarshal(b, &base) != nil || base.Head == "" {
		return uncommitted()
	}
	root, err := gitIn(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	// After a rebase or a branch switch the old commit may not be behind HEAD.
	from, err := gitIn(cwd, "merge-base", base.Head, "HEAD")
	if err != nil {
		return uncommitted()
	}
	log := []string{"log", "--no-merges", "--no-renames", "--name-only", "-z", "--format=", fmt.Sprintf("--since=%d", base.At)}
	if email, err := gitIn(cwd, "config", "user.email"); err == nil && email != "" {
		log = append(log, "--fixed-strings", "--committer=<"+email+">")
	}
	mine, err := gitIn(root, append(log, from+"..HEAD")...)
	if err != nil || mine == "" {
		return uncommitted()
	}
	open, err := gitIn(root, "diff", "--no-ext-diff", "--no-renames", "--name-only", "-z", "HEAD", "--")
	if err != nil {
		return "", err
	}
	args := append(append([]string{"--literal-pathspecs"}, diff...), from, "--")
	n, size := len(args), 0
	for _, f := range strings.Split(mine+"\x00"+open, "\x00") {
		if f = strings.TrimSpace(f); f != "" {
			args = append(args, f)
			size += len(f) + 1
		}
	}
	if size > 20_000 { // Windows allows about 32 KB on a command line
		args = args[:n]
	}
	return gitIn(root, args...)
}
