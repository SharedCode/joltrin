//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The app path is a Mac path and the stand-in codex is a shell script.
func TestCodexInsideTheChatGPTAppIsUsedWhenThereIsNoCodexOnThePath(t *testing.T) {
	old := chatGPTApp
	chatGPTApp = filepath.Join(t.TempDir(), "ChatGPT.app")
	defer func() { chatGPTApp = old }()
	t.Setenv("PATH", t.TempDir())
	if _, err := findAgentCLI("codex"); err == nil {
		t.Fatal("found a codex that is not there")
	}
	bin := filepath.Join(chatGPTApp, "Contents", "Resources", "codex-cli", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	inApp := filepath.Join(bin, "codex")
	if err := os.WriteFile(inApp, []byte("#!/bin/sh\necho \"$*\" > \"$0.args\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runAgentCLI("codex", "mcp", "add", "joltrin"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(inApp + ".args"); strings.TrimSpace(string(b)) != "mcp add joltrin" {
		t.Errorf("the app's codex got %q", b)
	}
	if _, err := findAgentCLI("claude"); err == nil {
		t.Error("only codex is inside the ChatGPT app")
	}

	onPath := filepath.Join(os.Getenv("PATH"), "codex")
	if err := os.WriteFile(onPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := findAgentCLI("codex"); err != nil || got != onPath {
		t.Errorf("a codex on the PATH comes first, got %q %v", got, err)
	}
}
