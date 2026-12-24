package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A person copies the printed command into one of these two shells.
func TestPrintedCommandRunsInWindowsShells(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	line := shellQuote(exe) + " -test.run=NoSuchTest -test.outputdir=" + shellQuote(dir) + "\r\n"
	for file, shell := range map[string][]string{
		"a.bat": {"cmd", "/c"},
		"a.ps1": {"powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File"},
	} {
		text := line
		if file == "a.ps1" {
			text += "exit $LASTEXITCODE\r\n"
		}
		script := filepath.Join(dir, file)
		if err := os.WriteFile(script, []byte("\r\n"+text), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(shell[0], append(shell[1:], script)...).CombinedOutput(); err != nil {
			t.Errorf("%s could not run %q: %v\n%s", shell[0], line, err, out)
		}
	}
	// A folder with a space, in the shell that reads double quotes there.
	spaced := filepath.Join(dir, "Jane Doe")
	if err := os.Mkdir(spaced, 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	program, script := filepath.Join(spaced, "x.exe"), filepath.Join(dir, "b.bat")
	if err := os.WriteFile(program, b, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte(shellQuote(program)+" -test.run=NoSuchTest\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", script).CombinedOutput(); err != nil {
		t.Errorf("cmd could not run a path with a space: %v\n%s", err, out)
	}
}
