package main

import (
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPrintArgument is the program the test below runs: it prints its argument.
func TestPrintArgument(t *testing.T) {
	if flag.NArg() == 1 {
		os.Stdout.WriteString("<" + flag.Arg(0) + ">")
	}
}

// A person copies the printed command into one of these two shells.
func TestPrintedCommandRunsInWindowsShells(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	spaced := filepath.Join(dir, "Jane Doe")
	if err := os.Mkdir(spaced, 0o700); err != nil {
		t.Fatal(err)
	}
	inSpaced := filepath.Join(spaced, "x.exe")
	if err := os.WriteFile(inSpaced, program, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := []string{"cmd", "/c"}
	powershell := []string{"powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File"}
	for _, c := range []struct {
		shell    []string
		ext      string
		exe, arg string
	}{
		{cmd, ".bat", self, dir},
		{cmd, ".bat", self, spaced},
		{cmd, ".bat", self, spaced + `\`},
		{cmd, ".bat", inSpaced, spaced},
		{powershell, ".ps1", self, dir},
		{powershell, ".ps1", self, spaced},
		{powershell, ".ps1", self, spaced + `\`},
	} {
		line := shellQuote(c.exe) + ` "-test.run=TestPrintArgument$" ` + shellQuote(c.arg)
		script := filepath.Join(dir, "run"+c.ext)
		if err := os.WriteFile(script, []byte(line+"\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(c.shell[0], append(c.shell[1:], script)...).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "<"+c.arg+">") {
			t.Errorf("%s: %s\ngave %v, %s", c.shell[0], line, err, out)
		}
	}
}
