package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func binarySuffix(nativeArch, processArch string) (string, error) {
	arch := nativeArch
	if arch == "" {
		arch = processArch
	}
	var suffix string
	switch strings.ToLower(arch) {
	case "arm64":
		suffix = "arm64"
	case "amd64", "x86", "x86_64":
		suffix = "amd64"
	default:
		return "", fmt.Errorf("unsupported CPU architecture: %s", arch)
	}
	return suffix, nil
}

func main() {
	suffix, err := binarySuffix(os.Getenv("PROCESSOR_ARCHITEW6432"), os.Getenv("PROCESSOR_ARCHITECTURE"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Joltrin MCP %v\n", err)
		os.Exit(2)
	}
	launcher, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	server := filepath.Join(filepath.Dir(launcher), "sop-mcp-server-"+suffix+".exe")
	command := exec.Command(server, os.Args[1:]...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		fmt.Fprintf(os.Stderr, "Joltrin MCP could not start: %v\n", err)
		os.Exit(1)
	}
}
