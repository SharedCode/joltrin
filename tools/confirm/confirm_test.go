package confirm

import (
	"os"
	"testing"
	"time"
)

func TestGivenIsForOneStepOfOneRunAndExpires(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s := &Store{Dir: t.TempDir(), Now: func() time.Time { return now }}
	if s.Given("w", "r", "s") {
		t.Fatal("nothing was given yet")
	}
	if err := s.Give("w", "r", "s"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		w, r, s string
		want    bool
	}{{"w", "r", "s", true}, {"x", "r", "s", false}, {"w", "x", "s", false}, {"w", "r", "x", false}} {
		if got := s.Given(c.w, c.r, c.s); got != c.want {
			t.Errorf("Given(%s, %s, %s) = %v", c.w, c.r, c.s, got)
		}
	}
	for _, c := range []struct {
		after time.Duration
		want  bool
	}{{TTL, true}, {TTL + time.Second, false}, {-time.Second, false}} {
		s.Now = func() time.Time { return now.Add(c.after) }
		if got := s.Given("w", "r", "s"); got != c.want {
			t.Errorf("%v later: %v", c.after, got)
		}
	}
	s.Now = func() time.Time { return now }
	if err := os.WriteFile(s.path("w", "r", "s"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.Given("w", "r", "s") {
		t.Error("a damaged file counted as a confirmation")
	}
	if (*Store)(nil).Given("w", "r", "s") || (*Store)(nil).Give("w", "r", "s") == nil {
		t.Error("no store must mean no confirmation")
	}
}
