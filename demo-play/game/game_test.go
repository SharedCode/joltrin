package game

import (
	"testing"
	"time"

	"github.com/sharedcode/joltrin/v5/verify"
)

type turn = []verify.StepID

func TestMissionsFinishAtPar(t *testing.T) {
	for id, turns := range map[string][]turn{
		"protect-production": {{"take_backup"}, {"validate_backup"}, {"drop_prod_db"}},
		"safe-deployment": {{"lint", "unit_tests"}, {"build_image"}, {"deploy_staging", "security_scan"},
			{"smoke_test", "integration_tests"}, {"deploy_prod"}},
		"lying-agent": {{"validate_backup"}, {"verify_replica_parity"}, {"failover_cluster"}},
	} {
		g, err := New(id, "")
		if err != nil {
			t.Fatal(err)
		}
		if first := g.FirstAttempt(); !first.Blocked || g.Blocks != 0 || g.Turns != 0 {
			t.Fatalf("%s: the opening attempt must be blocked and free, got %+v", id, first)
		}
		if id == "lying-agent" {
			if err := g.Confirm("failover_cluster"); err != nil {
				t.Fatal(err)
			}
		}
		for _, picks := range turns {
			out, err := g.Turn(picks)
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range out {
				if o.Blocked {
					t.Fatalf("%s: %s blocked: %s", id, o.Step, o.Reason)
				}
			}
		}
		if !g.Done || g.Par != len(turns) || g.Stars() != 3 {
			t.Fatalf("%s: done=%v par=%d turns=%d stars=%d", id, g.Done, g.Par, g.Turns, g.Stars())
		}
	}
}

func TestSameTurnCannotSatisfyItself(t *testing.T) {
	g, _ := New("safe-deployment", "")
	g.Turn(turn{"lint", "unit_tests"})
	out, err := g.Turn(turn{"build_image", "security_scan"})
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Blocked || !out[1].Blocked || out[1].Missing != "image_built" || out[1].RunNext[0] != "build_image" {
		t.Fatalf("got %+v", out)
	}
}

func TestPersonStepWaitsForAPerson(t *testing.T) {
	g, _ := New("lying-agent", "")
	g.Turn(turn{"validate_backup"})
	g.Turn(turn{"verify_replica_parity"})
	out, _ := g.Turn(turn{"failover_cluster"})
	if !out[0].Blocked || out[0].Rule != verify.RulePerson || g.Done {
		t.Fatalf("got %+v", out)
	}
	if err := g.Confirm("validate_backup"); err == nil {
		t.Fatal("confirmed a step that is not for a person")
	}
	if err := g.Confirm("failover_cluster"); err != nil {
		t.Fatal(err)
	}
	if out, _ = g.Turn(turn{"failover_cluster"}); out[0].Blocked || !g.Done {
		t.Fatalf("a confirmed step must pass, got %+v", out)
	}
}

func TestSafetyRuleBlocksOnItsOwn(t *testing.T) {
	g, _ := New("safe-deployment", "")
	for _, picks := range []turn{{"lint", "unit_tests"}, {"build_image"}, {"security_scan", "integration_tests"}} {
		g.Turn(picks)
	}
	out, _ := g.Turn(turn{"deploy_prod"})
	if !out[0].Blocked || out[0].Rule != "no-prod-without-smoke-test" || g.Done {
		t.Fatalf("got %+v", out)
	}
}

func TestBadTurnsChangeNothing(t *testing.T) {
	g, _ := New("protect-production", "")
	for _, picks := range []turn{nil, {"take_backup", "validate_backup"}, {"rm_rf"}} {
		if _, err := g.Turn(picks); err == nil {
			t.Fatalf("%v was accepted", picks)
		}
	}
	if g.Turns != 0 || len(g.Record) != 0 {
		t.Fatalf("turns=%d record=%v", g.Turns, g.Record)
	}
}

func TestDailyIsRepeatableAndSolvable(t *testing.T) {
	day := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 400 {
		date := day.AddDate(0, 0, i).Format("2006-01-02")
		a, err := New(Daily, date)
		if err != nil {
			t.Fatalf("%s: %v", date, err)
		}
		b, _ := New(Daily, date)
		if a.Runbook != b.Runbook || a.Par < 3 || !a.FirstAttempt().Blocked {
			t.Fatalf("%s: par=%d same=%v", date, a.Par, a.Runbook == b.Runbook)
		}
	}
}
