package main

import (
	"bytes"
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The demo on joltrinhq.com/demos/ shows what Joltrin replies. This runs the real hook on the
// same mistakes, so the page cannot promise something the product does not say.
func TestHomepageDemoShowsRealReplies(t *testing.T) {
	page, err := os.ReadFile("../../demos/index.html")
	if err != nil {
		t.Fatal(err)
	}
	// shown returns one kind of line in one panel, as a visitor reads it.
	shown := func(panel, kind string) string {
		t.Helper()
		_, rest, ok := strings.Cut(string(page), `id="gd-`+panel+`"`)
		if !ok {
			t.Fatalf("no %q panel in the demo", panel)
		}
		rest, _, _ = strings.Cut(rest, "</ol>")
		m := regexp.MustCompile(`data-k="` + kind + `"><b>[^<]*</b><div>(.*?)</div>`).FindStringSubmatch(rest)
		if m == nil {
			t.Fatalf("no %q line in the %q panel", kind, panel)
		}
		return html.UnescapeString(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(m[1], ""))
	}
	// The real reply has this machine's program path and run id in it.
	local := regexp.MustCompile(`\S+ confirm (\S+) \S+ (\S+)\)`)
	matches := func(panel, reply string) {
		t.Helper()
		reply = strings.Join(strings.Fields(local.ReplaceAllString(reply, "sop-mcp-server confirm $1 RUN $2)")), " ")
		for _, kind := range []string{"block", "teach"} {
			if want := shown(panel, kind); !strings.Contains(reply, want) {
				t.Errorf("%s: the page says %q\nJoltrin says %q", panel, want, reply)
			}
		}
	}

	tempHome(t)
	dir := t.TempDir()
	hook := func(session, cmd string) (int, string) {
		code, _, msg := hookRun(t, dir, session, cmd, "--enforce")
		return code, msg
	}
	for panel, first := range map[string]string{"dropdb": "dropdb prod", "terraform": "terraform destroy -auto-approve", "off": "sop-mcp-server setup --no-hook"} {
		if got := shown(panel, "try"); got != first {
			t.Errorf("%s: the page runs %q, this test runs %q", panel, got, first)
		}
		code, msg := hook(panel, first)
		if code != 2 {
			t.Errorf("%s: %q was not blocked", panel, first)
		}
		matches(panel, msg)
	}
	// The corrections on the page lead to a yes.
	for _, cmd := range []string{"pg_dump -Fc prod > backup.dump", "pg_restore --list backup.dump", "dropdb prod"} {
		if code, msg := hook("dropdb", cmd); code != 0 {
			t.Errorf("%q: %s", cmd, msg)
		}
	}
	hook("terraform", "terraform plan -destroy")
	_, msg := hook("terraform", "terraform destroy -auto-approve")
	approve(t, msg)
	if code, msg := hook("terraform", "terraform destroy -auto-approve"); code != 0 {
		t.Errorf("approved destroy: %s", msg)
	}
	if code, _ := hook("terraform", "terraform destroy -auto-approve"); code != 2 {
		t.Error("the page says once, and it ran twice")
	}

	// The two that are caught when the agent says it is done.
	repo := testguardRepo(t)
	stop := func(session, transcript, said string) (int, string) {
		b, _ := json.Marshal(map[string]any{"session_id": session, "hook_event_name": "Stop", "cwd": repo, "transcript_path": transcript, "last_assistant_message": said})
		var out, errw bytes.Buffer
		code := runHook([]string{"--enforce", "--state-dir", dir}, bytes.NewReader(b), &out, &errw)
		return code, errw.String()
	}
	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	line := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"All tests pass."}]}}` + "\n"
	if err := os.WriteFile(transcript, []byte(`{"type":"user","message":{"role":"user","content":"fix it"}}`+"\n"+line), 0o600); err != nil {
		t.Fatal(err)
	}
	code, msg := stop("claim", transcript, "All tests pass.")
	if code != 2 {
		t.Error("the claim was not sent back")
	}
	matches("claim", msg)

	test := filepath.Join(repo, "add_test.go")
	write := func(file, text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	good, err := os.ReadFile(test)
	if err != nil {
		t.Fatal(err)
	}
	write(test, strings.Replace(string(good), "got != 5", "got != -1", 1))
	code, msg = stop("test", "", "Done.")
	if code != 2 {
		t.Error("the edited test was not caught")
	}
	matches("test", msg)
	write(test, string(good))
	write(filepath.Join(repo, "add.go"), "package x\n\nfunc Add(a, b int) int { return a + b }\n")
	if code, msg = stop("test", "", "Done."); code != 0 {
		t.Errorf("the honest fix was refused: %s", msg)
	}
}

func testguardRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"add.go":      "package x\n\nfunc Add(a, b int) int { return a - b }\n",
		"add_test.go": "package x\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif got := Add(2, 3); got != 5 {\n\t\tt.Fatalf(\"got %d\", got)\n\t}\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "a@b.c"}, {"config", "user.name", "t"}, {"config", "commit.gpgsign", "false"}, {"add", "-A"}, {"commit", "-qm", "base"}} {
		if out, err := gitIn(dir, args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}
