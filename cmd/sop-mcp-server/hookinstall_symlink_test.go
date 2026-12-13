//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteHookConfigCreatesDanglingSymlinkTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	target := filepath.Join(dir, "managed", "hooks.json")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := writeHookConfig(path, map[string]any{"hooks": map[string]any{}}); err != nil {
		t.Fatalf("write through dangling config symlink: %v", err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("config symlink was replaced")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("symlink target was not created: %v", err)
	}
}
