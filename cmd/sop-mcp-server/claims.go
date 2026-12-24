package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

// An agent sometimes says the tests pass when it never ran them, or when the
// last run failed. Claude Code gives the finish hook a transcript of the
// session, so the claim can be compared with what ran. The check only speaks up
// when the transcript contradicts a flat claim. It cannot tell whether the
// tests that did run were the right ones.

var (
	// tgPassClaim is a flat statement that tests pass. tgPassHedge marks a
	// sentence that is a plan, a condition, a report of failures or about CI.
	tgPassClaim = regexp.MustCompile(`(?i)\b(tests?|test suite|suite|specs?)\b[^.\n]{0,40}\b(pass|passes|passed|passing|(is|are) green)\b|\bpassing tests\b`)
	tgPassHedge = regexp.MustCompile(`(?i)\b(not|no|never|none|cannot|without|should|would|will|could|might|may|must|if|once|when|until|unless|before|after|whether|so that|to make|make sure|ensure|need|needs|want|except|but|fail\w*|broke\w*|unverified|assum\w*|expect\w*|CI|workflow|pipeline|checks?|you|your|every time|previously|earlier|claim\w*|says?|said)\b|n't\b|\?|"|“|\x60`)

	// tgTestRunner is a command that runs tests and exits non-zero when one
	// fails. tgMaybeTests is anything that could have run them, such as a
	// script, and is enough to stay quiet.
	tgTestRunner = regexp.MustCompile(`(?i)\bgo\s+test\b|\bpytest\b|\bunittest\b|\b(npm|pnpm|yarn|bun)\s+(run\s+)?test|\b(jest|vitest|mocha|playwright\s+test|rspec|phpunit|ctest|tox|nox)\b|\b(cargo|swift|dotnet|bazel|mix|deno|flutter|rails)\s+test\b|\bmake\s+(test|check)|\b(mvn|mvnw|gradle|gradlew)\b.*\b(test|check|verify|build)\b|\bxcodebuild\b.*\btest`)
	tgMaybeTests = regexp.MustCompile(`(?i)test|spec|check|verify|valid|\bmake\b|\bjust\b|\bgh\s+(run|pr)\b|\.(sh|py|js|mjs|ts|rb|ps1)\b|\bmvn|gradle`)
)

// claimCheck follows a transcript line by line.
type claimCheck struct {
	said       string // the agent's words since the last tool call
	couldTest  bool   // something ran that may have run tests
	lastID     string // the last test runner call
	lastCmd    string
	lastFailed bool
}

type transcriptLine struct {
	Type             string `json:"type"`
	IsSidechain      bool   `json:"isSidechain"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	Message          struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type transcriptBlock struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	ToolUseID string `json:"tool_use_id"`
	IsError   bool   `json:"is_error"`
	Input     struct {
		Command string `json:"command"`
	} `json:"input"`
}

func (c *claimCheck) feed(line []byte) {
	if !bytes.Contains(line, []byte(`"message"`)) {
		return
	}
	var l transcriptLine
	if json.Unmarshal(line, &l) != nil || (l.Type != "assistant" && l.Type != "user") {
		return
	}
	if l.IsCompactSummary {
		c.couldTest = true // earlier work is out of sight, so do not guess
	}
	var blocks []transcriptBlock
	if json.Unmarshal(l.Message.Content, &blocks) != nil {
		// A plain string: what the person typed, or a command they ran with "!".
		if bytes.Contains(l.Message.Content, []byte("bash-input")) {
			c.couldTest = true
		}
		return
	}
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if l.Type == "assistant" && !l.IsSidechain {
				c.said += b.Text + "\n"
			} else if strings.Contains(b.Text, "bash-input") {
				c.couldTest = true
			}
		case "tool_use":
			c.said = ""
			switch {
			case b.Input.Command == "":
				// Another agent or an outside tool may have run them.
				if b.Name == "Agent" || b.Name == "Task" || b.Name == "Skill" || strings.HasPrefix(b.Name, "mcp__") {
					c.couldTest = true
				}
			case tgTestRunner.MatchString(b.Input.Command):
				c.couldTest, c.lastID, c.lastCmd, c.lastFailed = true, b.ID, b.Input.Command, false
			case tgMaybeTests.MatchString(b.Input.Command):
				c.couldTest = true
			}
		case "tool_result":
			if b.ToolUseID != "" && b.ToolUseID == c.lastID {
				c.lastFailed = b.IsError
			}
		}
	}
}

// verdict is what is wrong with the last thing the agent said, or "".
func (c *claimCheck) verdict() string {
	claim := passClaim(c.said)
	switch {
	case claim == "":
		return ""
	case !c.couldTest:
		return "You said \"" + claim + "\", but no test ran in this session. Run the tests, or say they were not run."
	case c.lastFailed:
		return "You said \"" + claim + "\", but the last test run failed: " + clip(c.lastCmd, 120) + ". Fix it and run it again, or say what still fails."
	}
	return ""
}

// passClaim returns the first sentence that says flatly that tests pass.
func passClaim(text string) string {
	inCode := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inCode = !inCode
		}
		if inCode {
			continue
		}
		for _, s := range strings.SplitAfter(line, ". ") {
			if tgPassClaim.MatchString(s) && !tgPassHedge.MatchString(s) {
				return clip(strings.Trim(s, " *-#."), 160)
			}
		}
	}
	return ""
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

// maxTranscript is how much of a transcript is read, from the end. It also
// bounds the length of one line.
var maxTranscript int64 = 64 << 20

// unprovenClaim checks the end of the transcript at file. said is the agent's
// last message when the client sends it, since the file can lag behind.
func unprovenClaim(file, said string) string {
	if said != "" && passClaim(said) == "" {
		return ""
	}
	var c claimCheck
	whole, ok := readTranscript(file, c.feed)
	if !ok {
		return ""
	}
	if !whole {
		c.couldTest = true // tests may have run in the part that is not read
	}
	if said != "" {
		c.said = said
	}
	return c.verdict()
}

// failedCalls returns which of these tool calls the transcript says failed. A
// call it says nothing about is not in the answer. A line that is not valid JSON
// is skipped and the lines after it still count. With no transcript to read the
// answer is empty, so a step counts the way it does for agents that send none.
func failedCalls(file string, calls []string) map[string]bool {
	failed := map[string]bool{}
	readTranscript(file, func(line []byte) {
		if !slices.ContainsFunc(calls, func(id string) bool { return id != "" && bytes.Contains(line, []byte(id)) }) {
			return
		}
		var l transcriptLine
		var blocks []transcriptBlock
		if json.Unmarshal(line, &l) != nil || l.Type != "user" || json.Unmarshal(l.Message.Content, &blocks) != nil {
			return
		}
		for _, b := range blocks {
			if b.Type == "tool_result" && b.IsError && slices.Contains(calls, b.ToolUseID) {
				failed[b.ToolUseID] = true
			}
		}
	})
	return failed
}

// readTranscript gives feed each line at the end of the transcript at file.
// whole is false when the start was too far back to read, and ok is false when
// there is no transcript to read.
func readTranscript(file string, feed func([]byte)) (whole, ok bool) {
	if !filepath.IsAbs(file) || filepath.Ext(file) != ".jsonl" {
		return false, false
	}
	st, err := os.Stat(file)
	if err != nil || !st.Mode().IsRegular() {
		return false, false
	}
	f, err := pathsafety.Open(file)
	if err != nil {
		return false, false
	}
	defer f.Close()
	skip := st.Size() - maxTranscript
	if skip > 0 {
		if _, err := f.Seek(skip, io.SeekStart); err != nil {
			return false, false
		}
	}
	r := bufio.NewReaderSize(io.LimitReader(f, maxTranscript), 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		feed(line)
		if err != nil {
			return skip <= 0, err == io.EOF
		}
	}
}
