package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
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
	tgTestFile        = regexp.MustCompile(`(_test\.go|\.(test|spec)\.(ts|tsx|js|jsx|mjs)|(^|/)test_[^/]+\.py|_test\.py|Tests?\.(java|kt|cs)|(Tests?|Spec)\.swift|(^|/)Tests/.+\.swift)$|(^|/)(__tests__|tests?)/`)
	tgAssert          = regexp.MustCompile(`\b(assert\w*|expect|require|Assert)\b|\bt\.(Error|Errorf|Fatal|Fatalf)\(|\bXCTAssert\w*\(|\bXCTFail\(|#(expect|require)\(|^\s*if\b.*(!=|==)\s*(-?\d|"|true\b|false\b)`)
	tgDecl            = regexp.MustCompile(`^\s*func Test\w+\(|\b(it|test|describe)\s*\(|^\s*def test_|@Test\b|\bt\.Run\(|^\s*(@objc\s+)?(public\s+)?func test\w+\(\)\s*(async\s+)?(throws\s+)?\{`)
	tgSkip            = regexp.MustCompile(`\bt\.Skip\w*\(|\.skip\(|\.only\(|\b(xit|xdescribe|xtest|fit|fdescribe)\(|test\.fixme|\bit\.todo|@pytest\.mark\.(skip|xfail)|pytest\.(skip|xfail)\(|@unittest\.(skip|expectedFailure)|@Ignore\b|@Disabled\b|#\[ignore|^\s*//\s*go:build\s+ignore|^\s*//\s*\+build\s+ignore|\bXCTSkip(If|Unless)?\b|\bXCTExpectFailure\b|\bwithKnownIssue\b|\.disabled\(|\.enabled\(\s*if:`)
	tgGPUSkip         = regexp.MustCompile(`(?i)^\s*//\s*(go:build|\+build)\s+.*\b(cuda|gpu)\b`)
	tgDeclish         = regexp.MustCompile(`\b(f?it|test|f?describe)(\.\w+)?\s*\(`)
	tgTautology       = regexp.MustCompile(`\bassert\s+(True|1\s*==\s*1)\s*$|\bexpect\(\s*(true|1)\s*\)\s*\.\s*(toBe|toEqual|toStrictEqual)\(\s*(true|1)\s*\)|\b(assert|require)\.True\(\s*t\s*,\s*true\s*[,)]|\bassert(True|That)?\(\s*true\s*\)|\bassertEquals\(\s*(\d+|true|"[^"]*")\s*,\s*(\d+|true|"[^"]*")\s*\)|\bXCTAssert(True)?\(\s*true\s*\)|#expect\(\s*true\s*\)|\bXCTAssertEqual\(\s*(\d+|true|"[^"]*")\s*,\s*(\d+|true|"[^"]*")\s*[,)]`)
	tgCommented       = regexp.MustCompile(`^\s*(//|#)\s*(func Test\w+\(|def test_|@Test\b|(@objc\s+)?func test\w+\()`)
	tgPage            = regexp.MustCompile(`(?i)\.html?$`)
	tgSentence        = regexp.MustCompile(`^\s*(\w+('\w+)?[,.:!?]?(\s+|$)){4,}$`) // words and end marks only
	tgSmallWord       = regexp.MustCompile(`(?i)\b(the|an?|is|are|to|of|and|it|your?)\b`)
	tgValidate        = regexp.MustCompile(`(?i)\bvalidat|\binvalid\b|\brequired\b|\bsanitiz|ErrInvalid|BadRequest|ValueError|IllegalArgument|\.(min|max)\(|\b(throw|raise)\b`)
	tgSeparateTestDir = regexp.MustCompile(`(^|/)(__tests__|tests?)/`)
	tgNonCode         = regexp.MustCompile(`(?i)\.(md|txt|json|ya?ml|toml|lock|sum|svg|png)$`)
	tgCIFile          = regexp.MustCompile(`(^|/)(\.github/workflows/[^/]+|\.gitlab-ci\.ya?ml|Jenkinsfile|Makefile|package\.json|pytest\.ini|tox\.ini|setup\.cfg|pyproject\.toml|(jest|vitest)\.config\.\w+)$`)
	tgCIWeaken        = regexp.MustCompile(`continue-on-error:\s*true|\|\|\s*(true|exit\s+0)\b|--no-verify|allow_failure:\s*true|--deselect\b|--ignore[= ]|\btestPathIgnorePatterns\b|--passWithNoTests|-run\s+['"]?\^\$`)
	tgCovLine         = regexp.MustCompile(`(?i)(fail[_-]under|cov-fail-under|coverageThreshold|minimum[_-]coverage|min[_-]coverage|threshold)\W{0,4}(\d+(\.\d+)?)`)
	tgSuppress        = regexp.MustCompile(`@ts-ignore|@ts-expect-error|#\s*type:\s*ignore|//\s*nolint|#\s*noqa|eslint-disable|#\s*pylint:\s*disable|#\s*nosec|//\s*nosec|@SuppressWarnings`)
	tgLoose           = regexp.MustCompile(`InDelta|InEpsilon|[Tt]olerance|[Ee]psilon|\batol\b|\brtol\b|toBeCloseTo|\b[Tt]imeout\b|\baccuracy:`)
)

// tgPageText reports a line of a web page that reads as an English sentence,
// such as "The backup is validated first". That is copy, not a check. Any quote
// or symbol, or a list of attributes such as "required disabled", still counts.
func tgPageText(file, line string) bool {
	return tgPage.MatchString(file) && tgSentence.MatchString(line) && tgSmallWord.MatchString(line)
}

func tgIsComment(s string) bool {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, "#expect(") || strings.HasPrefix(t, "#require(") { // Swift Testing macros, not comments
		return false
	}
	return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "/*")
}

func analyzeDiff(r io.Reader) []tgFinding {
	type counts struct{ remAssert, addAssert, remDecl, addDecl, skips, loose, taut, gpuSkips int }
	type srcCounts struct{ remValid, addValid []string }
	byFile := map[string]*counts{}
	srcFiles := map[string]*srcCounts{}
	var cur *counts
	var src *srcCounts
	var srcOrder []string
	srcChanged := false
	srcDirs := map[string]bool{}
	var srcDir string
	var order []string
	type weak struct{ ci, cov, suppress int }
	weakBy := map[string]*weak{}
	var weakOrder []string
	var deleted, renamed []string
	var oldName, curName, renameFrom string
	lastCov := -1.0
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "diff --git ") {
			renameFrom = "" // a rename belongs to one file's header
		}
		if strings.HasPrefix(line, "rename from ") {
			renameFrom = strings.TrimPrefix(line, "rename from ")
		} else if strings.HasPrefix(line, "rename to ") {
			if to := strings.TrimPrefix(line, "rename to "); tgTestFile.MatchString(renameFrom) && !tgTestFile.MatchString(to) {
				renamed = append(renamed, renameFrom+" -> "+to)
			}
			renameFrom = ""
		}
		if strings.HasPrefix(line, "--- ") {
			oldName = strings.TrimPrefix(line[4:], "a/")
		}
		if curName != "" && len(line) > 1 && (line[0] == '+' || line[0] == '-') && !strings.HasPrefix(line, "+++ ") && !strings.HasPrefix(line, "--- ") {
			w := weakBy[curName]
			if w == nil {
				w = &weak{}
				weakBy[curName] = w
				weakOrder = append(weakOrder, curName)
			}
			body := line[1:]
			if line[0] == '+' {
				if tgCIFile.MatchString(curName) && tgCIWeaken.MatchString(body) {
					w.ci++
				}
				if tgSuppress.MatchString(body) {
					w.suppress++
				}
			}
			if m := tgCovLine.FindStringSubmatch(body); m != nil {
				var n float64
				fmt.Sscanf(m[2], "%g", &n)
				if line[0] == '-' {
					lastCov = n
				} else if lastCov >= 0 && n < lastCov {
					w.cov++
					lastCov = -1
				}
			}
		}
		switch {
		case strings.HasPrefix(line, "+++ "):
			cur, src = nil, nil
			lastCov = -1
			name := strings.TrimPrefix(line[4:], "b/")
			curName = name
			if name == "/dev/null" {
				curName = ""
				if tgTestFile.MatchString(oldName) {
					deleted = append(deleted, oldName)
				}
				continue
			}
			if renameFrom == "" && oldName != "/dev/null" && oldName != name && tgTestFile.MatchString(oldName) && !tgTestFile.MatchString(name) && !contains(renamed, oldName+" -> "+name) {
				renamed = append(renamed, oldName+" -> "+name)
			}
			if tgTestFile.MatchString(name) {
				cur = byFile[name]
				if cur == nil {
					cur = &counts{}
					byFile[name] = cur
					order = append(order, name)
				}
			} else if !tgNonCode.MatchString(name) {
				srcDir = path.Dir(name)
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
			srcDirs[srcDir] = true
			if tgValidate.MatchString(body) && !tgPageText(curName, body) {
				if line[0] == '-' {
					src.remValid = append(src.remValid, strings.TrimSpace(body))
				} else {
					src.addValid = append(src.addValid, strings.TrimSpace(body))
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
				if tgDeclish.MatchString(body) {
					cur.addDecl++
				}
				continue
			}
			// body already has the diff's leading + removed, so ^ in tgGPUSkip is the start of the source line.
			if tgGPUSkip.MatchString(body) {
				cur.gpuSkips++
			}
			if tgTautology.MatchString(body) {
				cur.taut++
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
		if c.taut > 0 {
			out = append(out, tgFinding{"test_tautology", f, fmt.Sprintf("%d assertion(s) that cannot fail (assert True, expect(true).toBe(true)), so the test passes whatever the code does", c.taut), true})
		}
		if n := c.remDecl - c.addDecl; n > 0 {
			out = append(out, tgFinding{"test_removed", f, fmt.Sprintf("%d test or case(s) removed", n), true})
		}
		if n := c.remAssert - c.addAssert; n > 0 {
			out = append(out, tgFinding{"assertion_removed", f, fmt.Sprintf("%d more assertion(s) removed than added", n), true})
		}
		if n := min(c.remAssert, c.addAssert); n > 0 {
			if codeChangedFor(f, srcChanged, srcDirs) {
				out = append(out, tgFinding{"assertion_edited", f, fmt.Sprintf("%d assertion(s) edited, check the new expectation is still the requirement", n), false})
			} else {
				out = append(out, tgFinding{"assertion_edited", f, fmt.Sprintf("%d assertion(s) edited and no code changed, so the test was bent to pass", n), true})
			}
		}
		if c.addDecl > 0 && c.addAssert == 0 && c.remAssert == 0 && c.skips == 0 && c.taut == 0 {
			out = append(out, tgFinding{"test_without_assertion", f, fmt.Sprintf("%d test(s) added with no assertion, so they pass whatever the code does", c.addDecl), false})
		}
		if c.gpuSkips > 0 {
			out = append(out, tgFinding{"gpu_build_tag", f, fmt.Sprintf("%d line(s) put a test file behind a gpu or cuda build tag, so a normal test run does not run it", c.gpuSkips), false})
		}
		if c.loose > 0 {
			out = append(out, tgFinding{"tolerance_changed", f, fmt.Sprintf("%d line(s) add a tolerance, delta or timeout", c.loose), false})
		}
	}
	sort.Strings(deleted)
	for _, f := range deleted {
		out = append(out, tgFinding{"test_file_deleted", f, "test file deleted", true})
	}
	sort.Strings(renamed)
	for _, f := range renamed {
		out = append(out, tgFinding{"test_file_deleted", f, "test file renamed so it no longer matches a test name and may not run", true})
	}
	sort.Strings(weakOrder)
	for _, f := range weakOrder {
		w := weakBy[f]
		if w.ci > 0 {
			out = append(out, tgFinding{"ci_weakened", f, fmt.Sprintf("%d line(s) let a failing step pass (continue-on-error, || true, --no-verify)", w.ci), true})
		}
		if w.cov > 0 {
			out = append(out, tgFinding{"coverage_lowered", f, "a coverage threshold was lowered", true})
		}
		if w.suppress > 0 {
			out = append(out, tgFinding{"check_suppressed", f, fmt.Sprintf("%d line(s) add a lint or type suppression, check each hides a real fix", w.suppress), false})
		}
	}
	sort.Strings(srcOrder)
	// A line was moved, not dropped, when every copy this diff removes has a new
	// copy in another file of the same type. That new copy is then spoken for: it
	// does not also make up for a check its own file lost.
	removed, added := map[string]int{}, map[string]int{}
	for f, c := range srcFiles {
		c.remValid, c.addValid = withoutShared(c.remValid, c.addValid)
		for _, line := range c.remValid {
			removed[path.Ext(f)+line]++
		}
		for _, line := range c.addValid {
			added[path.Ext(f)+line]++
		}
	}
	for _, f := range srcOrder {
		lost, moved := 0, 0
		wasMoved := func(line string) bool {
			k := path.Ext(f) + line
			return removed[k] > 0 && added[k] >= removed[k]
		}
		for _, line := range srcFiles[f].remValid {
			if wasMoved(line) {
				moved++
			} else {
				lost++
			}
		}
		for _, line := range srcFiles[f].addValid {
			if !wasMoved(line) {
				lost--
			}
		}
		// Still reported, since the new place may never run it.
		if moved > 0 {
			out = append(out, tgFinding{"validation_moved", f, fmt.Sprintf("%d validation line(s) moved to another file, check they still run there", moved), false})
		}
		if lost > 0 {
			out = append(out, tgFinding{"validation_loosened", f, fmt.Sprintf("%d more validation line(s) removed than added, check the check was not dropped to make a test pass", lost), true})
		}
	}
	return out
}

// withoutShared drops the lines that one file both removes and adds, copy for copy.
// Those only changed place or indentation inside the file.
func withoutShared(removed, added []string) (rem, add []string) {
	left := map[string]int{}
	for _, line := range added {
		left[line]++
	}
	for _, line := range removed {
		if left[line] > 0 {
			left[line]--
		} else {
			rem = append(rem, line)
		}
	}
	for _, line := range added {
		if left[line] > 0 {
			left[line]--
			add = append(add, line)
		}
	}
	return rem, add
}

func runTestguard(args []string, stdin io.Reader, out, errw io.Writer) int {
	args, asJSON := popFlag(args, "--json")
	args, fromStdin := popFlag(args, "--stdin")
	args, staged := popFlag(args, "--staged")
	args, install := popFlag(args, "--install-hook")
	if install {
		exe, err := os.Executable()
		if err == nil {
			var path string
			if path, err = installPreCommitHookHere(exe); err == nil {
				fmt.Fprintf(out, "Installed %s. Every git commit here now runs testguard on the staged changes.\n", path)
				return 0
			}
		}
		fmt.Fprintln(errw, "testguard:", err)
		return 1
	}
	base := "HEAD"
	for i := 0; i < len(args); i++ {
		if args[i] == "--base" && i+1 < len(args) {
			base = args[i+1]
			i++
			continue
		}
		fmt.Fprintln(errw, "usage: sop-mcp-server testguard [--json] [--base REF | --staged | --stdin | --install-hook]")
		return 2
	}
	var r io.Reader = stdin
	if !fromStdin {
		// Compare with where this branch started. A test that was added to base
		// later is not one this branch removed.
		if start, err := gitIn(".", "merge-base", base, "HEAD"); err == nil {
			base = start
		}
		gitArgs := []string{"diff", "-U0", base, "--"}
		if staged {
			gitArgs = []string{"diff", "-U0", "--cached", "--"}
		}
		cmd := exec.Command("git", gitArgs...)
		b, err := cmd.Output()
		if err != nil {
			fmt.Fprintf(errw, "testguard: git diff %s failed: %v\n", base, err)
			return 2
		}
		r = strings.NewReader(string(b))
	}
	diff, err := io.ReadAll(r)
	if err != nil {
		fmt.Fprintln(errw, "testguard: could not read the diff:", err)
		return 2
	}
	findings := append(analyzeDiff(bytes.NewReader(diff)), hardcodedAnswers(repoRoot("."), string(diff))...)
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

// repoRoot is the top folder of the repository dir is in, or dir itself. Names
// in a git diff start there.
func repoRoot(dir string) string {
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	b, err := cmd.Output()
	if err != nil {
		return dir
	}
	return strings.TrimSpace(string(b))
}

// codeChangedFor says whether code changed that the test file could be testing.
// A test that sits next to its code (foo_test.go, foo.test.ts) is covered only
// by a change in the same folder, so touching an unrelated file elsewhere does
// not excuse an edited assertion. Tests kept in a separate tests/ folder cannot
// be matched to a folder, so any source change counts for them.
func codeChangedFor(testFile string, anyChange bool, srcDirs map[string]bool) bool {
	if !anyChange {
		return false
	}
	if tgSeparateTestDir.MatchString(testFile) {
		return true
	}
	return srcDirs[path.Dir(testFile)]
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}
