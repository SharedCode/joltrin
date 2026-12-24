package main

import (
	"bytes"
	"encoding/json"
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
