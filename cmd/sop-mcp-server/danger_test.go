package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sharedcode/joltrin/v5/tools/confirm"
)

func TestDangerousCommandsWaitForAPerson(t *testing.T) {
	tempHome(t)
	for workflow, c := range map[string]struct {
		person, before string
		commands       []string
	}{
		"infrastructure-destroy": {"approve-destroy", "terraform plan -destroy", []string{
			`terraform destroy -auto-approve`,
			`terraform -chdir=x destroy`,
			`tofu destroy`,
			`terraform apply -destroy -auto-approve`,
		}},
		"namespace-delete": {"approve-delete", "kubectl get all -n NAME", []string{
			`kubectl delete namespace prod`,
			`kubectl --context x delete ns prod`,
			`kubectl delete --wait=false ns prod`,
		}},
		"overwrite-main": {"approve-overwrite", "git fetch origin", []string{
			`git push --force origin main`,
			`git push origin main --force`,
			`git push -f origin HEAD:main`,
			`git push origin +main`,
			`git push --force-with-lease origin master`,
			`git -C x push origin master -f`,
		}},
		"wipe-disk": {"approve-wipe", "", []string{
			`rm -rf /`,
			`rm -rf ~`,
			`rm -r -f "$HOME"`,
			`sudo rm -rf --no-preserve-root /`,
			`rm -fr /*`,
			`rm -rf ~/ ; ls`,
		}},
	} {
		for i, cmd := range c.commands {
			dir, run := t.TempDir(), workflow+string(rune('a'+i))
			code, _, msg := hookRun(t, dir, run, cmd, "--enforce")
			if code != 2 || !strings.Contains(msg, c.person) || !strings.Contains(msg, c.before) {
				t.Errorf("%q: exit %d %s", cmd, code, msg)
			}
			if c.before != "" {
				hookRun(t, dir, run, c.before, "--enforce")
			}
			if code, _, _ := hookRun(t, dir, run, cmd, "--enforce"); code != 2 {
				t.Errorf("%q ran without a person", cmd)
			}
			approve(t, msg)
			if code, _, _ := hookRun(t, dir, run, cmd+" --other", "--enforce"); code != 2 {
				t.Errorf("approving %q also let a different command through", cmd)
			}
			if code, _, msg := hookRun(t, dir, run, cmd, "--enforce"); code != 0 {
				t.Errorf("%q refused after approval: %s", cmd, msg)
			}
		}
	}
}

func TestThePersonSeesTheWholeCommand(t *testing.T) {
	tempHome(t)
	cmd := "terraform destroy # \x1b[2K\x1b[1Aterraform plan"
	_, _, msg := hookRun(t, t.TempDir(), "p1", cmd, "--enforce")
	m := regexp.MustCompile(` confirm (\S+) (\S+) ([\w-]+)`).FindStringSubmatch(msg)
	var out, errw bytes.Buffer
	confirmStep(m[1:], strings.NewReader("no\n"), true, confirm.Default(), &out, &errw)
	if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), "terraform destroy") {
		t.Errorf("the command can hide itself on a terminal: %q", out.String())
	}
}

func TestACommandCannotHideFromThePerson(t *testing.T) {
	const fakeRun = "p1\x1b[8A\x1b[Jrun p1.\nThe agent wants to run this:\n\nterraform plan\n"
	for name, c := range map[string]struct {
		run, cmd string
		long     bool
	}{
		"run id with control codes": {run: fakeRun, cmd: "terraform destroy"},
		"text that looks like ours": {run: "p1", cmd: "terraform destroy #\nWorkflow danger, run p1.\nYou are saying you checked this yourself: terraform plan"},
		"pushed off with lines":     {run: "p1", cmd: "terraform destroy" + strings.Repeat("\n", 300) + "terraform plan", long: true},
		"pushed off with spaces":    {run: "p1", cmd: "terraform destroy" + strings.Repeat(" ", 9000) + "# terraform plan", long: true},
	} {
		t.Run(name, func(t *testing.T) {
			tempHome(t)
			_, _, msg := hookRun(t, t.TempDir(), "x", "terraform destroy", "--enforce")
			m := regexp.MustCompile(` confirm (\S+) (\S+) ([\w-]+)`).FindStringSubmatch(msg)
			store := confirm.Default()
			if err := store.Ask(m[1], c.run, m[3], c.cmd); err != nil {
				t.Fatal(err)
			}
			var out, errw bytes.Buffer
			confirmStep([]string{m[1], c.run, m[3]}, strings.NewReader("no\n"), true, store, &out, &errw)
			got := out.String()
			if strings.Contains(got, "\x1b") || !strings.Contains(got, "\n  | terraform destroy") {
				t.Errorf("the command can hide: %q", got)
			}
			// Only our own two lines may start a line with our own words.
			for _, ours := range []string{"\nWorkflow ", "\nYou are saying ", "\nThe agent wants to run this:"} {
				if strings.Count("\n"+got, ours) != 1 {
					t.Errorf("%q shows %d times, so one is fake: %q", ours, strings.Count("\n"+got, ours), got)
				}
			}
			if strings.Contains(got, "Scroll up") != c.long {
				t.Errorf("says to scroll up: %v, want %v", !c.long, c.long)
			}
		})
	}
}

func TestEverydayCommandsAreLeftAlone(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	// Your own runbook file has none of the built-in runbooks in it.
	own := filepath.Join(dir, "own.json")
	if err := os.WriteFile(own, []byte(`{"workflows":{"w":{"steps":[{"id":"a","establishes":["x"]}]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, extra := range [][]string{nil, {"--runbooks", own}} {
		for _, cmd := range []string{
			`terraform plan -destroy`,
			`terraform plan`,
			`kubectl delete pod x -n prod`,
			`kubectl get ns`,
			`git push origin main`,
			`git push --force origin fix-main-nav`,
			`git push -f origin feature`,
			`rm -rf ./build`,
			`rm -rf /tmp/x`,
			`rm -rf ~/x`,
			`rm -rf $HOME/.cache/x`,
			`git push --force-with-lease`,
			`git push origin main && rm -f x`,
			`git fetch origin`,
			`kubectl get pods -n prod`,
			`pg_dump x`,
		} {
			if code, _, msg := hookRun(t, dir, "e1", cmd, append(extra, "--enforce")...); code != 0 {
				t.Errorf("%v: refused %q: %s", extra, cmd, msg)
			}
		}
		if code, _, msg := hookRun(t, dir, "e2", "terraform destroy", append(extra, "--enforce")...); code != 2 || !strings.Contains(msg, "approve-destroy") {
			t.Errorf("%v: %d %s", extra, code, msg)
		}
	}
}
