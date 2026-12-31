package main

import (
	"io"
	"strings"
	"testing"
	"time"
)

const root = "../../.."

func TestDemoBlocksThenAllows(t *testing.T) {
	var b strings.Builder
	if err := run([]string{"demo"}, &b); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if strings.Count(out, "BLOCKED") != 2 || !strings.Contains(out, "ok       revoke the old credential\n") {
		t.Fatal(out)
	}
}

func TestCredentialsExitsWhenActionIsNeeded(t *testing.T) {
	path := root + "/compliance/testdata/inventory.example.json"
	at := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	if err := credentials(path, at("2026-01-10"), io.Discard); err != nil {
		t.Fatalf("fresh inventory: %v", err)
	}
	if err := credentials(path, at("2026-03-30"), io.Discard); err == nil {
		t.Fatal("a credential due in two days passed")
	}
}

// The guards that keep the matrix honest.
func TestBuildRefusesUnsupportedClaims(t *testing.T) {
	var a assessment
	if err := readJSON(root+"/compliance/assessment.json", &a); err != nil {
		t.Fatal(err)
	}
	passed := map[string]bool{}
	for _, m := range []map[string]control{a.R2, a.R3} {
		for _, c := range m {
			for _, name := range c.Tests {
				passed[name] = true
			}
		}
	}
	today := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	rows, _, err := build(root, a, passed, today)
	if err != nil || len(rows) != 207 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	original := a.R2["3.3.8"]
	for name, c := range map[string]control{
		"implemented with no evidence": {Status: "implemented"},
		"evidence that is not there":   {Status: "partial", Evidence: []string{"governance/audit.go#NoSuchThing"}},
		"evidence outside the repo":    {Status: "partial", Evidence: []string{"../x"}},
		"test with no passing result":  {Status: "partial", Evidence: []string{"SECURITY.md"}, Tests: []string{"governance:TestNope"}},
		"unknown status":               {Status: "compliant"},
	} {
		a.R2["3.3.8"] = c
		if _, _, err := build(root, a, passed, today); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	a.R2["3.3.8"] = original
	a.Exceptions = []exception{{Control: "3.3.8", Reason: "r", Owner: "o", Expires: "2026-12-01"}}
	if _, _, err := build(root, a, passed, today); err == nil {
		t.Error("an expired exception was accepted")
	}
}
