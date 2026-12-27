package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// noRepoHook stands in for the git hook step, so tests never write a hook into
// the repository they run in.
func noRepoHook(string) (string, error) { return "", errors.New("not a git repository") }

type recorder struct {
	mu    sync.Mutex
	have  map[string]bool // CLIs that "exist"
	calls [][]string
	fail  map[string]error
	// removeFails makes every "mcp remove" fail, as it does when nothing is
	// registered yet.
	removeFails bool
	// barrier, when set, makes each add wait until that many adds are in flight
	// at once, so a serial run times out.
	barrier  int
	inFlight int
	cond     *sync.Cond
}

func (r *recorder) lookPath(name string) (string, error) {
	if r.have[name] {
		return "/usr/bin/" + name, nil
	}
	return "", errors.New("not found")
}

func (r *recorder) run(name string, args ...string) error {
	r.mu.Lock()
	r.calls = append(r.calls, append([]string{name}, args...))
	r.mu.Unlock()
	if len(args) > 1 && args[1] == "remove" {
		if r.removeFails {
			return errors.New("no such server")
		}
		return nil
	}
	if r.barrier > 0 {
		r.mu.Lock()
		if r.cond == nil {
			r.cond = sync.NewCond(&r.mu)
		}
		r.inFlight++
		r.cond.Broadcast()
		deadline := time.AfterFunc(2*time.Second, func() { r.mu.Lock(); r.barrier = -1; r.cond.Broadcast(); r.mu.Unlock() })
		for r.inFlight < r.barrier && r.barrier > 0 {
			r.cond.Wait()
		}
		timedOut := r.barrier < 0
		r.mu.Unlock()
		deadline.Stop()
		if timedOut {
			return errors.New("the registrations ran one after another")
		}
	}
	return r.fail[name]
}

func setup(t *testing.T, exe string, rec *recorder, args ...string) (code int, out, errw string) {
	t.Helper()
	var o, e bytes.Buffer
	code = runSetupWith(noRepoHook, args, &o, &e, exe, rec.lookPath, rec.run)
	return code, o.String(), e.String()
}

func TestSetupPrintsFullPathCommandsForEachAgent(t *testing.T) {
	code, out, _ := setup(t, "/Users/me/go/bin/sop-mcp-server", &recorder{})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{
		"claude mcp add --scope user joltrin -- /Users/me/go/bin/sop-mcp-server",
		"codex mcp add joltrin -- /Users/me/go/bin/sop-mcp-server",
		"gemini mcp add --scope user joltrin /Users/me/go/bin/sop-mcp-server",
		"turn the guards on: /Users/me/go/bin/sop-mcp-server setup\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestSetupQuotesAPathWithSpaces(t *testing.T) {
	_, out, _ := setup(t, "/Users/Jane Doe/go/bin/sop-mcp-server", &recorder{})
	if !strings.Contains(out, "-- "+shellQuote("/Users/Jane Doe/go/bin/sop-mcp-server")) {
		t.Errorf("a path with a space must be quoted:\n%s", out)
	}
}

func TestQuotesWorkInTheShellOfTheMachine(t *testing.T) {
	for _, c := range []struct{ goos, in, want string }{
		{"darwin", "/usr/bin/x", "/usr/bin/x"},
		{"darwin", "/Users/Jane Doe/x", "'/Users/Jane Doe/x'"},
		{"linux", "it's", `'it'\''s'`},
		{"linux", "", "''"},
		{"windows", `C:/bin/x.exe`, `C:/bin/x.exe`},
		{"windows", `C:\Users\Jane Doe\x.exe`, `"C:\Users\Jane Doe\x.exe"`},
		{"windows", `C:\Users\RUNNER~1\x.json`, `C:\Users\RUNNER~1\x.json`},
		{"windows", `C:\Jane Doe\`, `"C:\Jane Doe\\"`},
		{"windows", `\\server\my share\\`, `"\\server\my share\\\\"`},
		{"windows", `C:\x\`, `C:\x\`},
		{"sh", `C:\x\y.exe`, `'C:\x\y.exe'`},
		// Double quotes would let a shell run or expand these.
		{"windows", "$(calc)", "'$(calc)'"},
		{"windows", "a`calc`", "'a`calc`'"},
		{"windows", `a" & calc`, `'a" & calc'`},
	} {
		if got := quoteFor(c.goos, c.in); got != c.want {
			t.Errorf("%s: %q quoted as %s, want %s", c.goos, c.in, got, c.want)
		}
	}
}

func TestSetupLessonsSetsTheMemoryFolderWhereTheAgentSupportsIt(t *testing.T) {
	_, out, _ := setup(t, "/bin/sop-mcp-server", &recorder{}, "--lessons", "/home/me/.joltrin")
	lessons := lessonsArg(t)
	for _, want := range []string{
		"claude mcp add --scope user joltrin -e " + lessons + " -- /bin/sop-mcp-server",
		"codex mcp add joltrin --env " + lessons + " -- /bin/sop-mcp-server",
		"gemini mcp add --scope user joltrin /bin/sop-mcp-server",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "gemini mcp add --scope user joltrin -e") {
		t.Error("the Gemini command must not carry -e, which swallows the arguments after it")
	}
}

func TestSetupApplyRegistersOnlyTheAgentsFound(t *testing.T) {
	rec := &recorder{have: map[string]bool{"claude": true}}
	code, out, _ := setup(t, "/bin/sop-mcp-server", rec, "--apply")
	if code != 0 {
		t.Fatalf("exit %d, output:\n%s", code, out)
	}
	if len(rec.calls) != 2 || rec.calls[0][0] != "claude" || rec.calls[1][0] != "claude" {
		t.Fatalf("want a remove then an add, both to claude, got %v", rec.calls)
	}
	remove := []string{"claude", "mcp", "remove", "--scope", "user", "joltrin"}
	if strings.Join(rec.calls[0], " ") != strings.Join(remove, " ") {
		t.Errorf("first call = %v, want %v", rec.calls[0], remove)
	}
	want := []string{"claude", "mcp", "add", "--scope", "user", "joltrin", "--", "/bin/sop-mcp-server"}
	if strings.Join(rec.calls[1], " ") != strings.Join(want, " ") {
		t.Errorf("second call = %v, want %v", rec.calls[1], want)
	}
	if !strings.Contains(out, "registered") || !strings.Contains(out, "codex is not installed here, skipped") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestSetupApplyReportsAFailureAndExitsNonZero(t *testing.T) {
	rec := &recorder{have: map[string]bool{"claude": true, "codex": true}, fail: map[string]error{"claude": errors.New("boom")}}
	code, out, _ := setup(t, "/bin/sop-mcp-server", rec, "--apply")
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if !strings.Contains(out, "failed: boom") {
		t.Errorf("the failure should be shown:\n%s", out)
	}
	if len(rec.calls) != 3 { // claude remove and add, then codex add
		t.Errorf("a failure must not stop the other agents, calls = %v", rec.calls)
	}
}

func TestSetupApplyWithNoAgentCLIExitsNonZero(t *testing.T) {
	code, out, _ := setup(t, "/bin/sop-mcp-server", &recorder{}, "--apply")
	if code != 1 || !strings.Contains(out, "No agent CLI found") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}

func TestSetupRefusesATemporaryGoRunBinary(t *testing.T) {
	rec := &recorder{have: map[string]bool{"claude": true}}
	code, _, errw := setup(t, "/var/folders/ab/T/go-build123/b001/exe/sop-mcp-server", rec, "--apply")
	if code != 1 || len(rec.calls) != 0 {
		t.Errorf("exit %d, calls %v: a go run binary must not be registered", code, rec.calls)
	}
	if !strings.Contains(errw, "go install") {
		t.Errorf("the message should say how to install it:\n%s", errw)
	}
}

func TestSetupUnknownFlagIsAUsageError(t *testing.T) {
	code, _, _ := setup(t, "/bin/sop-mcp-server", &recorder{}, "--nope")
	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

func TestSetupRunbooksSetsTheEnvironmentWithAnAbsolutePath(t *testing.T) {
	// On Windows an absolute-looking path like /home/me gains a drive letter,
	// so the expected value goes through filepath.Abs like the code does.
	// The file has to load, so it is a real one, with a space in its name.
	dir := t.TempDir()
	path := filepath.Join(dir, "my runbooks.json")
	if err := os.WriteFile(path, []byte(goodRunbook), 0o600); err != nil {
		t.Fatal(err)
	}
	path, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	runbooks, lessons := shellQuote("SOP_RUNBOOKS="+path), lessonsArg(t)
	_, out, _ := setup(t, "/bin/sop-mcp-server", &recorder{}, "--runbooks", path, "--lessons", "/home/me/.joltrin")
	for _, want := range []string{
		"claude mcp add --scope user joltrin -e " + lessons + " -e " + runbooks + " -- /bin/sop-mcp-server",
		"codex mcp add joltrin --env " + lessons + " --env " + runbooks + " -- /bin/sop-mcp-server",
		"gemini mcp add --scope user joltrin /bin/sop-mcp-server",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestSetupRunbooksRelativePathBecomesAbsolute(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "runbooks.json"), []byte(goodRunbook), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	abs, err := filepath.Abs("runbooks.json")
	if err != nil {
		t.Fatal(err)
	}
	_, out, _ := setup(t, "/bin/sop-mcp-server", &recorder{}, "--runbooks", "runbooks.json")
	if strings.Contains(out, "SOP_RUNBOOKS=runbooks.json") || !strings.Contains(out, shellQuote("SOP_RUNBOOKS="+abs)) {
		t.Errorf("an agent starts the server from any folder, so the path must be absolute:\n%s", out)
	}
}

// scripts/install.sh builds the asset name and the checksum file name by hand.
// If the release workflow stops publishing those names, the one-line install
// breaks for everyone, so the two are checked against each other here.
func TestInstallScriptMatchesTheReleaseAssets(t *testing.T) {
	script := readRepoFile(t, "scripts/install.sh")
	workflow := readRepoFile(t, ".github/workflows/release-mcp-binaries.yml")
	for _, want := range []string{`name=sop-mcp-server-$os-$arch`, `sop-mcp-server-SHA256SUMS`} {
		if !strings.Contains(script, want) {
			t.Errorf("install.sh no longer contains %q", want)
		}
	}
	for _, want := range []string{`sop-mcp-server-${os}-${arch}`, `sop-mcp-server-SHA256SUMS`} {
		if !strings.Contains(workflow, want) {
			t.Errorf("release-mcp-binaries.yml no longer publishes %q", want)
		}
	}
	// The installer's optional provenance check only works if the workflow signs
	// the same files the installer downloads.
	if !strings.Contains(script, "gh attestation verify") {
		t.Error("install.sh no longer verifies provenance")
	}
	if !strings.Contains(workflow, "attest-build-provenance") || !strings.Contains(workflow, "dist/sop-mcp-server-*") {
		t.Error("release-mcp-binaries.yml no longer attests the binaries install.sh verifies")
	}
	ps := readRepoFile(t, "scripts/install.ps1")
	for _, want := range []string{`sop-mcp-server-windows-$arch.exe`, `sop-mcp-server-SHA256SUMS`, "gh attestation verify"} {
		if !strings.Contains(ps, want) {
			t.Errorf("install.ps1 no longer contains %q", want)
		}
	}
	for _, platform := range []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64", "windows/arm64"} {
		if !strings.Contains(workflow, platform) {
			t.Errorf("release-mcp-binaries.yml no longer builds %q, which install.sh downloads", platform)
		}
	}
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSetupApplyCanBeRunAgain(t *testing.T) {
	// Nothing is registered yet, so the remove fails. That must not matter.
	rec := &recorder{have: map[string]bool{"claude": true}, removeFails: true}
	code, out, _ := setup(t, "/bin/sop-mcp-server", rec, "--apply")
	if code != 0 || !strings.Contains(out, "registered") {
		t.Fatalf("exit %d, output:\n%s", code, out)
	}
}

func TestSetupApplyRegistersAgentsAtTheSameTime(t *testing.T) {
	rec := &recorder{have: map[string]bool{"claude": true, "codex": true, "gemini": true}, barrier: 3}
	code, out, _ := setup(t, "/bin/sop-mcp-server", rec, "--apply")
	if code != 0 {
		t.Fatalf("exit %d, output:\n%s", code, out)
	}
	// The report keeps a fixed order however the registrations finish.
	c, x, g := strings.Index(out, "Claude Code"), strings.Index(out, "Codex"), strings.Index(out, "Gemini CLI")
	if !(c >= 0 && c < x && x < g) {
		t.Errorf("the report is out of order:\n%s", out)
	}
}

func TestInstallVSCodeConfigKeepsOtherServers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".vscode", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"servers":{"other":{"type":"stdio","command":"x"}},"inputs":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // a second run replaces the entry, not duplicates it
		if _, err := installVSCodeConfig(dir, "/bin/sop-mcp-server", []string{"SOP_LESSONS_DIR=/tmp/l"}); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(path)
	got := string(b)
	for _, want := range []string{`"other"`, `"inputs"`, `"joltrin"`, `"command": "/bin/sop-mcp-server"`, `"SOP_LESSONS_DIR": "/tmp/l"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	if strings.Count(got, `"joltrin"`) != 1 {
		t.Errorf("joltrin entry duplicated:\n%s", got)
	}
}

func TestInstallVSCodeConfigLeavesCommentedFileAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".vscode", "mcp.json")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	orig := "// my servers\n{\"servers\":{}}\n"
	_ = os.WriteFile(path, []byte(orig), 0o644)
	if _, err := installVSCodeConfig(dir, "/bin/x", nil); err == nil {
		t.Fatal("expected an error for a file with comments")
	}
	if b, _ := os.ReadFile(path); string(b) != orig {
		t.Errorf("file was changed: %q", b)
	}
}

func TestInstallCursorConfigUsesMcpServersKey(t *testing.T) {
	dir := t.TempDir()
	path, err := installCursorConfig(dir, "/bin/sop-mcp-server", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	got := string(b)
	if !strings.HasSuffix(path, filepath.Join(".cursor", "mcp.json")) || !strings.Contains(got, `"mcpServers"`) ||
		!strings.Contains(got, `"command": "/bin/sop-mcp-server"`) || strings.Contains(got, `"type"`) {
		t.Errorf("%s:\n%s", path, got)
	}
}

func TestSetupVSCodeUserCallsAddMCP(t *testing.T) {
	var gotName string
	var gotArgs []string
	look := func(string) (string, error) { return "/usr/local/bin/code", nil }
	run := func(name string, args ...string) error { gotName, gotArgs = name, args; return nil }
	var out, errw bytes.Buffer
	if code := runSetup([]string{"--vscode-user"}, &out, &errw, "/bin/sop-mcp-server", look, run); code != 0 {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if gotName != "code" || len(gotArgs) != 2 || gotArgs[0] != "--add-mcp" {
		t.Fatalf("ran %s %v", gotName, gotArgs)
	}
	var def map[string]any
	if err := json.Unmarshal([]byte(gotArgs[1]), &def); err != nil || def["name"] != "joltrin" || def["command"] != "/bin/sop-mcp-server" {
		t.Fatalf("bad definition %q (%v)", gotArgs[1], err)
	}
}

func TestSetupVSCodeUserRefusesControlCharacters(t *testing.T) {
	rec := &recorder{have: map[string]bool{"code": true}}
	code, _, errw := setup(t, "/bin/sop-mcp-server", rec, "--vscode-user", "--lessons", "/tmp/a\nb")
	if code == 0 || !strings.Contains(errw, "control character") {
		t.Fatalf("exit %d, stderr %q", code, errw)
	}
	for _, c := range rec.calls {
		if c[0] == "code" {
			t.Fatalf("code was called: %v", c)
		}
	}
}
func TestSetupApplyAlsoRegistersVSCodeAndCursor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.MkdirAll(filepath.Join(home, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := &recorder{have: map[string]bool{"code": true}}
	code, out, _ := setup(t, "/bin/sop-mcp-server", rec, "--apply", "--no-hook")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	var addMCP bool
	for _, c := range rec.calls {
		if c[0] == "code" && len(c) == 3 && c[1] == "--add-mcp" && strings.Contains(c[2], `"command":"/bin/sop-mcp-server"`) {
			addMCP = true
		}
	}
	if !addMCP {
		t.Errorf("code --add-mcp was not called: %v", rec.calls)
	}
	b, err := os.ReadFile(filepath.Join(home, ".cursor", "mcp.json"))
	if err != nil || !strings.Contains(string(b), `"mcpServers"`) {
		t.Errorf("cursor config: %v %s", err, b)
	}
	for _, want := range []string{"VS Code", "Cursor"} {
		if !strings.Contains(out, "  "+want) || !strings.Contains(out, "registered in") {
			t.Errorf("output does not report %s as registered:\n%s", want, out)
		}
	}
}

func TestSetupApplySkipsVSCodeAndCursorWhenAbsent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	rec := &recorder{have: map[string]bool{"claude": true}}
	code, out, _ := setup(t, "/bin/sop-mcp-server", rec, "--apply", "--no-hook")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "code is not installed here, skipped") || !strings.Contains(out, "cursor is not installed here, skipped") {
		t.Errorf("expected both skipped:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".cursor")); err == nil {
		t.Error("created a Cursor folder when Cursor is not installed")
	}
}

func TestSetupApplyTurnsGuardsOn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var hooked string
	rec := &recorder{have: map[string]bool{"claude": true, "cursor-agent": true}}
	var o, e bytes.Buffer
	code := runSetupWith(func(exe string) (string, error) { hooked = exe; return ".git/hooks/pre-commit", nil },
		[]string{"--apply"}, &o, &e, "/bin/sop-mcp-server", rec.lookPath, rec.run)
	out := o.String()
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if hooked != "/bin/sop-mcp-server" {
		t.Errorf("git hook not installed, got %q", hooked)
	}
	for _, want := range []string{"testguard when it finishes", "testguard runs on every commit in this repo", "Cursor       Joltrin approved"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	enabled := false
	for _, c := range rec.calls {
		if strings.Join(c, " ") == "cursor-agent mcp enable joltrin" {
			enabled = true
		}
	}
	if !enabled {
		t.Errorf("cursor-agent mcp enable joltrin was not run: %v", rec.calls)
	}
}

func TestSetupHelpShowsAvailableOptionsWithoutRegistering(t *testing.T) {
	rec := &recorder{}
	code, out, errw := setup(t, "/bin/sop-mcp-server", rec, "-h")
	if code != 0 || len(rec.calls) != 0 || !strings.Contains(errw, "-apply") {
		t.Fatalf("exit %d, calls %v:\n%s%s", code, rec.calls, out, errw)
	}
}

func TestSetupApplyOutsideARepoSaysHowToAddTheGitCheck(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	rec := &recorder{have: map[string]bool{"codex": true}}
	code, out, _ := setup(t, "/bin/sop-mcp-server", rec, "--apply")
	if code != 0 || !strings.Contains(out, "testguard --install-hook") {
		t.Fatalf("exit %d, want the install-hook hint:\n%s", code, out)
	}
}

func TestSetupPrintChangesNothing(t *testing.T) {
	rec := &recorder{have: map[string]bool{"claude": true}}
	code, out, _ := setup(t, "/bin/sop-mcp-server", rec, "--apply", "--print")
	if code != 0 || len(rec.calls) != 0 || !strings.Contains(out, "claude mcp add") {
		t.Fatalf("exit %d, calls %v:\n%s", code, rec.calls, out)
	}
}

func TestSetupApplyRegistersAntigravityOnlyWhereItsFolderExists(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"mcpServers":{"other":{"command":"/bin/other"}}}`
	if err := os.WriteFile(filepath.Join(dir, "mcp_config.json"), []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := &recorder{have: map[string]bool{"claude": true}}
	code, out, _ := setup(t, "/bin/sop-mcp-server", rec, "--apply", "--no-hook")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "mcp_config.json"))
	if err != nil || !strings.Contains(string(b), `"joltrin"`) || !strings.Contains(string(b), `"other"`) {
		t.Errorf("config should hold joltrin and keep the other server: %v %s", err, b)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "antigravity")); err == nil {
		t.Error("created an antigravity folder that was not there")
	}
	if !strings.Contains(out, "Antigravity") || !strings.Contains(out, "registered in") {
		t.Errorf("output does not report Antigravity:\n%s", out)
	}
}

func TestSetupApplyDoesNotWaitForeverOnAHungAgentCLI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	bin := t.TempDir()
	name, script := "claude", "#!/bin/sh\nsleep 30\n"
	if runtime.GOOS == "windows" {
		name, script = "claude.bat", "@echo off\r\nping -n 30 127.0.0.1 >nul\r\n"
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	old := setupCommandTimeout
	setupCommandTimeout = 300 * time.Millisecond
	defer func() { setupCommandTimeout = old }()
	start := time.Now()
	err := runAgentCLI("claude", "mcp", "add")
	if time.Since(start) > 10*time.Second {
		t.Fatalf("waited %s on a hung CLI", time.Since(start))
	}
	if err == nil || !strings.Contains(err.Error(), "did not finish") {
		t.Errorf("want an error that says claude did not finish, got %v", err)
	}
}

func TestSetupNextStepsRunWithoutTheBinaryOnPath(t *testing.T) {
	const exe = "/opt/joltrin/sop-mcp-server"
	for _, c := range []struct {
		have map[string]bool
		want string
	}{
		{nil, exe + " setup --apply"},
		{map[string]bool{"claude": true}, exe + " status"},
	} {
		_, out, _ := setup(t, exe, &recorder{have: c.have}, "--apply")
		if !strings.Contains(out, c.want) {
			t.Errorf("next step must use the installed path, want %q:\n%s", c.want, out)
		}
	}
}

// The line has to come from the user, so setup prints it and changes no file of
// theirs. It is only true when a command is refused.
func TestSetupPrintsTheLineForTheAgentsFileWhenItRefuses(t *testing.T) {
	for _, c := range []struct {
		agent string
		args  []string
		want  bool
	}{
		{"claude", nil, true},
		{"codex", nil, true},
		{"gemini", nil, true},
		{"claude", []string{"--observe"}, false},
		{"claude", []string{"--warn"}, false},
		{"claude", []string{"--no-hook"}, false},
		{"claude codex", nil, true},
		{"cursor", nil, false},
	} {
		t.Setenv("HOME", t.TempDir())
		have := map[string]bool{}
		for _, a := range strings.Fields(c.agent) {
			have[a] = true
		}
		_, out, _ := setup(t, "/bin/sop-mcp-server", &recorder{have: have}, append([]string{"--apply"}, c.args...)...)
		if got := strings.Contains(out, agentRule); got != c.want {
			t.Errorf("%s %v: line printed = %v, want %v:\n%s", c.agent, c.args, got, c.want, out)
		}
	}
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), agentRule) {
		t.Error("the README shows another line than setup")
	}
}

// lessonsArg is how setup prints /home/me/.joltrin: Windows adds a drive.
func lessonsArg(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs("/home/me/.joltrin")
	if err != nil {
		t.Fatal(err)
	}
	return "SOP_LESSONS_DIR=" + dir
}

// Git runs hooks with sh on every system, so a Windows path must reach the
// program unchanged, in the hook we write and in the line we ask people to add.
func TestGitHookQuotesAWindowsPathForSh(t *testing.T) {
	const exe, want = `C:\Users\Jane Doe\x.exe`, `'C:\Users\Jane Doe\x.exe' testguard --staged`
	dir := t.TempDir()
	path, err := installPreCommitHook(dir, exe)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), want) {
		t.Errorf("hook is missing %s:\n%s", want, b)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := installPreCommitHook(dir, exe); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("the line to add by hand is missing %s: %v", want, err)
	}
	if _, err := installPreCommitHook(dir, `C:\x\y.exe`); err == nil || !strings.Contains(err.Error(), `'C:\x\y.exe' testguard`) {
		t.Errorf("sh would drop these backslashes: %v", err)
	}
}

func TestClaudeHookCommand(t *testing.T) {
	for _, c := range []struct{ goos, exe, want string }{
		{"darwin", "/usr/local/bin/sop-mcp-server", "/usr/local/bin/sop-mcp-server hook --enforce --rules '/a b.json'"},
		{"windows", `C:\Users\me\sop-mcp-server.exe`, "C:/Users/me/sop-mcp-server.exe hook --enforce --rules '/a b.json'"},
		{"windows", `C:\Users\Jane Doe\sop-mcp-server.exe`, "'C:/Users/Jane Doe/sop-mcp-server.exe' hook --enforce --rules '/a b.json'"},
	} {
		if got := claudeHookCommand(c.goos, c.exe, []string{"--enforce", "--rules", "/a b.json"}); got != c.want {
			t.Errorf("%s: got %s, want %s", c.goos, got, c.want)
		}
	}
}

func TestSetupApplyRegistersCopilotAndKeepsItsOtherServers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	rec := &recorder{have: map[string]bool{"claude": true}}
	if _, out, _ := setup(t, "/bin/sop-mcp-server", rec, "--apply", "--no-hook"); !strings.Contains(out, "copilot is not installed here, skipped") {
		t.Errorf("want Copilot skipped:\n%s", out)
	}
	dir := filepath.Join(home, ".copilot")
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("created a Copilot folder when Copilot is not installed")
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "mcp-config.json")
	if err := os.WriteFile(file, []byte(`{"mcpServers":{"other":{"type":"http","url":"https://example.com"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Twice, because copilot mcp add refuses a name it already has.
	for range 2 {
		if code, out, _ := setup(t, "/bin/sop-mcp-server", &recorder{}, "--apply", "--no-hook"); code != 0 || !strings.Contains(out, "registered in "+file) {
			t.Fatalf("exit %d\n%s", code, out)
		}
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		MCPServers map[string]struct {
			Type    string
			Command string
			Tools   []string
			URL     string
		}
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	j := got.MCPServers["joltrin"]
	if j.Type != "local" || j.Command != "/bin/sop-mcp-server" || len(j.Tools) != 1 || j.Tools[0] != "*" {
		t.Errorf("not the entry copilot mcp add writes: %s", b)
	}
	if got.MCPServers["other"].URL != "https://example.com" {
		t.Errorf("the other server was changed: %s", b)
	}
}

func TestSetupApplyRegistersClaudeDesktopUnlessItHasTheBundle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if _, out, _ := setup(t, "/bin/sop-mcp-server", &recorder{}, "--apply", "--no-hook"); !strings.Contains(out, "Claude Desktop is not installed here, skipped") {
		t.Errorf("want Claude Desktop skipped:\n%s", out)
	}
	dir := claudeDesktopDir(runtime.GOOS, home)
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("created a Claude folder when Claude Desktop is not installed")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "claude_desktop_config.json")
	const before = `{"mcpServers":{"other":{"command":"/bin/other"}},"scale":2}`
	if err := os.WriteFile(file, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}

	bundle := filepath.Join(dir, "Claude Extensions", "local.mcpb.joltrin.joltrin")
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		t.Fatal(err)
	}
	code, out, _ := setup(t, "/bin/sop-mcp-server", &recorder{}, "--apply", "--no-hook")
	if b, _ := os.ReadFile(file); code != 0 || string(b) != before || !strings.Contains(out, "has the Joltrin bundle already") {
		t.Errorf("exit %d, config %s\n%s", code, b, out)
	}

	if err := os.RemoveAll(bundle); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := setup(t, "/bin/sop-mcp-server", &recorder{}, "--apply", "--no-hook"); code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	var got struct {
		MCPServers map[string]struct{ Command string }
		Scale      int
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.MCPServers["joltrin"].Command != "/bin/sop-mcp-server" || got.MCPServers["other"].Command != "/bin/other" || got.Scale != 2 {
		t.Errorf("want joltrin added and the rest kept: %s", b)
	}
}

// The next step a command prints has to run when it is pasted. The installer
// does not change PATH, so the bare name is only right when it leads here.
func TestOwnCommandCanBePasted(t *testing.T) {
	name := "sop-mcp-server"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dir := filepath.Join(t.TempDir(), "with space")
	other := t.TempDir()
	exe := filepath.Join(dir, name)
	for _, f := range []string{exe, filepath.Join(other, name)} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ what, path, exe, want string }{
		{"not on PATH", t.TempDir(), exe, shellQuote(exe)},
		{"another one is on PATH", other, exe, shellQuote(exe)},
		{"on PATH", dir, exe, "sop-mcp-server"},
		{"go run", t.TempDir(), "/tmp/go-build1/b001/exe/sop-mcp-server", "sop-mcp-server"},
	} {
		t.Setenv("PATH", c.path)
		if got := ownCommandFor(c.exe, "sop-mcp-server"); got != c.want {
			t.Errorf("%s: got %s, want %s", c.what, got, c.want)
		}
	}
}
