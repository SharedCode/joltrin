package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The hook runs before a command, so only the transcript knows how it ended.
func TestAStepWhoseCommandFailedDoesNotCount(t *testing.T) {
	const drop, dump, list = "dropdb prod", "pg_dump prod > b", "pg_restore --list b"
	type ran struct {
		cmd    string
		failed bool
	}
	for name, c := range map[string]struct {
		before []ran
		want   int
		says   string
	}{
		"both worked":                     {[]ran{{dump, false}, {list, false}}, 0, ""},
		"the backup failed":               {[]ran{{dump, true}, {list, false}}, 2, "You ran take_backup in this session, but its command failed"},
		"the check failed":                {[]ran{{dump, false}, {list, true}}, 2, "You ran validate_backup in this session, but its command failed"},
		"failed, then worked":             {[]ran{{dump, true}, {dump, false}, {list, false}}, 0, ""},
		"the check came before the retry": {[]ran{{dump, true}, {list, false}, {dump, false}}, 2, "Run first: validate_backup"},
		"another command failed":          {[]ran{{dump, false}, {"ls nope", true}, {list, false}}, 0, ""},
	} {
		t.Run(name, func(t *testing.T) {
			tempHome(t)
			dir := t.TempDir()
			var lines []map[string]any
			run := func(cmd string) (int, string) {
				id := "toolu_" + string(rune('a'+len(lines)))
				in, _ := json.Marshal(map[string]any{"session_id": "s", "tool_name": "Bash", "tool_use_id": id,
					"transcript_path": transcript(t, lines...), "tool_input": map[string]string{"command": cmd}})
				var out, errw bytes.Buffer
				code := runHook([]string{"--state-dir", dir, "--enforce"}, bytes.NewReader(in), &out, &errw)
				lines = append(lines, use("Bash", id, cmd))
				return code, errw.String()
			}
			for _, r := range c.before {
				if code, msg := run(r.cmd); code != 0 {
					t.Fatalf("%q refused: %s", r.cmd, msg)
				}
				id := "toolu_" + string(rune('a'+len(lines)-1))
				lines = append(lines, result(id, r.failed))
			}
			code, msg := run(drop)
			if code != c.want || !strings.Contains(msg, c.says) {
				t.Errorf("exit %d, want %d: %s", code, c.want, msg)
			}
		})
	}
}

// A session saved by an older version has no call ids, and other agents send no
// transcript. Both keep the steps they have.
func TestStepsWithNoRecordOfHowTheyEndedCount(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	path := hookStateFile(dir, "s", "db-maintenance")
	if err := saveGateState(dir, path, gateState{Workflow: "db-maintenance", Steps: []string{"take_backup", "validate_backup"}}); err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]any{"session_id": "s", "tool_name": "Bash", "tool_use_id": "x",
		"transcript_path": transcript(t, result("y", true)), "tool_input": map[string]string{"command": "dropdb prod"}})
	var out, errw bytes.Buffer
	if code := runHook([]string{"--state-dir", dir, "--enforce"}, bytes.NewReader(in), &out, &errw); code != 0 {
		t.Errorf("an older session was refused: %s", errw.String())
	}
}

func TestFailedCallsReadsPastBrokenLines(t *testing.T) {
	good := transcript(t, result("a", true), result("b", false), result("c", true))
	data, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(data), "\n")
	broken := `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"c","is_err` + "\n"
	notBlocks := `{"type":"user","message":{"content":"a b c"}}` + "\n"
	file := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(file, []byte(broken+lines[0]+notBlocks+"\x00\n"+lines[1]+broken+lines[2]+broken[:40]), 0o600); err != nil {
		t.Fatal(err)
	}
	got := failedCalls(file, []string{"a", "b", "c", "", "never"})
	if len(got) != 2 || !got["a"] || !got["c"] {
		t.Errorf("got %v, want a and c", got)
	}
	for _, none := range []string{"", "relative.jsonl", filepath.Join(t.TempDir(), "gone.jsonl"), t.TempDir()} {
		if got := failedCalls(none, []string{"a"}); len(got) != 0 {
			t.Errorf("%q: got %v, want none", none, got)
		}
	}
}
