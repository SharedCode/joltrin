package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

const usageText = `sop-mcp-server runs the Joltrin verification barrier as an MCP server.

Usage:
  sop-mcp-server                       serve over stdio, which is how an agent launches it
  sop-mcp-server http [--addr ADDR]    serve over MCP streamable HTTP for one team (default 127.0.0.1:8088, path /mcp)
  sop-mcp-server setup                register it with every agent found here and turn the guards on (--print to only show the commands)
                       [--lessons DIR] [--runbooks FILE]
  sop-mcp-server setup --observe       for a pilot: refuse nothing, count what would have been refused
  sop-mcp-server setup --vscode        add it to .vscode/mcp.json here, for VS Code agent mode
  sop-mcp-server setup --vscode-user   add it to your VS Code user profile with code --add-mcp
  sop-mcp-server setup --cursor        add it to .cursor/mcp.json here, for Cursor
  sop-mcp-server setup --codex-hook    install a Codex pre-tool command hook
  sop-mcp-server setup --gemini-hook   install a Gemini CLI pre-tool command hook
  sop-mcp-server setup --antigravity-hook install an Antigravity pre-tool command hook
  sop-mcp-server uninstall [--print]   take Joltrin out of every agent and this repo's git check, keep your other settings
  sop-mcp-server check [--json] [--diagnose] FILE
                                       show rules; --diagnose finds runnable order and blocked steps
  sop-mcp-server try [--json] FILE WORKFLOW STEP...
                                       replay steps against a runbook and see which the barrier blocks
  sop-mcp-server hook [--client NAME] [--enforce] [--rules FILE] [--runbooks FILE]
  sop-mcp-server gate [--json] [--state-dir DIR] [--reset] FILE WORKFLOW SESSION [STEP]
                                       ask about one step and remember it between calls, for hooks and scripts
  sop-mcp-server confirm [--runbooks FILE] WORKFLOW RUN STEP
                                       a person confirms a step an agent may not take on its own, for one run
  sop-mcp-server gate-serve [--addr HOST:PORT] [--token-file FILE] FILE WORKFLOW
                                       run the gate as a small HTTP service for a sidecar or Envoy and Istio external authorization
  sop-mcp-server report [--json] [LOGFILE]
                                       summarize what setup --observe counted, or a SOP_DECISION_LOG file
  sop-mcp-server taint check [--json] [--observe] --policy FILE --values FILE CALL
                                       check one agent tool call for labeled data going to a sink the policy does not allow
  sop-mcp-server taint honeytoken [KIND]
                                       print a fake credential to plant in an agent's context
  sop-mcp-server pgp keygen|seal|open|sign|verify
                                       seal a secret as ASCII-armored OpenPGP so an agent carries ciphertext, not the secret (run "pgp help")
  sop-mcp-server testguard [--json] [--base REF | --staged]
                                       flag a diff that deletes, skips or loosens tests instead of fixing the code (exit 1)
  sop-mcp-server status                show which agents and guards are on here (reads files only)
  sop-mcp-server demo [--json]         watch the barrier block a database drop until a backup is validated
  sop-mcp-server version               print the version
  sop-mcp-server help                  print this text

Environment:
  SOP_RUNBOOKS     JSON file with your own runbooks (default: the built-in database and life-safety runbooks)
  SOP_LESSONS_DIR  folder for the memory of earlier blocks (default: ~/.joltrin, "off" turns it off)
  SOP_METRICS_ADDR address such as 127.0.0.1:9464 that serves Prometheus metrics on /metrics
  SOP_DECISION_LOG "stderr" or a file path: one JSON line per execute_step decision
  SOP_MCP_TOKEN    bearer token for the http command, at least 16 characters if --addr is not loopback
  SOP_RETRY_LIMIT  after this many blocks of one step in a trace, tell the agent to stop and ask
  SOP_TAINT_POLICY, SOP_TAINT_VALUES  turn on the check_tool_call tool (policy JSON and a 0600 values file); SOP_TAINT_AUDIT appends decisions to a hash-chained file
  SOP_VAULT_KEY, SOP_VAULT_ACTIONS  turn on the use_sealed_secret tool (0600 PGP private key, JSON of fixed HTTPS actions); SOP_VAULT_SIGNER requires signed messages, SOP_VAULT_PASSPHRASE_FILE unlocks a protected key
  SOP_MODE         "observe" runs and logs steps that would be blocked instead of blocking them (default: enforce)

Exit codes: 0 success, 1 failure, 2 usage error.
`

// version reports the module version the binary was built from, which is the
// release tag for a published binary or for go install, and "dev" for a build
// from a working copy.
func version() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

// servingHint tells someone who ran the bare command in a terminal that the
// server is waiting for a client, not hung. An agent launches it with a pipe on
// stdin, so it never sees this line, and stdout stays clear for the protocol.
func servingHint(stdin *os.File, errw io.Writer) {
	fi, err := stdin.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return
	}
	fmt.Fprintln(errw, "sop-mcp-server: waiting for an MCP client on stdin. Press Ctrl-C to stop, or run \"sop-mcp-server help\" for the commands.")
}

// dispatch runs a command and reports the exit code. serve is true when the
// arguments ask for the server itself, in which case the caller starts it. An
// unknown word is a usage error and never starts a server, because a typo that
// silently starts one just sits waiting on stdin.
func dispatch(args []string, out, errw io.Writer) (code int, serve bool) {
	if len(args) == 0 {
		return 0, true
	}
	switch args[0] {
	case "stdio", "serve":
		return 0, true
	case "http":
		return 0, true
	case "help", "-h", "--help":
		fmt.Fprint(out, usageText)
		return 0, false
	case "version", "-v", "--version":
		fmt.Fprintf(out, "sop-mcp-server %s\n", version())
		return 0, false
	case "setup":
		return setupMain(args[1:], out, errw), false
	case "uninstall":
		return uninstallMain(args[1:], out, errw), false
	case "check":
		return runCheck(args[1:], out, errw), false
	case "try":
		return runTry(args[1:], out, errw), false
	case "gate":
		return runGate(args[1:], out, errw), false
	case "confirm":
		return runConfirm(args[1:], os.Stdin, out, errw), false
	case "gate-serve":
		return runGateServe(args[1:], out, errw), false
	case "hook":
		return runHook(args[1:], os.Stdin, out, errw), false
	case "taint":
		return runTaint(args[1:], os.Stdin, out, errw), false
	case "pgp":
		return runPGP(args[1:], os.Stdin, out, errw), false
	case "testguard":
		return runTestguard(args[1:], os.Stdin, out, errw), false
	case "report":
		return runReport(args[1:], out, errw), false
	case "status":
		return runStatus(args[1:], out, errw), false
	case "demo":
		return runDemoArgs(args[1:], out, errw), false
	}
	fmt.Fprintf(errw, "sop-mcp-server: unknown command %q\nRun \"sop-mcp-server help\" for the commands.\n", args[0])
	return 2, false
}

// popFlag removes every occurrence of flag from args and reports whether it was
// there, so a flag works before or after the file name.
func popFlag(args []string, flag string) (rest []string, found bool) {
	for _, a := range args {
		if a == flag {
			found = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, found
}

func isHelp(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "--help" || a == "help" {
			return true
		}
	}
	return false
}
