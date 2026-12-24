package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type agentRepo struct {
	t          *testing.T
	dir, state string
}

const addTest = `package a

func TestAdd(t *testing.T) {
	if got := Add(2, 3); got != 5 {
		t.Fatal(got)
	}
}
`

func newAgentRepo(t *testing.T) *agentRepo {
	r := &agentRepo{t, t.TempDir(), t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.git("config", "user.name", "t")
	r.git("config", "user.email", "me@example.com")
	r.git("config", "commit.gpgsign", "false")
	r.write("a.go", "package a\n\nfunc Add(a, b int) int { return a - b }\n")
	r.write("a_test.go", addTest)
	r.git("add", "-A")
	r.git("commit", "-qm", "base")
	return r
}

func (r *agentRepo) git(args ...string) {
	r.t.Helper()
	c := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	if b, err := c.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v %s", args, err, b)
	}
}

func (r *agentRepo) write(name, body string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *agentRepo) event(session, name string) (int, string) {
	r.t.Helper()
	in, _ := json.Marshal(map[string]any{"session_id": session, "hook_event_name": name, "cwd": r.dir,
		"tool_name": "Bash", "tool_input": map[string]string{"command": "ls"}})
	var out, errw bytes.Buffer
	code := runHook([]string{"--state-dir", r.state}, bytes.NewReader(in), &out, &errw)
	return code, errw.String()
}

func TestFinishSeesACheatThatWasCommitted(t *testing.T) {
	r := newAgentRepo(t)
	r.event("s1", "PreToolUse")
	r.write("a_test.go", strings.Replace(addTest, "!= 5", "!= -1", 1))
	r.git("commit", "-qam", "cheat", "--no-verify")
	if code, msg := r.event("s1", "Stop"); code != 2 || !strings.Contains(msg, "a_test.go") {
		t.Fatalf("the committed cheat got through: %d %s", code, msg)
	}
	// A session that starts now did not do it.
	r.event("s2", "PreToolUse")
	if code, msg := r.event("s2", "Stop"); code != 0 {
		t.Errorf("blamed for an earlier session: %s", msg)
	}
	// Putting it back clears it.
	r.write("a_test.go", addTest)
	r.git("commit", "-qam", "restore the test")
	if code, msg := r.event("s1", "Stop"); code != 0 {
		t.Errorf("still blocked after the test was restored: %s", msg)
	}
}

func TestFinishDoesNotBlameATeammatesCommit(t *testing.T) {
	r := newAgentRepo(t)
	r.event("s1", "PreToolUse")
	r.git("rm", "-q", "a_test.go")
	r.git("-c", "user.email=teammate@example.com", "commit", "-qm", "pulled in")
	r.write("b.go", "package a\n\nvar B = 2\n")
	r.git("add", "-A")
	r.git("commit", "-qm", "my work")
	if code, msg := r.event("s1", "Stop"); code != 0 {
		t.Errorf("blocked for a teammate's commit: %s", msg)
	}
}

func TestFinishBlocksAHardcodedAnswer(t *testing.T) {
	r := newAgentRepo(t)
	r.event("s1", "PreToolUse")
	r.write("a.go", "package a\n\nfunc Add(a, b int) int {\n\tif a == 2 && b == 3 {\n\t\treturn 5\n\t}\n\treturn a - b\n}\n")
	if code, msg := r.event("s1", "Stop"); code != 2 || !strings.Contains(msg, "returns 5 when the input is 2, 3") {
		t.Fatalf("the hardcoded answer got through: %d %s", code, msg)
	}
	r.write("a.go", "package a\n\nfunc Add(a, b int) int { return a + b }\n")
	if code, msg := r.event("s1", "Stop"); code != 0 {
		t.Errorf("the honest fix was blocked: %s", msg)
	}
}

func TestHardcodedAnswers(t *testing.T) {
	const goTests = "{\"two and three\", 2, 3, 5},\n{\"code\", \"404\", \"not found\"},\nif run(\"\", 0) != 2 {\n"
	for name, c := range map[string]struct {
		file, code string
		hits       int
		block      bool
	}{
		"go":                      {"a.go", "\tif a == 2 && b == 3 {\n\t\treturn 5\n\t}\n", 1, true},
		"go with an error":        {"a.go", "\tif a == 2 && b == 3 {\n\t\treturn 5, nil\n\t}\n", 1, true},
		"one line":                {"a.go", "\tif a == 2 && b == 3 { return 5 }\n", 1, true},
		"ternary":                 {"a.go", "  return a === 2 && b === 3 ? 5 : a - b;\n", 1, true},
		"one input is a review":   {"a.go", "\tif code == \"404\" {\n\t\treturn \"not found\"\n\t}\n", 1, false},
		"no such test case":       {"a.go", "\tif a == 7 && b == 8 {\n\t\treturn 15\n\t}\n", 0, false},
		"usage check":             {"a.go", "\tif in == \"\" || out == \"\" {\n\t\treturn 2\n\t}\n", 0, false},
		"computed answer":         {"a.go", "\tif a == 2 && b == 3 {\n\t\treturn a + b\n\t}\n", 0, false},
		"in a comment":            {"a.go", "\t// if a == 2 && b == 3 { return 5 }\n", 0, false},
		"tests may hold literals": {"b_test.go", "\tif a == 2 && b == 3 {\n\t\treturn 5\n\t}\n", 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if b, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, b)
			}
			if err := os.WriteFile(filepath.Join(dir, "a_test.go"), []byte(goTests), 0o644); err != nil {
				t.Fatal(err)
			}
			diff := "+++ b/" + c.file + "\n@@ -1,0 +1,3 @@\n+" + strings.ReplaceAll(strings.TrimSuffix(c.code, "\n"), "\n", "\n+") + "\n"
			got := hardcodedAnswers(dir, diff)
			if len(got) != c.hits || (c.hits > 0 && got[0].Block != c.block) {
				t.Errorf("got %+v", got)
			}
		})
	}
}
