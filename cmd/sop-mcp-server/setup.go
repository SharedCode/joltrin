package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
)

// setup registers this binary with an agent. It uses the binary's own full
// path, so it keeps working when Go's bin folder is not on the PATH the agent
// starts with, which is the usual reason a bare "sop-mcp-server" fails to
// launch with "Executable not found".

type agentCLI struct {
	name string // shown to the user
	cli  string // the command that registers a server
	// args builds the registration command. env is a list of KEY=VALUE pairs for
	// the server and may be empty.
	args func(exe string, env []string) []string
	// remove, if set, is the command that drops an existing registration. It
	// runs first and its failure is ignored, because the first run has nothing
	// to remove. Without it, running setup again fails on a CLI that refuses to
	// add a server that already exists.
	remove []string
}

var agentCLIs = []agentCLI{
	{"Claude Code", "claude", func(exe string, env []string) []string {
		a := []string{"mcp", "add", "--scope", "user", "joltrin"}
		for _, kv := range env {
			a = append(a, "-e", kv)
		}
		return append(a, "--", exe)
	}, []string{"mcp", "remove", "--scope", "user", "joltrin"}},
	{"Codex", "codex", func(exe string, env []string) []string {
		a := []string{"mcp", "add", "joltrin"}
		for _, kv := range env {
			a = append(a, "--env", kv)
		}
		return append(a, "--", exe)
	}, nil},
	// The Gemini CLI takes its environment as a repeated option that can swallow
	// the arguments after it, so the server's settings go in its settings file.
	{"Gemini CLI", "gemini", func(exe string, _ []string) []string {
		return []string{"mcp", "add", "--scope", "user", "joltrin", exe}
	}, nil},
}

// runAgentCLI runs one agent CLI for setup and returns its output with any error.
func runAgentCLI(name string, args ...string) error {
	switch name {
	case "claude", "codex", "gemini", "cursor-agent", "code":
	default:
		return fmt.Errorf("unsupported setup command %q", name)
	}
	// An agent CLI that waits for a login or a prompt would hold setup
	// forever, so each call gets a limit.
	ctx, cancel := context.WithTimeout(context.Background(), setupCommandTimeout)
	defer cancel()
	path, err := findAgentCLI(name)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = 2 * time.Second // a child that keeps the output pipe open must not hold setup
	b, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("%s did not finish in %s, so setup stopped waiting. Run it yourself: %s", name, setupCommandTimeout, commandLine(name, args))
	}
	if err != nil {
		if msg := strings.TrimSpace(string(b)); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
	}
	return err
}

// chatGPTApp is where the ChatGPT desktop app for Mac is installed. It carries
// its own codex and reads the same ~/.codex/config.toml, so someone with only
// the app can still be registered.
// https://developers.openai.com/codex/mcp
var chatGPTApp = "/Applications/ChatGPT.app"

// agentRule goes in the user's own CLAUDE.md or AGENTS.md. It has to come from
// them: an agent is right not to take orders from the output of a command, and
// that is how the text of a block can look to it.
const agentRule = "Joltrin checks risky commands here. When it blocks one, run the steps it names, then run the command again. If a step needs a person, stop and ask."

// findAgentCLI finds an agent CLI on the PATH, and falls back to the codex
// inside the ChatGPT app.
func findAgentCLI(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil && name == "codex" {
		if inApp, aerr := exec.LookPath(filepath.Join(chatGPTApp, "Contents", "Resources", "codex-cli", "bin", "codex")); aerr == nil {
			return inApp, nil
		}
	}
	return path, err
}

// setupCommandTimeout is how long setup waits for each agent CLI.
var setupCommandTimeout = 60 * time.Second

// shellQuote quotes an argument for the shell of this machine.
func shellQuote(s string) string { return quoteFor(runtime.GOOS, s) }

// quoteFor leaves a plain path alone and quotes anything else. On Windows a
// plain path has backslashes: PowerShell does not run a quoted path, and Command
// Prompt does not read single quotes, so a path with a space gets double ones.
// Text a shell would expand, or that would end the double quotes, keeps the
// single ones.
func quoteFor(goos, s string) string {
	plain := "_/.:=@%+-"
	if goos == "windows" {
		plain += `\~`
	}
	safe := s != ""
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(plain, r)) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	if goos == "windows" && s != "" && !strings.ContainsAny(s, "\"$`!\r\n") {
		// The last quote has to close the argument. Windows reads \\" as one
		// backslash and a closing quote, and \" as a quote inside the text, so
		// the backslashes at the end are doubled: C:\Jane Doe\ is written
		// "C:\Jane Doe\\" and arrives as C:\Jane Doe\.
		// https://learn.microsoft.com/en-us/cpp/c-language/parsing-c-command-line-arguments
		// TestPrintedCommandRunsInWindowsShells checks it in both shells.
		end := s[len(strings.TrimRight(s, `\`)):]
		return `"` + s + end + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ownCommand is how to type this program in the next step a command prints. The
// installer does not touch PATH, so the bare name is right only when it leads
// here. A go run binary is gone afterwards and keeps the name.
func ownCommand() string {
	const name = "sop-mcp-server"
	exe, err := os.Executable()
	if err != nil {
		return name
	}
	return ownCommandFor(exe, name)
}

func ownCommandFor(exe, name string) string {
	if strings.Contains(filepath.ToSlash(exe), "/go-build") {
		return name
	}
	if onPath, err := exec.LookPath(name); err == nil {
		a, aerr := os.Stat(onPath)
		b, berr := os.Stat(exe)
		if aerr == nil && berr == nil && os.SameFile(a, b) {
			return name
		}
	}
	return shellQuote(exe)
}

func commandLine(cli string, args []string) string {
	parts := []string{cli}
	for _, a := range args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

// runSetup implements "sop-mcp-server setup". It returns the process exit code.
func runSetup(args []string, out, errw io.Writer, exe string,
	lookPath func(string) (string, error), run func(name string, args ...string) error) int {
	return runSetupWith(installPreCommitHookHere, args, out, errw, exe, lookPath, run)
}

// runSetupWith is runSetup with the git hook step passed in, so a test can
// replace it without changing any package state.
func runSetupWith(repoHook func(exe string) (string, error), args []string, out, errw io.Writer, exe string,
	lookPath func(string) (string, error), run func(name string, args ...string) error) int {

	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(errw)
	apply := fs.Bool("apply", false, "register with the agent CLIs found on this machine")
	lessons := fs.String("lessons", "", "folder for the memory of earlier blocks, or off (sets SOP_LESSONS_DIR, default ~/.joltrin)")
	enforce := fs.Bool("enforce", true, "make command hooks refuse blocked commands")
	warn := fs.Bool("warn", false, "make command hooks warn about blocked commands and let them run")
	observe := fs.Bool("observe", false, "for a pilot: command hooks refuse nothing and count what they would have refused, for sop-mcp-server report")
	vscode := fs.Bool("vscode", false, "add Joltrin to .vscode/mcp.json in this folder, for VS Code agent mode")
	vscodeUser := fs.Bool("vscode-user", false, "register Joltrin in your VS Code user profile with code --add-mcp, so every folder sees it")
	cursor := fs.Bool("cursor", false, "add Joltrin to .cursor/mcp.json in this folder, for Cursor")
	print := fs.Bool("print", false, "only print the registration commands, change nothing")
	noHook := fs.Bool("no-hook", false, "do not install the Claude Code hook")
	runbooks := fs.String("runbooks", "", "JSON file with your own runbooks (sets SOP_RUNBOOKS)")
	rules := fs.String("rules", "", "JSON file mapping shell commands to runbook steps (for command hooks)")
	codexHook := fs.Bool("codex-hook", false, "install a Codex pre-tool command hook")
	geminiHook := fs.Bool("gemini-hook", false, "install a Gemini CLI pre-tool command hook")
	antigravityHook := fs.Bool("antigravity-hook", false, "install an Antigravity pre-tool command hook")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *warn || *observe {
		*enforce = false
	}

	// The command to run again keeps the flags that were given, so a pilot
	// (--observe) is not told to run the setup that starts refusing. commandLine
	// puts every argument through shellQuote.
	again := commandLine("setup", applyByDefault(args))

	// "go run" builds a throwaway binary that is deleted afterwards, so a path to
	// it would break the moment the run ends.
	if strings.Contains(filepath.ToSlash(exe), "/go-build") {
		fmt.Fprintln(errw, "setup: this is a temporary build from go run, so its path will not last.")
		fmt.Fprintln(errw, "Install it first, then run setup from the installed binary:")
		fmt.Fprintln(errw, `  go install github.com/sharedcode/joltrin/v5/cmd/sop-mcp-server@latest`)
		fmt.Fprintln(errw, `  "$(go env GOPATH)/bin/sop-mcp-server" `+again)
		return 1
	}

	var env, hookArgs []string
	if *observe {
		file, err := pilotLog()
		if err != nil {
			fmt.Fprintln(errw, "setup:", err)
			return 1
		}
		hookArgs = append(hookArgs, "--log", file)
	}
	if *rules != "" {
		if _, err := loadHookRules(*rules); err != nil {
			fmt.Fprintln(errw, "setup:", err)
			return 1
		}
		path := *rules
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		hookArgs = append(hookArgs, "--rules", path)
	}
	if *lessons != "" {
		if *lessons != "off" {
			if abs, err := filepath.Abs(*lessons); err == nil {
				*lessons = abs // the server and the hook start in different folders
			}
		}
		env = append(env, "SOP_LESSONS_DIR="+*lessons)
		hookArgs = append(hookArgs, "--lessons", *lessons)
	}
	if *runbooks != "" {
		// A file the server cannot load would be registered and then exit every
		// time an agent starts it, so it is refused here with the reason.
		if _, _, err := loadRunbooks(*runbooks); err != nil {
			fmt.Fprintln(errw, "setup:", err)
			return 1
		}
		path := *runbooks
		if abs, err := filepath.Abs(path); err == nil {
			path = abs // an agent starts the server from any folder
		}
		env = append(env, "SOP_RUNBOOKS="+path)
		hookArgs = append(hookArgs, "--runbooks", path)
	}
	if *enforce {
		hookArgs = append([]string{"--enforce"}, hookArgs...)
	}
	hasCommandHook := *codexHook || *geminiHook || *antigravityHook
	if hasCommandHook {
		fmt.Fprintf(out, "Joltrin command hook: %s\n", exe)
		installers := []struct {
			selected bool
			name     string
			install  func(string, []string) (string, error)
			next     string
		}{
			{*codexHook, "Codex", installCodexHook, "Review and trust the hook with /hooks in Codex."},
			{*geminiHook, "Gemini CLI", installGeminiHook, "Restart Gemini CLI and accept its hook trust prompt if shown."},
			{*antigravityHook, "Antigravity", installAntigravityHook, "Open Customizations > Hooks and enable Joltrin if it is not active."},
		}
		failed := false
		for _, item := range installers {
			if !item.selected {
				continue
			}
			path, err := item.install(exe, hookArgs)
			if err != nil {
				fmt.Fprintf(out, "  %-12s failed: %v\n", item.name, err)
				failed = true
				continue
			}
			fmt.Fprintf(out, "  %-12s added to %s\n  %s\n", item.name, path, item.next)
		}
		if failed {
			return 1
		}
		if *observe {
			fmt.Fprintln(out, "Matching commands still run and are counted. See the counts with: sop-mcp-server report")
		} else if !*enforce {
			fmt.Fprintln(out, "Matching commands are warned about but still run. Leave out --warn to refuse them.")
		}
		// Hook-only setup should not also register MCP clients by default. When
		// another setup action was requested, continue so the flags compose.
		if !(*apply || *vscode || *vscodeUser || *cursor || *print) {
			return 0
		}
	}

	fmt.Fprintf(out, "Joltrin MCP server: %s\n\n", exe)

	if *vscodeUser {
		if _, err := lookPath("code"); err != nil {
			fmt.Fprintln(errw, "setup: the code command is not on your PATH. In VS Code, run Shell Command: Install 'code' command in PATH, then try again.")
			return 1
		}
		if err := addToVSCodeUser(exe, env, run); err != nil {
			fmt.Fprintln(errw, "setup:", err)
			return 1
		}
		fmt.Fprintf(out, "  %-12s added to your user profile\n", "VS Code")
		fmt.Fprintln(out, "\nIn VS Code, press Cmd+Shift+P (Ctrl+Shift+P on Windows and Linux), run MCP: List Servers, pick joltrin, and choose Start Server.")
		if !*vscode && !*cursor {
			return 0
		}
		fmt.Fprintln(out)
	}

	if *vscode || *cursor {
		wd, err := os.Getwd()
		for _, e := range []struct {
			on   bool
			name string
			add  func(dir, exe string, env []string) (string, error)
			next string
		}{
			{*vscode, "VS Code", installVSCodeConfig, "Open the folder in VS Code, then start the server from the MCP list in Copilot agent mode."},
			{*cursor, "Cursor", installCursorConfig, "Open the folder in Cursor and turn Joltrin on under Settings, MCP."},
		} {
			if !e.on || err != nil {
				continue
			}
			var path string
			if path, err = e.add(wd, exe, env); err == nil {
				fmt.Fprintf(out, "  %-12s added to %s\n", e.name, path)
				fmt.Fprintf(out, "\n%s\n", e.next)
			}
		}
		if err != nil {
			fmt.Fprintln(errw, "setup:", err)
			return 1
		}
		return 0
	}

	if *print || !*apply {
		fmt.Fprintln(out, "Register it with your agent. These use the full path, so they work even when")
		fmt.Fprintln(out, "Go's bin folder is not on your PATH:")
		fmt.Fprintln(out)
		for _, a := range agentCLIs {
			fmt.Fprintf(out, "  %-12s %s\n", a.name, commandLine(a.cli, a.args(exe, env)))
		}
		fmt.Fprintf(out, "\nOr let it do all of this, and turn the guards on: %s setup\n", shellQuote(exe))
		fmt.Fprintf(out, "For VS Code or Cursor, run this in your project folder: %s setup --vscode or setup --cursor\n", shellQuote(exe))
		return 0
	}

	// Each CLI takes a second or more to start, so they run at the same time.
	// The report is written afterwards, in a fixed order.
	type outcome struct {
		skipped bool
		err     error
	}
	outcomes := make([]outcome, len(agentCLIs))
	var wg sync.WaitGroup
	for i, a := range agentCLIs {
		if _, err := lookPath(a.cli); err != nil {
			outcomes[i].skipped = true
			continue
		}
		wg.Add(1)
		go func(i int, a agentCLI) {
			defer wg.Done()
			if a.remove != nil {
				_ = run(a.cli, a.remove...)
			}
			outcomes[i].err = run(a.cli, a.args(exe, env)...)
		}(i, a)
	}
	wg.Wait()

	failed, registered := false, 0
	for i, a := range agentCLIs {
		switch o := outcomes[i]; {
		case o.skipped:
			fmt.Fprintf(out, "  %-12s %s is not installed here, skipped\n", a.name, a.cli)
		case o.err != nil:
			fmt.Fprintf(out, "  %-12s failed: %v\n", a.name, o.err)
			failed = true
		default:
			fmt.Fprintf(out, "  %-12s registered\n", a.name)
			registered++
		}
	}
	// VS Code (Copilot agent mode) and Cursor read MCP servers from their own
	// config, not from a registration command, and have no per-agent CLI above.
	// Both are added for the whole user, not the current folder, so one install
	// works in every project.
	if _, err := lookPath("code"); err != nil {
		fmt.Fprintf(out, "  %-12s code is not installed here, skipped\n", "VS Code")
	} else if err := addToVSCodeUser(exe, env, run); err != nil {
		fmt.Fprintf(out, "  %-12s failed: %v\n", "VS Code", err)
		failed = true
	} else {
		fmt.Fprintf(out, "  %-12s registered in your user profile\n", "VS Code")
		registered++
	}
	home, herr := os.UserHomeDir()
	_, cerr := lookPath("cursor")
	_, derr := os.Stat(filepath.Join(home, ".cursor"))
	if herr != nil || (cerr != nil && derr != nil) {
		fmt.Fprintf(out, "  %-12s cursor is not installed here, skipped\n", "Cursor")
	} else if path, err := installCursorConfig(home, exe, env); err != nil {
		fmt.Fprintf(out, "  %-12s failed: %v\n", "Cursor", err)
		failed = true
	} else {
		fmt.Fprintf(out, "  %-12s registered in %s\n", "Cursor", path)
		registered++
	}
	// Claude Desktop starts the servers in claude_desktop_config.json. Someone who
	// opened the Joltrin bundle has it as an extension, and one copy is enough.
	desktop := claudeDesktopDir(runtime.GOOS, home)
	if _, err := os.Stat(desktop); herr != nil || err != nil {
		fmt.Fprintf(out, "  %-12s Claude Desktop is not installed here, skipped\n", "Claude app")
	} else if found, _ := filepath.Glob(filepath.Join(desktop, "Claude Extensions", "*joltrin*")); len(found) > 0 {
		fmt.Fprintf(out, "  %-12s has the Joltrin bundle already\n", "Claude app")
		registered++
	} else if path, err := installMCPConfig(filepath.Join(desktop, "claude_desktop_config.json"), "mcpServers", false, exe, env); err != nil {
		fmt.Fprintf(out, "  %-12s failed: %v\n", "Claude app", err)
		failed = true
	} else {
		fmt.Fprintf(out, "  %-12s registered in %s\n", "Claude app", path)
		registered++
	}
	// The Copilot CLI and the GitHub Copilot desktop app read the same file.
	// copilot mcp add refuses a name it already has, so the file is written here.
	copilot := filepath.Join(home, ".copilot")
	_, perr := lookPath("copilot")
	_, serr := os.Stat(copilot)
	if herr != nil || (perr != nil && serr != nil) {
		fmt.Fprintf(out, "  %-12s copilot is not installed here, skipped\n", "Copilot")
	} else if path, err := installCopilotConfig(copilot, exe, env); err != nil {
		fmt.Fprintf(out, "  %-12s failed: %v\n", "Copilot", err)
		failed = true
	} else {
		fmt.Fprintf(out, "  %-12s registered in %s\n", "Copilot", path)
		registered++
	}
	// Antigravity reads MCP servers from mcp_config.json inside its own folder
	// under ~/.gemini. Only folders that already exist are used, so nothing is
	// created for a tool that is not installed.
	if herr == nil {
		var found bool
		for _, d := range []string{"antigravity", "antigravity-cli"} {
			if st, err := os.Stat(filepath.Join(home, ".gemini", d)); err != nil || !st.IsDir() {
				continue
			}
			found = true
			if path, err := installAntigravityConfig(filepath.Join(home, ".gemini", d), exe, env); err != nil {
				fmt.Fprintf(out, "  %-12s failed: %v\n", "Antigravity", err)
				failed = true
			} else {
				fmt.Fprintf(out, "  %-12s registered in %s\n", "Antigravity", path)
				registered++
			}
		}
		if !found {
			fmt.Fprintf(out, "  %-12s antigravity is not installed here, skipped\n", "Antigravity")
		}
	}
	if registered == 0 && !failed {
		fmt.Fprintf(out, "\nNo agent CLI found (looked for Claude Desktop, claude, codex, gemini, code, cursor, copilot, antigravity).\nSee the barrier now: %[1]s demo\nConnect an agent later: install one, then run %[1]s %[2]s\nVS Code or Cursor: run %[1]s setup --vscode or --cursor inside a project folder.\n", shellQuote(exe), again)
		return 1
	}
	// One agent that failed to register must not leave the others unguarded.
	// The guards below are on by default. testguard sits in the places an agent
	// cannot avoid: Claude Code's "I am done" hook and the git commit every
	// agent makes.
	fmt.Fprintln(out, "\nGuards:")
	risky := "refused"
	refuses := false // some agent has the hook that refuses a command
	if *observe {
		risky = "run and are counted"
	} else if !*enforce {
		risky = "warned"
	}
	if outcomes[0].skipped || *noHook {
		fmt.Fprintf(out, "  %-12s Claude Code hooks not installed\n", "Claude Code")
	} else if err := installClaudeHook(exe, hookArgs); err != nil {
		fmt.Fprintf(out, "  %-12s hooks not installed: %v\n", "Claude Code", err)
	} else {
		fmt.Fprintf(out, "  %-12s on: testguard when it finishes, risky Bash commands %s\n", "Claude Code", risky)
		refuses = *enforce && !*observe
	}
	// Codex and Gemini CLI get the same two checks. Antigravity has no finish
	// event, so it is covered by git and CI, and its command hook is a flag.
	for _, g := range []struct {
		idx     int
		name    string
		client  string
		install func(string, []string) (string, error)
		command func(string, []string) (string, error)
		trust   string
	}{
		{1, "Codex", "codex", installCodexFinishGuard, installCodexHook, "Trust it with /hooks in Codex."},
		{2, "Gemini CLI", "gemini", installGeminiFinishGuard, installGeminiHook, "Accept its hook trust prompt."},
	} {
		if outcomes[g.idx].skipped || outcomes[g.idx].err != nil || *noHook {
			continue
		}
		if _, err := g.install(exe, nil); err != nil {
			fmt.Fprintf(out, "  %-12s hooks not installed: %v\n", g.name, err)
		} else if _, err := g.command(exe, hookArgs); err != nil {
			fmt.Fprintf(out, "  %-12s on: testguard on the %s event, but the command check was not installed: %v\n", g.name, hookEvents[g.client].finish, err)
		} else {
			fmt.Fprintf(out, "  %-12s on: testguard on the %s event, risky shell commands %s. %s\n", g.name, hookEvents[g.client].finish, risky, g.trust)
			refuses = *enforce && !*observe
		}
	}
	if !outcomes[0].skipped || !outcomes[1].skipped || !outcomes[2].skipped {
		fmt.Fprintln(out, "  Antigravity  no finish event to hook, covered by the git check and CI")
	}
	if path, err := repoHook(exe); err == nil {
		fmt.Fprintf(out, "  %-12s on: testguard runs on every commit in this repo (%s)\n", "git", path)
	} else {
		fmt.Fprintf(out, "  %-12s not set up here: %v. In a repo, run: %s testguard --install-hook\n", "git", err, shellQuote(exe))
	}
	if _, err := lookPath("cursor-agent"); err == nil {
		// Cursor lists a new server as "needs approval" until it is enabled.
		if err := run("cursor-agent", "mcp", "enable", "joltrin"); err == nil {
			fmt.Fprintf(out, "  %-12s Joltrin approved\n", "Cursor")
		}
	}
	if *lessons != "off" {
		where := *lessons
		if where == "" {
			where = "~/.joltrin"
		}
		fmt.Fprintf(out, "  %-12s on: each block is remembered and taught to the next session (%s/LESSONS.md, --lessons off to stop)\n", "Memory", strings.TrimSuffix(where, "/"))
	}
	// The installer does not change PATH, so a bare command name would not be found.
	fmt.Fprintf(out, "\nRestart your agent, or reconnect the server from its MCP menu. To check what is on, run: %s status\n", shellQuote(exe))
	fmt.Fprintln(out, "An agent can skip the git check with --no-verify, so also run testguard in CI: https://joltrinhq.com/docs/testguard/")
	if refuses {
		fmt.Fprintf(out, "\nLast step: add this to your CLAUDE.md or AGENTS.md. An agent may stop at a block when nobody told it that the steps are fine to run.\n\n  %s\n", agentRule)
	}
	if *observe {
		fmt.Fprintf(out, "\nTo see what would have been refused: %[1]s report\nTo start refusing: %[1]s setup\n", shellQuote(exe))
	} else if !*enforce {
		fmt.Fprintln(out, "To refuse risky Bash commands instead of warning, run setup again without --warn.")
	}
	if failed {
		fmt.Fprintf(out, "\nSome registrations failed, see above. The guards are on for the rest. To see the commands and run them yourself: %s setup --print\n", shellQuote(exe))
		return 1
	}
	return 0
}

// claudeDesktopDir is the folder Claude Desktop keeps its settings in.
func claudeDesktopDir(goos, home string) string {
	switch goos {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Claude")
	case "windows":
		return filepath.Join(home, "AppData", "Roaming", "Claude")
	default:
		return filepath.Join(home, ".config", "Claude")
	}
}

// vscodeUserDir is the folder of the default VS Code user profile.
func vscodeUserDir(goos, home string) string {
	switch goos {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Code", "User")
	case "windows":
		return filepath.Join(home, "AppData", "Roaming", "Code", "User")
	default:
		return filepath.Join(home, ".config", "Code", "User")
	}
}

// applyByDefault makes setup do the work unless it was asked to only print or to
// add one named tool. "setup --warn" used to print commands and change nothing.
func applyByDefault(args []string) []string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			continue // the value of a flag
		}
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch name {
		case "apply", "print", "h", "help", "vscode", "vscode-user", "cursor", "codex-hook", "gemini-hook", "antigravity-hook":
			return args
		}
	}
	return append([]string{"--apply"}, args...)
}

// setupMain wires runSetup to the real environment.
func setupMain(args []string, out, errw io.Writer) int {
	args = applyByDefault(args)
	exe, err := os.Executable()
	if err == nil {
		if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = resolved
		}
	}
	if err != nil {
		fmt.Fprintln(errw, "setup: cannot find this binary's path:", err)
		return 1
	}
	// The CLIs run at the same time, so their output is held back and shown
	// only when one fails. On success each of them just repeats "added".
	return runSetup(args, out, errw, exe, findAgentCLI, runAgentCLI)
}

// addToVSCodeUser registers the server in the VS Code user profile with
// code --add-mcp, so every folder sees it. exe and the env values come from
// this binary's path and the --lessons and --runbooks flags. A control
// character in any of them has no place in a path, so it is refused before it
// reaches code.
func addToVSCodeUser(exe string, env []string, run func(name string, args ...string) error) error {
	for _, v := range append([]string{exe}, env...) {
		if strings.ContainsFunc(v, unicode.IsControl) {
			return errors.New("a path or setting contains a control character, which is not allowed")
		}
	}
	def := map[string]any{"name": "joltrin", "command": exe}
	if len(env) > 0 {
		m := map[string]string{}
		for _, kv := range env {
			if k, v, ok := strings.Cut(kv, "="); ok {
				m[k] = v
			}
		}
		def["env"] = m
	}
	b, err := json.Marshal(def)
	if err != nil {
		return err
	}
	if err := run("code", "--add-mcp", string(b)); err != nil {
		return fmt.Errorf("code --add-mcp failed: %w", err)
	}
	return nil
}
