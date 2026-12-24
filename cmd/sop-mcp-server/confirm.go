package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/sharedcode/joltrin/v5/tools/confirm"
	"github.com/sharedcode/joltrin/v5/verify"
)

const confirmUsage = `usage: sop-mcp-server confirm [--runbooks FILE] <workflow> <run> <step>

A person runs this to confirm a step that an agent may not take on its own
("by": "person" in a runbook). It asks you to type the step name. It counts for
that one run, for 15 minutes. Run it in your own terminal: the command hook
refuses it when an agent tries.
`

// confirmByAgentRE matches an agent's shell command that would confirm a step
// itself: by running the command, or by touching the folders that hold the
// confirmations and the steps already passed.
var confirmByAgentRE = regexp.MustCompile(`sop-mcp-server(\.exe)?["']?\s+confirm\b|\.joltrin[/\\]+confirmations|(?i:cache)s?[/\\]+joltrin[/\\]+gate\b`)

const confirmByAgentMsg = "Joltrin: only a person can confirm this step. Stop here and ask them to run the command in their own terminal."

// confirmHint returns how a person confirms a step of the runbooks in file (""
// for the built-in ones). The command can be pasted as it is: it has the full
// path, since the installer does not change PATH, and names the runbook file.
func confirmHint(file string) func(workflow, run, step string) string {
	exe, err := os.Executable()
	if err != nil {
		exe = "sop-mcp-server"
	}
	cmd := shellQuote(exe) + " confirm "
	if file != "" {
		if abs, err := filepath.Abs(file); err == nil {
			file = abs
		}
		cmd += "--runbooks " + shellQuote(file) + " "
	}
	return func(workflow, run, step string) string {
		return "ask a person to check it and run, in their own terminal: " + cmd +
			shellQuote(workflow) + " " + shellQuote(run) + " " + shellQuote(step)
	}
}

// printable shows an agent's command as it is. Without this, control characters
// in it could move the cursor and hide part of what the person approves.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || unicode.IsPrint(r) {
			return r
		}
		return '\uFFFD'
	}, s)
}

// printCommand shows the whole command. Each line gets a mark, so text in the
// command cannot pass for text from Joltrin, and a long one says so at the end,
// so nothing sits unseen above the top of the screen.
func printCommand(out io.Writer, cmd string) {
	lines := strings.Split(printable(strings.TrimSpace(cmd)), "\n")
	fmt.Fprintf(out, "The agent wants to run this:\n\n  | %s\n\n", strings.Join(lines, "\n  | "))
	if len(lines) > 10 || len(cmd) > 800 {
		fmt.Fprintf(out, "It is long: %d lines, %d characters. Scroll up and read all of it first.\n\n", len(lines), len(cmd))
	}
}

func runConfirm(args []string, in *os.File, out, errw io.Writer) int {
	return confirmStep(args, in, isTerminal(in), confirm.Default(), out, errw)
}

// isTerminal says whether a person can be typing into f. A pipe, a file, or
// anything that cannot be read says no, and confirm then refuses.
func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func confirmStep(args []string, in io.Reader, terminal bool, store *confirm.Store, out, errw io.Writer) int {
	if isHelp(args) {
		fmt.Fprint(out, confirmUsage)
		return 0
	}
	runbooks := os.Getenv("SOP_RUNBOOKS")
	if len(args) > 1 && args[0] == "--runbooks" {
		runbooks, args = args[1], args[2:]
	}
	if len(args) != 3 {
		fmt.Fprint(errw, confirmUsage)
		return 2
	}
	workflow, run, step := args[0], args[1], args[2]
	books, names, err := newStore(runbooks)
	if err != nil {
		fmt.Fprintln(errw, "confirm:", err)
		return 1
	}
	wf, ok := books.Workflow(workflow)
	if !ok {
		fmt.Fprintf(errw, "confirm: no workflow %q. It has: %s. For your own runbooks add --runbooks FILE.\n", workflow, strings.Join(names, ", "))
		return 2
	}
	if !wf.Steps[verify.StepID(step)].ByPerson {
		var people []string
		for id, s := range wf.Steps {
			if s.ByPerson {
				people = append(people, string(id))
			}
		}
		slices.Sort(people)
		fmt.Fprintf(errw, "confirm: %q is not a step a person confirms in %q. Those are: %s\n", step, workflow, strings.Join(people, ", "))
		return 2
	}
	if !terminal {
		fmt.Fprintln(errw, "confirm: run this yourself in a terminal. It does not take an answer from a script.")
		return 1
	}
	if what := store.Asked(workflow, run, step); what != "" {
		printCommand(out, what)
	}
	fmt.Fprintf(out, "Workflow %s, run %q.\nYou are saying you checked this yourself: %s\nType %s to confirm: ", workflow, run, step, step)
	line, _ := bufio.NewReader(in).ReadString('\n')
	if strings.TrimSpace(line) != step {
		fmt.Fprintln(out, "\nNot confirmed.")
		return 1
	}
	if err := store.Give(workflow, run, step); err != nil {
		fmt.Fprintln(errw, "confirm:", err)
		return 1
	}
	fmt.Fprintf(out, "Confirmed for this run, for %d minutes. Tell the agent to go on.\n", int(confirm.TTL.Minutes()))
	return 0
}
