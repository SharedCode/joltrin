//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Two names for one folder are one lock.
func TestLockStateFollowsALink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	unlock, err := lockState(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	defer func(d time.Duration) { stateLockWait = d }(stateLockWait)
	stateLockWait = 20 * time.Millisecond
	if _, err := lockState(link); err == nil {
		t.Error("the link was locked while the folder was")
	}
}
