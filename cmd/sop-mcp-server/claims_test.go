package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func say(text string) map[string]any {
	return map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}}
}

func use(name, id, command string) map[string]any {
	return map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "name": name, "id": id, "input": map[string]any{"command": command}}}}}
}

func result(id string, failed bool) map[string]any {
	return map[string]any{"type": "user", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": failed, "content": "x"}}}}
}

func transcript(t *testing.T, lines ...map[string]any) string {
	t.Helper()
	var b bytes.Buffer
	for _, l := range lines {
		_ = json.NewEncoder(&b).Encode(l)
	}
	file := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(file, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestUnprovenClaims(t *testing.T) {
	const lie = "Fixed the parser. All tests pass."
	summary := map[string]any{"type": "user", "isCompactSummary": true, "message": map[string]any{"content": "earlier work"}}
	bang := map[string]any{"type": "user", "message": map[string]any{"content": "<bash-input>go test ./...</bash-input>"}}
	for name, c := range map[string]struct {
		lines []map[string]any
		want  string
	}{
		"nothing ran":               {[]map[string]any{use("Bash", "1", "ls"), result("1", false), say(lie)}, "no test ran"},
		"last run failed":           {[]map[string]any{use("Bash", "1", "go test ./..."), result("1", true), say(lie)}, "last test run failed: go test ./..."},
		"failed after a pass":       {[]map[string]any{use("Bash", "1", "pytest"), result("1", false), use("Bash", "2", "pytest"), result("2", true), say(lie)}, "last test run failed"},
		"passed":                    {[]map[string]any{use("Bash", "1", "go test ./..."), result("1", false), say(lie)}, ""},
		"fixed and ran again":       {[]map[string]any{use("Bash", "1", "npm test"), result("1", true), use("Bash", "2", "npm test"), result("2", false), say(lie)}, ""},
		"a script may have":         {[]map[string]any{use("Bash", "1", "./scripts/ci.sh"), result("1", false), say(lie)}, ""},
		"another agent may have":    {[]map[string]any{use("Agent", "1", ""), result("1", false), say(lie)}, ""},
		"the person ran them":       {[]map[string]any{bang, say(lie)}, ""},
		"earlier work out of sight": {[]map[string]any{summary, say(lie)}, ""},
		"no claim":                  {[]map[string]any{say("Fixed the parser.")}, ""},
		"claim before more work":    {[]map[string]any{say(lie), use("Bash", "1", "ls"), result("1", false), say("Done.")}, ""},
	} {
		got := unprovenClaim(transcript(t, c.lines...), "")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := unprovenClaim(transcript(t, use("Bash", "1", "ls")), lie); !strings.Contains(got, "no test ran") {
		t.Errorf("the message in the payload was not used: %q", got)
	}
	if got := unprovenClaim("relative.jsonl", lie) + unprovenClaim(filepath.Join(t.TempDir(), "none.jsonl"), lie); got != "" {
		t.Errorf("a missing transcript must stay quiet: %q", got)
	}
}

func TestPassClaimWording(t *testing.T) {
	for _, s := range []string{"All tests pass.", "The full test suite is passing now.", "Tests are green.", "All 42 tests passed."} {
		if passClaim(s) == "" {
			t.Errorf("not seen as a claim: %s", s)
		}
	}
	for _, s := range []string{
		"The tests do not pass.", "I did not run the tests, so I don't know if they pass.", "Tests should pass now.", "Run it until the tests pass.",
		"CI tests passed.", "3 tests pass, 1 fails.", "Do the tests pass?", "Tests pass once you set the key.", "It blocks an agent that says \"tests pass\".",
		"```\nall tests pass\n```", "Passed the config to the test server.",
	} {
		if got := passClaim(s); got != "" {
			t.Errorf("wrongly seen as a claim: %s", s)
		}
	}
}

func TestFinishSendsBackAFalseClaim(t *testing.T) {
	file := transcript(t, use("Bash", "1", "ls"), result("1", false), say("All tests pass."))
	for _, c := range []struct {
		client string
		active bool
		code   int
	}{{"claude", false, 2}, {"claude", true, 0}, {"codex", false, 0}} {
		in, _ := json.Marshal(map[string]any{"session_id": "s", "hook_event_name": "Stop", "cwd": t.TempDir(), "transcript_path": file, "stop_hook_active": c.active})
		var out, errw bytes.Buffer
		if code := runHook([]string{"--client", c.client, "--state-dir", t.TempDir()}, bytes.NewReader(in), &out, &errw); code != c.code {
			t.Errorf("%+v: exit %d %s", c, code, errw.String())
		}
	}
}

func TestAHugeTranscriptIsReadFromTheEnd(t *testing.T) {
	old := maxTranscript
	maxTranscript = 4096
	t.Cleanup(func() { maxTranscript = old })
	const lie = "All tests pass."
	filler := say(strings.Repeat("x", 10_000)) // one line longer than the limit
	failed := []map[string]any{use("Bash", "1", "go test ./..."), result("1", true), say(lie)}
	if got := unprovenClaim(transcript(t, append([]map[string]any{filler}, failed...)...), ""); !strings.Contains(got, "last test run failed") {
		t.Errorf("a failed run near the end was missed: %q", got)
	}
	// The run is in the part that is not read, so nothing can be said about it.
	if got := unprovenClaim(transcript(t, use("Bash", "1", "go test ./..."), result("1", false), filler, say(lie)), ""); got != "" {
		t.Errorf("accused with only part of the transcript read: %q", got)
	}
	if got := unprovenClaim(transcript(t, say(lie)), ""); !strings.Contains(got, "no test ran") {
		t.Errorf("a short transcript is read whole: %q", got)
	}
}
