package main

import (
	"os"
	"testing"

	"github.com/sharedcode/joltrin/v5/tools/confirm"
)

func TestGateUsesUpTheConfirmation(t *testing.T) {
	tempHome(t)
	rb, sd := gateSetup(t)
	book := `{"workflows":{"infra":{
 "steps":[{"id":"destroy","by":"person","establishes":["destroyed"]}]}}}`
	if err := os.WriteFile(rb, []byte(book), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := confirm.Default().Give("infra", "s1", "destroy"); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := gate(t, "--state-dir", sd, rb, "infra", "s1", "destroy"); code != 0 {
		t.Fatalf("confirmed step: code=%d %s", code, errOut)
	}
	if code, out, _ := gate(t, "--state-dir", sd, rb, "infra", "s1", "destroy"); code != 1 {
		t.Fatalf("one confirmation allowed two runs: code=%d %s", code, out)
	}
}
