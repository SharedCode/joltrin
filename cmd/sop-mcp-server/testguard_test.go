package main

import (
	"bytes"
	"os"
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
