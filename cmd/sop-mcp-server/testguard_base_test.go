package main

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestTestguardOnABranchBehindItsBase(t *testing.T) {
	tempHome(t)
	t.Chdir(t.TempDir())
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	guard := func() (int, string) {
		var out, errw bytes.Buffer
		code := runTestguard([]string{"--base", "main"}, strings.NewReader(""), &out, &errw)
		return code, out.String() + errw.String()
	}
	const one = "package a\n\nfunc TestOne(t *testing.T) {\n\tif f() != 1 {\n\t\tt.Fatal(1)\n\t}\n}\n"
	git("init", "-q", "-b", "main")
	write("a_test.go", one)
	git("add", ".")
	git("commit", "-qm", "one")
	git("branch", "mine")
	write("b_test.go", strings.ReplaceAll(one, "One", "Two"))
	git("add", ".")
	git("commit", "-qm", "two")
	git("checkout", "-q", "mine")

	if code, out := guard(); code != 0 {
		t.Errorf("main got a new test, this branch removed none, but: %s", out)
	}
	write("a_test.go", "package a\n") // not committed yet
	if code, out := guard(); code != 1 || !strings.Contains(out, "a_test.go") {
		t.Errorf("a removed test was missed: exit %d %s", code, out)
	}
	git("commit", "-qam", "drop it")
	if code, out := guard(); code != 1 || !strings.Contains(out, "a_test.go") {
		t.Errorf("a removed test was missed after the commit: exit %d %s", code, out)
	}
}
