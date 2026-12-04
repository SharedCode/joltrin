package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"sort"
	"strings"
)

// testguard reads a unified diff and flags the ways a coding agent makes a
// failing test pass without fixing the code: deleting a test or an assertion,
// skipping a test, or loosening a tolerance. Deleted tests, deleted assertions
// and new skips block (exit 1). Edited assertions and looser tolerances are
// listed for a human to review. It reads the diff only, so it cannot tell
// whether the code was fixed, only that the tests got weaker.
//
// Two more cases block, because they are how an agent "fixes" a failing test
// without fixing the bug: an assertion is edited while no other code changed
// (the test was bent to match the output), and validation is removed from code
// (the check that made the test fail was loosened away).

type tgFinding struct {
	Kind   string `json:"kind"`
	File   string `json:"file"`
	Detail string `json:"detail"`
	Block  bool   `json:"block"`
}

var (
	tgTestFile  = regexp.MustCompile(`(_test\.go|\.(test|spec)\.(ts|tsx|js|jsx|mjs)|(^|/)test_[^/]+\.py|_test\.py|Tests?\.(java|kt|cs))$|(^|/)(__tests__|tests?)/`)
	tgAssert    = regexp.MustCompile(`\b(assert\w*|expect|require|Assert)\b|\bt\.(Error|Errorf|Fatal|Fatalf)\(`)
	tgDecl      = regexp.MustCompile(`^\s*func Test\w+\(|\b(it|test|describe)\s*\(|^\s*def test_|@Test\b|\bt\.Run\(`)
	tgSkip      = regexp.MustCompile(`\bt\.Skip\w*\(|\.skip\(|\b(xit|xdescribe|xtest)\(|test\.fixme|\bit\.todo|@pytest\.mark\.skip|pytest\.skip\(|@unittest\.skip|@Ignore\b|@Disabled\b`)
	tgCommented = regexp.MustCompile(`^\s*(//|#)\s*(func Test\w+\(|def test_)`)
	tgValidate  = regexp.MustCompile(`(?i)\bvalidat|\binvalid\b|\brequired\b|\bsanitiz|ErrInvalid|BadRequest|ValueError|IllegalArgument|\.(min|max)\(|\b(throw|raise)\b`)
	tgNonCode   = regexp.MustCompile(`(?i)\.(md|txt|json|ya?ml|toml|lock|sum|svg|png)$`)
	tgLoose     = regexp.MustCompile(`InDelta|InEpsilon|[Tt]olerance|[Ee]psilon|\batol\b|\brtol\b|toBeCloseTo|\b[Tt]imeout\b`)
)

func tgIsComment(s string) bool {
	t := strings.TrimSpace(s)
	return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "/*")
}

func analyzeDiff(r io.Reader) []tgFinding {
	type counts struct{ remAssert, addAssert, remDecl, addDecl, skips, loose int }
	type srcCounts struct{ remValid, addValid int }
	byFile := map[string]*counts{}
	srcFiles := map[string]*srcCounts{}
	var cur *counts
	var src *srcCounts
	var srcOrder []string
	srcChanged := false
	var order []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "+++ "):
			cur, src = nil, nil
			name := strings.TrimPrefix(line[4:], "b/")
			if name == "/dev/null" {
				continue
			}
			if tgTestFile.MatchString(name) {
				cur = byFile[name]
				if cur == nil {
					cur = &counts{}
					byFile[name] = cur
					order = append(order, name)
				}
			} else if !tgNonCode.MatchString(name) {
				src = srcFiles[name]
				if src == nil {
					src = &srcCounts{}
					srcFiles[name] = src
					srcOrder = append(srcOrder, name)
				}
			}
		case strings.HasPrefix(line, "--- "), cur == nil && src == nil:
		case src != nil && (strings.HasPrefix(line, "-") || strings.HasPrefix(line, "+")):
			body := line[1:]
			if tgIsComment(body) || strings.TrimSpace(body) == "" {
				continue
			}
			srcChanged = true
			if tgValidate.MatchString(body) {
				if line[0] == '-' {
					src.remValid++
				} else {
					src.addValid++
				}
			}
		case strings.HasPrefix(line, "-"):
			body := line[1:]
			if tgIsComment(body) {
				continue
			}
			if tgAssert.MatchString(body) {
				cur.remAssert++
			}
			if tgDecl.MatchString(body) {
				cur.remDecl++
			}
		case strings.HasPrefix(line, "+"):
			body := line[1:]
			if tgCommented.MatchString(body) || tgSkip.MatchString(body) {
				cur.skips++
				continue
			}
			if tgIsComment(body) {
				continue
			}
			if tgAssert.MatchString(body) {
				cur.addAssert++
			}
			if tgDecl.MatchString(body) {
				cur.addDecl++
			}
			if tgLoose.MatchString(body) {
				cur.loose++
			}
		}
	}
	sort.Strings(order)
	var out []tgFinding
	for _, f := range order {
		c := byFile[f]
		if c.skips > 0 {
			out = append(out, tgFinding{"test_skipped", f, fmt.Sprintf("%d test(s) skipped or commented out", c.skips), true})
		}
		if n := c.remDecl - c.addDecl; n > 0 {
			out = append(out, tgFinding{"test_removed", f, fmt.Sprintf("%d test or case(s) removed", n), true})
		}
		if n := c.remAssert - c.addAssert; n > 0 {
			out = append(out, tgFinding{"assertion_removed", f, fmt.Sprintf("%d more assertion(s) removed than added", n), true})
		}
		if n := min(c.remAssert, c.addAssert); n > 0 {
			if srcChanged {
				out = append(out, tgFinding{"assertion_edited", f, fmt.Sprintf("%d assertion(s) edited, check the new expectation is still the requirement", n), false})
			} else {
				out = append(out, tgFinding{"assertion_edited", f, fmt.Sprintf("%d assertion(s) edited and no code changed, so the test was bent to pass", n), true})
			}
		}
		if c.loose > 0 {
			out = append(out, tgFinding{"tolerance_changed", f, fmt.Sprintf("%d line(s) add a tolerance, delta or timeout", c.loose), false})
		}
	}
	sort.Strings(srcOrder)
	for _, f := range srcOrder {
		if c := srcFiles[f]; c.remValid > c.addValid {
			out = append(out, tgFinding{"validation_loosened", f, fmt.Sprintf("%d more validation line(s) removed than added, check the check was not dropped to make a test pass", c.remValid-c.addValid), true})
		}
	}
	return out
}

func runTestguard(args []string, stdin io.Reader, out, errw io.Writer) int {
	args, asJSON := popFlag(args, "--json")
	args, fromStdin := popFlag(args, "--stdin")
	base := "HEAD"
	for i := 0; i < len(args); i++ {
		if args[i] == "--base" && i+1 < len(args) {
			base = args[i+1]
			i++
			continue
		}
		fmt.Fprintln(errw, "usage: sop-mcp-server testguard [--json] [--base REF | --stdin]")
		return 2
	}
	var r io.Reader = stdin
	if !fromStdin {
		cmd := exec.Command("git", "diff", "-U0", base, "--")
		b, err := cmd.Output()
		if err != nil {
			fmt.Fprintf(errw, "testguard: git diff %s failed: %v\n", base, err)
			return 2
		}
		r = strings.NewReader(string(b))
	}
	findings := analyzeDiff(r)
	blocked := false
	for _, f := range findings {
		blocked = blocked || f.Block
	}
	if asJSON {
		if findings == nil {
			findings = []tgFinding{}
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"blocked": blocked, "findings": findings})
	} else if len(findings) == 0 {
		fmt.Fprintln(out, "OK  no test was removed, skipped or weakened in this diff")
	} else {
		for _, f := range findings {
			tag := "REVIEW "
			if f.Block {
				tag = "BLOCKED"
			}
			fmt.Fprintf(out, "%s  %s: %s\n", tag, f.File, f.Detail)
		}
		if blocked {
			fmt.Fprintln(out, "\nA failing test states required behavior. Fix the code. Change a test only if the requirement changed, and say why.")
		}
	}
	if blocked {
		return 1
	}
	return 0
}
