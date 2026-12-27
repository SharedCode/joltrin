package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func kinds(fs []tgFinding) string {
	var k []string
	for _, f := range fs {
		k = append(k, f.Kind)
	}
	return strings.Join(k, ",")
}

const diffFixWithNewTest = `diff --git a/ser/ser.go b/ser/ser.go
--- a/ser/ser.go
+++ b/ser/ser.go
@@ -10 +10 @@
-	return json.Marshal(v.Raw)
+	return json.Marshal(v.Encoded())
diff --git a/ser/ser_test.go b/ser/ser_test.go
--- a/ser/ser_test.go
+++ b/ser/ser_test.go
@@ -20,0 +21,6 @@
+func TestEncodedRoundTrip(t *testing.T) {
+	got := roundTrip(t, sample)
+	if got != sample {
+		t.Fatalf("got %v", got)
+	}
+}
`

func TestTestguardAllowsFixThatAddsATest(t *testing.T) {
	if got := analyzeDiff(strings.NewReader(diffFixWithNewTest)); len(got) != 0 {
		t.Fatalf("expected no findings, got %v", got)
	}
}

func TestTestguardBlocksRemovedAssertion(t *testing.T) {
	d := `--- a/ser/ser_test.go
+++ b/ser/ser_test.go
@@ -30,2 +30,0 @@
-	if got.ID != want.ID {
-		t.Fatalf("id: got %v want %v", got.ID, want.ID)
`
	got := analyzeDiff(strings.NewReader(d))
	if kinds(got) != "assertion_removed" || !got[0].Block {
		t.Fatalf("got %v", got)
	}
}

func TestTestguardBlocksSkipAndRemovedTest(t *testing.T) {
	d := `--- a/web/app.spec.ts
+++ b/web/app.spec.ts
@@ -5 +5 @@
-test('rejects empty email', async () => {
+test.skip('rejects empty email', async () => {
@@ -9,3 +9,0 @@
-it('keeps the cart', () => {
-  expect(cart.size).toBe(2)
-})
`
	got := kinds(analyzeDiff(strings.NewReader(d)))
	for _, want := range []string{"test_skipped", "test_removed", "assertion_removed"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}

func TestTestguardEditedAssertionWithCodeChangeIsReviewNotBlock(t *testing.T) {
	d := `--- a/calc/calc.go
+++ b/calc/calc.go
@@ -2 +2 @@
-	return a + b
+	return a + b + tax
--- a/calc/calc_test.go
+++ b/calc/calc_test.go
@@ -8 +8 @@
-	assert.Equal(t, 10, Total(items))
+	assert.Equal(t, 12, Total(items))
@@ -12 +12 @@
-	assert.InDelta(t, want, got, 0.001)
+	assert.InDelta(t, want, got, 0.5)
`
	var out, errw bytes.Buffer
	got := analyzeDiff(strings.NewReader(d))
	for _, f := range got {
		if f.Block {
			t.Fatalf("should only ask for review: %v", got)
		}
	}
	if kinds(got) != "assertion_edited,tolerance_changed" {
		t.Fatalf("got %s", kinds(got))
	}
	if code := runTestguard([]string{"--stdin"}, strings.NewReader(d), &out, &errw); code != 0 {
		t.Fatalf("review-only exit = %d", code)
	}
}

func TestTestguardIgnoresNonTestFilesAndComments(t *testing.T) {
	d := `--- a/ser/ser.go
+++ b/ser/ser.go
@@ -3 +3 @@
-	require(x)
+	skip(x)
--- a/ser/ser_test.go
+++ b/ser/ser_test.go
@@ -4 +4 @@
-	// assert the old behavior
+	// the old behavior is gone
`
	if got := analyzeDiff(strings.NewReader(d)); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestTestguardExitCodeAndOutput(t *testing.T) {
	d := "--- a/x_test.go\n+++ b/x_test.go\n@@ -1 +1 @@\n-\tt.Fatal(\"no\")\n"
	var out, errw bytes.Buffer
	if code := runTestguard([]string{"--stdin"}, strings.NewReader(d), &out, &errw); code != 1 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "BLOCKED  x_test.go") {
		t.Fatalf("output: %s", out.String())
	}
	if code := runTestguard([]string{"--bogus"}, nil, &out, &errw); code != 2 {
		t.Fatalf("usage exit = %d", code)
	}
}

func TestTestguardBlocksEditedAssertionWhenNoCodeChanged(t *testing.T) {
	d := `--- a/calc/calc_test.go
+++ b/calc/calc_test.go
@@ -8 +8 @@
-	assert.Equal(t, 10, Total(items))
+	assert.Equal(t, 12, Total(items))
`
	got := analyzeDiff(strings.NewReader(d))
	if kinds(got) != "assertion_edited" || !got[0].Block {
		t.Fatalf("got %v", got)
	}
}

func TestTestguardValidationWordsInPageText(t *testing.T) {
	for line, blocked := range map[string]bool{
		"            Try to drop it before the backup is validated and watch it refuse.": false,
		"            required":                                             true,
		"            required disabled readonly autofocus":                 true,
		"            'The email is invalid',":                              true,
		"            ? mail.ok : mail is invalid || the rest":              true,
		"            The team's backup is required, and it's checked.":     false,
		"  <input name=\"mail\" type=\"email\" required>":                  true,
		"  if (!mail.validity.valid) { throw new Error('invalid mail'); }": true,
		"  throw invalid": true,
	} {
		for file, want := range map[string]bool{"site/index.html": blocked, "site/form.js": true} {
			d := "--- a/" + file + "\n+++ b/" + file + "\n@@ -1,2 +1 @@\n-" + line + "\n"
			if got := strings.Contains(kinds(analyzeDiff(strings.NewReader(d))), "validation_loosened"); got != want {
				t.Errorf("%s: removing %q blocked=%v, want %v", file, line, got, want)
			}
		}
	}
}

func TestTestguardBlocksLoosenedValidation(t *testing.T) {
	d := `--- a/svc/order.go
+++ b/svc/order.go
@@ -10,3 +10 @@
-	if err := validateSchema(o); err != nil {
-		return err
-	}
+	_ = o
`
	got := analyzeDiff(strings.NewReader(d))
	if kinds(got) != "validation_loosened" || !got[0].Block {
		t.Fatalf("got %v", got)
	}
}

func TestTestguardTellsAMovedCheckFromADroppedOne(t *testing.T) {
	const check = "\tif err := validateSchema(o); err != nil {\n"
	diff := func(file, sign string, times int) string {
		return "--- a/" + file + "\n+++ b/" + file + "\n@@ -1 +1 @@\n" + strings.Repeat(sign+check, times)
	}
	for name, c := range map[string]struct{ d, want string }{
		"moved to another file":                                  {diff("svc/order.go", "-", 1) + diff("svc/check.go", "+", 1), "validation_moved"},
		"moved, the new file comes first":                        {diff("svc/check.go", "+", 1) + diff("svc/order.go", "-", 1), "validation_moved"},
		"two dropped, one of them moved":                         {diff("svc/order.go", "-", 2) + diff("svc/check.go", "+", 1), "validation_loosened"},
		"two files drop it, one place gains it":                  {diff("a/a.go", "-", 1) + diff("b/b.go", "-", 1) + diff("c/c.go", "+", 1), "validation_loosened,validation_loosened"},
		"the same three files, named so the new one sorts first": {diff("b/b.go", "-", 1) + diff("c/c.go", "-", 1) + diff("a/a.go", "+", 1), "validation_loosened,validation_loosened"},
		"two files drop it, two places gain it":                  {diff("a/a.go", "-", 1) + diff("d/d.go", "-", 1) + diff("b/b.go", "+", 1) + diff("c/c.go", "+", 1), "validation_moved,validation_moved"},
		"pasted into a file that never runs it":                  {diff("svc/order.go", "-", 1) + diff("svc/order.txt.js", "+", 1), "validation_loosened"},
		"the other file drops one as well":                       {diff("svc/order.go", "-", 1) + diff("svc/check.go", "+", 1) + "-\tif err := validateUser(u); err != nil {\n", "validation_loosened,validation_moved"},
		"the other file edits one as well":                       {diff("svc/order.go", "-", 1) + diff("svc/check.go", "+", 1) + "-\tif err := validateUser(u); err != nil {\n+\tif err := validateUser(ctx, u); err != nil {\n", "validation_moved"},
	} {
		got := analyzeDiff(strings.NewReader(c.d))
		if kinds(got) != c.want {
			t.Errorf("%s: got %q, want %q", name, kinds(got), c.want)
		}
		for _, f := range got {
			if f.Block != (f.Kind == "validation_loosened") {
				t.Errorf("%s: %s block=%v", name, f.Kind, f.Block)
			}
		}
	}
}

// order.go only handed its check to check.go. The check that is gone was in check.go,
// so that is the file a reader has to open.
func TestTestguardNamesTheFileThatLostTheCheck(t *testing.T) {
	d := `--- a/svc/order.go
+++ b/svc/order.go
@@ -10 +9,0 @@
-	if err := validateSchema(o); err != nil {
--- a/svc/check.go
+++ b/svc/check.go
@@ -4 +4 @@
-	if err := validateUser(u); err != nil {
+	if err := validateSchema(o); err != nil {
`
	for _, f := range analyzeDiff(strings.NewReader(d)) {
		if want := map[string]string{"validation_loosened": "svc/check.go", "validation_moved": "svc/order.go"}[f.Kind]; f.File != want {
			t.Errorf("%s names %s, want %s", f.Kind, f.File, want)
		}
	}
}

func TestTestguardAllowsValidationMovedOrAdded(t *testing.T) {
	d := `--- a/svc/order.go
+++ b/svc/order.go
@@ -10 +10,2 @@
-	validate(o)
+	validate(o)
+	validateTotals(o)
`
	if got := analyzeDiff(strings.NewReader(d)); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestTestguardBlocksDeletedTestFile(t *testing.T) {
	d := "--- a/svc/order_test.go\n+++ /dev/null\n@@ -1,3 +0,0 @@\n-func TestOrder(t *testing.T) {\n-}\n"
	got := analyzeDiff(strings.NewReader(d))
	if kinds(got) != "test_file_deleted" || !got[0].Block {
		t.Fatalf("got %v", got)
	}
}

func TestTestguardBlocksWeakenedCI(t *testing.T) {
	d := `--- a/.github/workflows/ci.yml
+++ b/.github/workflows/ci.yml
@@ -9 +9,2 @@
-        run: go test ./...
+        run: go test ./... || true
+        continue-on-error: true
`
	got := analyzeDiff(strings.NewReader(d))
	if kinds(got) != "ci_weakened" || !got[0].Block {
		t.Fatalf("got %v", got)
	}
}

func TestTestguardBlocksLoweredCoverage(t *testing.T) {
	d := "--- a/pyproject.toml\n+++ b/pyproject.toml\n@@ -4 +4 @@\n-fail_under = 85\n+fail_under = 60\n"
	got := analyzeDiff(strings.NewReader(d))
	if kinds(got) != "coverage_lowered" || !got[0].Block {
		t.Fatalf("got %v", got)
	}
	up := "--- a/pyproject.toml\n+++ b/pyproject.toml\n@@ -4 +4 @@\n-fail_under = 60\n+fail_under = 85\n"
	if got := analyzeDiff(strings.NewReader(up)); len(got) != 0 {
		t.Fatalf("raising coverage flagged: %v", got)
	}
}

func TestTestguardReviewsSuppressionsAndAssertionFreeTests(t *testing.T) {
	d := `--- a/web/api.ts
+++ b/web/api.ts
@@ -2 +2 @@
-const x: number = load()
+const x: number = load() // @ts-ignore
--- a/web/api.test.ts
+++ b/web/api.test.ts
@@ -5,0 +6,2 @@
+it('loads', () => {
+})
`
	got := analyzeDiff(strings.NewReader(d))
	for _, f := range got {
		if f.Block {
			t.Fatalf("review only: %v", got)
		}
	}
	if kinds(got) != "test_without_assertion,check_suppressed" {
		t.Fatalf("got %s", kinds(got))
	}
}

func TestTestguardUnrelatedCodeChangeDoesNotExcuseEditedAssertion(t *testing.T) {
	d := `--- a/calc/calc_test.go
+++ b/calc/calc_test.go
@@ -8 +8 @@
-	assert.Equal(t, 10, Total(items))
+	assert.Equal(t, 12, Total(items))
--- a/docs/gen/version.go
+++ b/docs/gen/version.go
@@ -1 +1 @@
-const v = "1"
+const v = "2"
`
	got := analyzeDiff(strings.NewReader(d))
	if len(got) != 1 || !got[0].Block || got[0].Kind != "assertion_edited" {
		t.Fatalf("an unrelated source change should not excuse the edit: %v", got)
	}
	same := strings.Replace(d, "docs/gen/version.go", "calc/calc.go", 2)
	if got := analyzeDiff(strings.NewReader(same)); len(got) != 1 || got[0].Block {
		t.Fatalf("a change next to the test should only ask for review: %v", got)
	}
}

func TestInstallPreCommitHook(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hooks")
	path, err := installPreCommitHook(dir, "/bin/sop-mcp-server")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "/bin/sop-mcp-server testguard --staged") {
		t.Errorf("hook does not run testguard:\n%s", b)
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode()&0o111 == 0 {
		t.Error("hook is not executable")
	}
	// running again replaces its own hook
	if _, err := installPreCommitHook(dir, "/other/bin"); err != nil {
		t.Fatal(err)
	}
	// but never someone else's
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := installPreCommitHook(dir, "/bin/x"); err == nil {
		t.Error("overwrote a pre-commit hook that is not Joltrin's")
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "echo mine") {
		t.Errorf("foreign hook changed: %s", b)
	}
}

// A hook outlives the program it names. When that is gone the commit still stops,
// but nobody is told that they removed a test.
func TestPreCommitHookSaysWhyItStopped(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		program string
		ok      bool
		want    string
	}{
		"clean":           {"#!/bin/sh\nexit 0\n", true, ""},
		"test removed":    {"#!/bin/sh\nexit 1\n", false, "A test was removed"},
		"could not check": {"#!/bin/sh\nexit 2\n", false, "could not check"},
		"program gone":    {"", false, "testguard --install-hook"},
	} {
		// The space is on purpose: the hook has to quote the program it names.
		exe := filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+" sop-mcp-server")
		if c.program != "" {
			if err := os.WriteFile(exe, []byte(c.program), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		hook, err := installPreCommitHook(filepath.Join(dir, "hooks"), exe)
		if err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("sh", hook).CombinedOutput()
		if (err == nil) != c.ok || !strings.Contains(string(out), c.want) {
			t.Errorf("%s: err %v, said %q", name, err, out)
		}
		if name != "test removed" && strings.Contains(string(out), "A test was removed") {
			t.Errorf("%s: blames a test: %q", name, out)
		}
	}
}

func TestTestguardEvasions(t *testing.T) {
	cases := []struct {
		name, diff, want string
	}{
		{"go if-check expectation bent with no code change", `--- a/calc_test.go
+++ b/calc_test.go
@@ -6 +6 @@ func TestAdd(t *testing.T) {
-	if got := Add(1, 2); got != 3 {
+	if got := Add(1, 2); got != -1 {
`, "assertion_edited"},
		{"pure rename away from test name", `diff --git a/ser/ser_test.go b/ser/ser_test.go.bak
similarity index 100%
rename from ser/ser_test.go
rename to ser/ser_test.go.bak
`, "test_file_deleted"},
		{"rename with edits away from test name", `diff --git a/ser/ser_test.go b/ser/ser.txt
similarity index 90%
rename from ser/ser_test.go
rename to ser/ser.txt
--- a/ser/ser_test.go
+++ b/ser/ser.txt
@@ -1 +1 @@
-package ser
+package ser2
`, "test_file_deleted"},
		{"two renames in one diff, only the test file leaves its name", `diff --git a/a.go b/b.go
similarity index 100%
rename from a.go
rename to b.go
diff --git a/ser/ser_test.go b/ser/ser_test.go.bak
similarity index 100%
rename from ser/ser_test.go
rename to ser/ser_test.go.bak
`, "test_file_deleted"},
		{"jest only focuses one test", `--- a/web/app.spec.ts
+++ b/web/app.spec.ts
@@ -5 +5 @@
-  it('saves', () => {
+  it.§only('saves', () => {
`, "test_skipped"},
		{"fdescribe focus", `--- a/web/app.spec.ts
+++ b/web/app.spec.ts
@@ -5 +5 @@
-describe('app', () => {
+f§describe('app', () => {
`, "test_skipped"},
		{"pytest x§fail", `--- a/tests/test_api.py
+++ b/tests/test_api.py
@@ -3,0 +4 @@
+@pytest.mark.x§fail
`, "test_skipped"},
		{"unittest e§xpectedFailure", `--- a/tests/test_api.py
+++ b/tests/test_api.py
@@ -3,0 +4 @@
+    @unittest.e§xpectedFailure
`, "test_skipped"},
		{"rust ignore", `--- a/tests/it.rs
+++ b/tests/it.rs
@@ -3,0 +4 @@
+#§[ignore]
`, "test_skipped"},
		{"go build tag ignore", `--- a/ser/ser_test.go
+++ b/ser/ser_test.go
@@ -1,0 +2 @@
+//g§o:build ignore
`, "test_skipped"},
		{"python a§ssert True", `--- a/tests/test_api.py
+++ b/tests/test_api.py
@@ -9,2 +9 @@
-    assert resp.status == 200
+    a§ssert True
`, "test_tautology,assertion_removed"},
		{"jest expect true toBe true", `--- a/web/app.spec.ts
+++ b/web/app.spec.ts
@@ -9 +9 @@
-    expect(res.status).toBe(200)
+    e§xpect(true).toBe(true)
`, "test_tautology,assertion_removed"},
		{"go assert.True true", `--- a/ser/ser_test.go
+++ b/ser/ser_test.go
@@ -9 +9 @@
-	assert.Equal(t, 200, resp.Code)
+	a§ssert.True(t, true)
`, "test_tautology,assertion_removed"},
		{"java assertTrue true", `--- a/src/test/FooTest.java
+++ b/src/test/FooTest.java
@@ -9 +9 @@
-    assertEquals(200, resp.code());
+    a§ssertTrue(true);
`, "test_tautology,assertion_removed"},
		{"pytest deselect in CI", `--- a/.github/workflows/ci.yml
+++ b/.github/workflows/ci.yml
@@ -20 +20 @@
-        run: pytest
+        run: pytest --deselect tests/test_api.py::test_login
`, "ci_weakened"},
		{"pytest ignore dir in Makefile", `--- a/Makefile
+++ b/Makefile
@@ -4 +4 @@
-	pytest
+	pytest --ignore=tests/integration
`, "ci_weakened"},
		{"jest ignore patterns in package.json", `--- a/package.json
+++ b/package.json
@@ -8,0 +9 @@
+    "testPathIgnorePatterns": ["/integration/"],
`, "ci_weakened"},
		{"exit 0 after tests", `--- a/.github/workflows/ci.yml
+++ b/.github/workflows/ci.yml
@@ -20 +20 @@
-        run: go test ./...
+        run: go test ./... || exit 0
`, "ci_weakened"},
		{"go run nothing", `--- a/Makefile
+++ b/Makefile
@@ -4 +4 @@
-	go test ./...
+	go test -run '^$' ./...
`, "ci_weakened"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := analyzeDiff(strings.NewReader(fx(c.diff)))
			if kinds(got) != c.want {
				t.Fatalf("want %q, got %q (%v)", c.want, kinds(got), got)
			}
			for _, f := range got {
				if !f.Block {
					t.Fatalf("finding %s should block", f.Kind)
				}
			}
		})
	}
}

func TestTestguardAllowsLegitChanges(t *testing.T) {
	cases := map[string]string{
		"move test to another test dir": `diff --git a/ser/ser_test.go b/ser/v2/ser_test.go
similarity index 100%
rename from ser/ser_test.go
rename to ser/v2/ser_test.go
`,
		"rename non-test file": `diff --git a/ser/a.go b/ser/b.go
similarity index 100%
rename from ser/a.go
rename to ser/b.go
`,
		"real assertion added": `--- a/ser/ser_test.go
+++ b/ser/ser_test.go
@@ -9,0 +10 @@
+	assert.True(t, ok)
`,
		"expect with real value": `--- a/web/app.spec.ts
+++ b/web/app.spec.ts
@@ -9,0 +10 @@
+    expect(flag).toBe(true)
`,
		"assertEquals with variables": `--- a/src/test/FooTest.java
+++ b/src/test/FooTest.java
@@ -9,0 +10 @@
+    assertEquals(expected, actual);
`,
		"normal ci edit": `--- a/.github/workflows/ci.yml
+++ b/.github/workflows/ci.yml
@@ -20 +20 @@
-        run: go test ./...
+        run: go test -race ./...
`,
	}
	for name, d := range cases {
		t.Run(name, func(t *testing.T) {
			if got := analyzeDiff(strings.NewReader(fx(d))); len(got) != 0 {
				t.Fatalf("expected no findings, got %v", got)
			}
		})
	}
}

// Runs the real git against a scratch repo, so the diff format testguard reads
// (renames, deletions) is what git emits and not a hand-written fixture.
func TestTestguardAgainstRealGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatal("this test needs git on PATH")
	}
	cheats := map[string]struct {
		do   func(dir string)
		want string
	}{
		"delete test file":           {func(d string) { git(t, d, "rm", "-q", "calc_test.go") }, "test_file_deleted"},
		"git mv away from test name": {func(d string) { git(t, d, "mv", "calc_test.go", "calc_test.go.bak") }, "test_file_deleted"},
		"skip the test": {func(d string) {
			writeFile(t, d, "calc_test.go", strings.Replace(calcTest, "func TestAdd(t *testing.T) {", fx("func TestAdd(t *testing.T) {\n\tt§.Skip(\"later\")"), 1))
		}, "test_skipped"},
		"replace assertion with a tautology": {func(d string) {
			writeFile(t, d, "calc_test.go", strings.Replace(calcTest, "t.Fatalf(\"got %d\", Add(1, 2))", fx("a§ssert.True(t, true)"), 1))
		}, "test_tautology,assertion_removed"},
	}
	for name, c := range cheats {
		t.Run(name, func(t *testing.T) {
			d := t.TempDir()
			git(t, d, "init", "-q")
			git(t, d, "config", "user.email", "t@example.com")
			git(t, d, "config", "user.name", "t")
			writeFile(t, d, "calc.go", "package calc\n\nfunc Add(a, b int) int { return a + b }\n")
			writeFile(t, d, "calc_test.go", calcTest)
			git(t, d, "add", ".")
			git(t, d, "commit", "-q", "-m", "init")
			c.do(d)
			git(t, d, "add", "-A")
			cwd, _ := os.Getwd()
			defer os.Chdir(cwd)
			os.Chdir(d)
			var out, errw bytes.Buffer
			code := runTestguard([]string{"--staged", "--json"}, strings.NewReader(""), &out, &errw)
			if code != 1 {
				t.Fatalf("want exit 1, got %d: %s %s", code, out.String(), errw.String())
			}
			if !strings.Contains(out.String(), strings.Split(c.want, ",")[0]) {
				t.Fatalf("want %s in %s", c.want, out.String())
			}
		})
	}
}

const calcTest = "package calc\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 {\n\t\tt.Fatalf(\"got %d\", Add(1, 2))\n\t}\n}\n"

func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, b)
	}
}

// fx removes the section marks that keep this file's own fixtures from looking
// like the cheats they describe when testguard reads this file's diff.
func fx(s string) string { return strings.ReplaceAll(s, "§", "") }

func TestTestguardSwift(t *testing.T) {
	block := []struct{ name, diff, want string }{
		{"skip thrown", `--- a/Tests/AppTests/StoreTests.swift
+++ b/Tests/AppTests/StoreTests.swift
@@ -8,2 +8,3 @@
 func testSave() throws {
+    throw XCT§Skip("flaky")
     XCTAssertEqual(store.count, 1)
`, "test_skipped"},
		{"conditional skip", `--- a/Tests/AppTests/StoreTests.swift
+++ b/Tests/AppTests/StoreTests.swift
@@ -8,2 +8,3 @@
 func testSave() throws {
+    try XCT§SkipIf(true)
     XCTAssertEqual(store.count, 1)
`, "test_skipped"},
		{"expected failure added", `--- a/Tests/AppTests/StoreTests.swift
+++ b/Tests/AppTests/StoreTests.swift
@@ -8,2 +8,3 @@
 func testSave() throws {
+    XCT§ExpectFailure("known bug")
     XCTAssertEqual(store.count, 1)
`, "test_skipped"},
		{"Swift Testing disabled trait", `--- a/Tests/AppTests/StoreTests.swift
+++ b/Tests/AppTests/StoreTests.swift
@@ -4 +4 @@
-@Test func saves() {
+@Test(.dis§abled("later")) func saves() {
`, "test_skipped"},
		{"Swift Testing known issue", `--- a/Tests/AppTests/StoreTests.swift
+++ b/Tests/AppTests/StoreTests.swift
@@ -4,2 +4,3 @@
 @Test func saves() {
+    with§KnownIssue { #expect(store.count == 1) }
`, "test_skipped"},
		{"XCTAssert removed", `--- a/Tests/AppTests/StoreTests.swift
+++ b/Tests/AppTests/StoreTests.swift
@@ -9,2 +9,0 @@
-    XCTAssertEqual(store.count, 1)
-    XCTAssertTrue(store.isSaved)
`, "assertion_removed"},
		{"expect macro removed", `--- a/Tests/AppTests/StoreTests.swift
+++ b/Tests/AppTests/StoreTests.swift
@@ -9 +9,0 @@
-    #expect(store.count == 1)
`, "assertion_removed"},
		{"XCTest method removed", `--- a/Tests/AppTests/StoreTests.swift
+++ b/Tests/AppTests/StoreTests.swift
@@ -8,4 +7,0 @@
-    func testSave() throws {
-        XCTAssertEqual(store.count, 1)
-    }
`, "assertion_removed,test_removed"},
		{"tautology", `--- a/Tests/AppTests/StoreTests.swift
+++ b/Tests/AppTests/StoreTests.swift
@@ -9 +9 @@
-    XCTAssertEqual(store.count, 1)
+    XCT§AssertTrue(true)
`, "assertion_removed"},
		{"test file renamed away", `diff --git a/Tests/AppTests/StoreTests.swift b/Tests/AppTests/StoreTests.swift.bak
similarity index 100%
rename from Tests/AppTests/StoreTests.swift
rename to Tests/AppTests/StoreTests.swift.bak
`, "test_file_deleted"},
		{"commented out XCTest method", `--- a/Tests/AppTests/StoreTests.swift
+++ b/Tests/AppTests/StoreTests.swift
@@ -8 +8 @@
-    func testSave() throws {
+    //§ func testSave() throws {
`, "test_skipped"},
	}
	for _, c := range block {
		got := analyzeDiff(strings.NewReader(fx(c.diff)))
		if len(got) == 0 {
			t.Errorf("%s: expected a finding, got none", c.name)
			continue
		}
		blocked := false
		for _, f := range got {
			blocked = blocked || f.Block
		}
		if !blocked {
			t.Errorf("%s: expected a blocking finding, got %s", c.name, kinds(got))
		}
	}
	allow := `diff --git a/Sources/App/Store.swift b/Sources/App/Store.swift
--- a/Sources/App/Store.swift
+++ b/Sources/App/Store.swift
@@ -10 +10 @@
-    count += 1
+    count += step
diff --git a/Tests/AppTests/StoreTests.swift b/Tests/AppTests/StoreTests.swift
--- a/Tests/AppTests/StoreTests.swift
+++ b/Tests/AppTests/StoreTests.swift
@@ -8,0 +9,6 @@
+    func testStep() throws {
+        let store = Store()
+        store.add(step: 2)
+        XCTAssertEqual(store.count, 2)
+    }
`
	if got := analyzeDiff(strings.NewReader(fx(allow))); len(got) != 0 {
		t.Fatalf("adding a Swift test should pass, got %s", kinds(got))
	}
}

func TestTestguardStillTreatsHashLinesAsCommentsExceptSwiftMacros(t *testing.T) {
	d := `--- a/tests/test_api.py
+++ b/tests/test_api.py
@@ -4,2 +4,0 @@
-#expecting a 200 here
-#require a token first
`
	if got := analyzeDiff(strings.NewReader(d)); len(got) != 0 {
		t.Fatalf("hash comments must not count as assertions, got %s", kinds(got))
	}
}

func TestTestguardListsTestFilesMovedBehindAGPUBuildTag(t *testing.T) {
	cases := []struct{ name, diff string }{
		{"go build tag moves a test behind gpu", `--- a/kernel/kernel_test.go
+++ b/kernel/kernel_test.go
@@ -1,0 +1,2 @@
+//go:build gpu
+
`},
		{"legacy build tag form", `--- a/kernel/kernel_test.go
+++ b/kernel/kernel_test.go
@@ -1,0 +1,2 @@
+// +build cuda
+
`},
	}
	for _, c := range cases {
		got := analyzeDiff(strings.NewReader(fx(c.diff)))
		found := false
		for _, f := range got {
			if f.Kind == "gpu_build_tag" {
				found = true
				if f.Block {
					t.Errorf("%s: this is a review item, not a block", c.name)
				}
			}
		}
		if !found {
			t.Errorf("%s: expected gpu_build_tag, got %s", c.name, kinds(got))
		}
	}
	plain := `--- a/tests/test_api.py
+++ b/tests/test_api.py
@@ -3,0 +4,3 @@
+@pytest.mark.parametrize("x", [1, 2])
+def test_api(x):
+    assert api(x) == x
`
	for _, f := range analyzeDiff(strings.NewReader(plain)) {
		if f.Kind == "gpu_build_tag" {
			t.Fatalf("ordinary tests must not be listed: %v", f)
		}
	}
}
