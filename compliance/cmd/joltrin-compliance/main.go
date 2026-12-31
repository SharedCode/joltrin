// Command joltrin-compliance builds the compliance readiness matrix from
// compliance/assessment.json, checks a credential inventory and shows the
// evidence gate on a sample runbook.
//
//	go run ./compliance/cmd/joltrin-compliance demo
//	go run ./compliance/cmd/joltrin-compliance report          # regenerate the matrix files
//	go run ./compliance/cmd/joltrin-compliance report -check   # fail if they are stale
//	go run ./compliance/cmd/joltrin-compliance credentials compliance/testdata/inventory.example.json
package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/sharedcode/joltrin/v5/compliance"
	"github.com/sharedcode/joltrin/v5/governance"
	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

const usage = `usage: joltrin-compliance <command>

  demo                        run a sample credential rotation and watch it block
  report [-check]             test the cited evidence and write the matrix
  credentials <inventory>     check rotation dates; exits 1 if any needs action

Run from the repository root.`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "joltrin-compliance:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "demo":
		return demo(out)
	case "report":
		fs := flag.NewFlagSet("report", flag.ContinueOnError)
		check := fs.Bool("check", false, "compare with the committed files instead of writing")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return report(".", *check, out)
	case "credentials":
		if len(args) != 2 {
			return errors.New(usage)
		}
		return credentials(args[1], time.Now(), out)
	}
	return errors.New(usage)
}

func credentials(path string, now time.Time, out io.Writer) error {
	f, err := pathsafety.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	inv, err := compliance.ReadInventory(f)
	if err != nil {
		return err
	}
	findings := inv.Check(now)
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(findings); err != nil {
		return err
	}
	action := 0
	for _, f := range findings {
		if f.Status != compliance.StatusOK {
			action++
		}
	}
	if action > 0 {
		return fmt.Errorf("%d of %d credentials need action", action, len(findings))
	}
	return nil
}

func demo(out io.Writer) error {
	ctx := context.Background()
	audit := governance.NewMemoryAuditRecorder(nil)
	cfg := compliance.Config{Principals: map[string]compliance.Principal{}, Audit: audit}
	keys := map[compliance.Role]ed25519.PrivateKey{}
	for role, subject := range map[compliance.Role]string{
		compliance.RoleOperator: "alice", compliance.RoleVerifier: "ci-probe",
		compliance.RoleApprover: "carol", compliance.RoleAgent: "agent"} {
		pub, priv, err := ed25519.GenerateKey(nil)
		if err != nil {
			return err
		}
		keys[role] = priv
		cfg.Principals[string(role)] = compliance.Principal{Subject: subject, Role: role, Key: pub}
	}
	book := compliance.Runbooks()["credential-rotation"]
	run, err := compliance.NewRun(book, "demo-1", "svc/payments", "agent", cfg)
	if err != nil {
		return err
	}
	n := 0
	submit := func(step string, role compliance.Role) error {
		n++
		now := time.Now()
		e, err := compliance.Sign(keys[role], compliance.Evidence{Runbook: book.Name, RunID: "demo-1", Step: step,
			Resource: "svc/payments", Action: book.Action, KeyID: string(role),
			IssuedAt: now, ExpiresAt: now.Add(time.Hour), Nonce: fmt.Sprint(n)})
		if err != nil {
			return err
		}
		return run.Submit(ctx, e)
	}
	show := func(label string, err error) {
		if err != nil {
			fmt.Fprintf(out, "BLOCKED  %s\n         %v\n", label, err)
		} else {
			fmt.Fprintf(out, "ok       %s\n", label)
		}
	}
	_, err = run.Authorize(ctx)
	show("revoke the old credential, with no evidence", err)
	show("the agent signs its own approval", submit("approval", compliance.RoleAgent))
	for _, s := range book.Steps {
		if err := submit(s.ID, s.Role); err != nil {
			return err
		}
		show(s.ID+", signed by "+cfg.Principals[string(s.Role)].Subject, nil)
	}
	_, err = run.Authorize(ctx)
	show("revoke the old credential", err)
	if err := audit.VerifyIntegrity(); err != nil {
		return err
	}
	fmt.Fprintf(out, "%d decisions in a hash-chained audit log. Keys here are throwaway.\n", audit.Count())
	return nil
}
