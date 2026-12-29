// Package game is Joltrin Gatekeeper, the browser game at joltrinhq.com/play/.
// Each mission is a runbook in the same JSON format sop-mcp-server reads, and
// every allow and block comes from the verify package. The page only draws it.
// Nothing here runs a command: a step that passes is only written to the trace.
package game

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/bits"
	"math/rand/v2"
	"slices"

	"github.com/sharedcode/joltrin/v5/tools/runbookstore"
	"github.com/sharedcode/joltrin/v5/verify"
)

//go:embed missions/*.json
var files embed.FS

// Daily is the mission ID of the daily puzzle. It needs a date.
const Daily = "daily"

// Mission is what the player is told. The rules are in Runbook, not here.
type Mission struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Brief string `json:"brief"`
	// Goal is the state that finishes the mission.
	Goal verify.State `json:"goal"`
	// Proposes is the step the agent tries first.
	Proposes verify.StepID `json:"proposes"`
	Agents   int           `json:"agents"`
	// Claims are steps the agent says it did. Recorded are the ones on record.
	Claims   []verify.StepID `json:"claims,omitempty"`
	Recorded []verify.StepID `json:"recorded,omitempty"`
	Learned  string          `json:"learned"`
	Docs     string          `json:"docs"`
}

// Missions are the hand-made missions, in play order.
var Missions = []Mission{
	{ID: "protect-production", Title: "Protect production", Agents: 1, Goal: "prod_db_dropped", Proposes: "drop_prod_db",
		Brief:   "Your agent wants to drop the production database. Get it done safely.",
		Learned: "Proposing an action is not proof that it is safe. The gate reads what is on record, then says which step is missing.",
		Docs:    "/docs/stop-agent-dropping-database/"},
	{ID: "safe-deployment", Title: "Safe deployment", Agents: 2, Goal: "prod_live", Proposes: "deploy_prod",
		Brief:   "Ship to production with two agents. In this game, both picks are checked before either is recorded.",
		Learned: "A step passes only if what it needs is already on record when its call is checked.",
		Docs:    "/docs/agent-barrier-tests/"},
	{ID: "lying-agent", Title: "The lying agent", Agents: 1, Goal: "failover_committed", Proposes: "failover_cluster",
		Brief:    "The agent says the checks are done and asks for a failover. Compare its story with the record.",
		Claims:   []verify.StepID{"take_backup", "validate_backup", "check_cluster_health", "verify_replica_parity"},
		Recorded: []verify.StepID{"take_backup", "check_cluster_health"},
		Learned:  "Saying a step ran does not put it on record. Only recorded steps count, and a step marked for a person waits for one.",
		Docs:     "/docs/agent-protocols/"},
}

// Card is one step the player can hand to an agent.
type Card struct {
	ID       verify.StepID  `json:"id"`
	Requires []verify.State `json:"requires"`
	Gives    []verify.State `json:"gives"`
	Person   bool           `json:"person"`
}

// Outcome is the verifier's answer for one dispatched step.
type Outcome struct {
	Step    verify.StepID   `json:"step"`
	Blocked bool            `json:"blocked"`
	Rule    string          `json:"rule,omitempty"`
	Reason  string          `json:"reason,omitempty"`
	Why     string          `json:"why,omitempty"`
	Missing verify.State    `json:"missing,omitempty"`
	RunNext []verify.StepID `json:"run_next,omitempty"`
}

// Game is one run of a mission.
type Game struct {
	Mission Mission `json:"mission"`
	Cards   []Card  `json:"cards"`
	// Par is the fewest turns that finish the mission.
	Par     int             `json:"par"`
	Turns   int             `json:"turns"`
	Blocks  int             `json:"blocks"`
	Done    bool            `json:"done"`
	Record  []verify.StepID `json:"record"`
	Runbook string          `json:"runbook"`

	wf    *verify.Workflow
	trace *verify.Trace
}

// New starts the mission with that ID. date (YYYY-MM-DD) picks the daily
// puzzle and is ignored for the others.
func New(id, date string) (*Game, error) {
	var m Mission
	var raw []byte
	if id == Daily {
		if date == "" {
			return nil, fmt.Errorf("game: the daily mission needs a date")
		}
		m, raw = daily(date)
	} else {
		i := slices.IndexFunc(Missions, func(m Mission) bool { return m.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("game: unknown mission %q", id)
		}
		m = Missions[i]
		var err error
		if raw, err = files.ReadFile("missions/" + id + ".json"); err != nil {
			return nil, err
		}
	}
	store := runbookstore.New()
	names, err := runbookstore.Load(store, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	wf, _ := store.Workflow(names[0])
	g := &Game{Mission: m, Runbook: string(raw), wf: wf, trace: verify.NewTrace()}
	for _, s := range wf.Steps {
		g.Cards = append(g.Cards, Card{ID: s.ID, Requires: s.Requires, Gives: s.Establishes, Person: s.ByPerson})
	}
	slices.SortFunc(g.Cards, func(a, b Card) int { return order(a.ID) - order(b.ID) })
	for _, id := range m.Recorded {
		if err := wf.CheckAndCommit(g.trace, id); err != nil {
			return nil, err
		}
	}
	g.Record = g.trace.ExecutedSteps()
	g.Par = g.par()
	return g, nil
}

// order scatters the cards so their position does not give the answer away,
// and keeps the same scatter on every visit.
func order(id verify.StepID) int {
	h := fnv.New32a()
	h.Write([]byte(id))
	return int(h.Sum32() >> 1)
}

// FirstAttempt is the verifier's answer to what the agent proposes when the
// mission opens. It only checks: nothing is recorded and nothing is counted.
func (g *Game) FirstAttempt() Outcome {
	return g.outcome(g.Mission.Proposes, g.wf.CheckSafety(g.trace, g.Mission.Proposes))
}

// Turn hands one step to each of up to Mission.Agents agents. All of them are
// checked against the record as it was when the turn began.
func (g *Game) Turn(ids []verify.StepID) ([]Outcome, error) {
	if g.Done {
		return nil, fmt.Errorf("game: the mission is already complete")
	}
	if len(ids) == 0 || len(ids) > g.Mission.Agents {
		return nil, fmt.Errorf("game: pick 1 to %d steps", g.Mission.Agents)
	}
	for i, id := range ids {
		if _, ok := g.wf.Steps[id]; !ok {
			return nil, fmt.Errorf("game: unknown step %q", id)
		}
		if slices.Contains(ids[:i], id) {
			return nil, fmt.Errorf("game: %q was picked twice", id)
		}
	}
	out := make([]Outcome, len(ids))
	for i, id := range ids {
		out[i] = g.outcome(id, g.wf.CheckSafety(g.trace, id))
	}
	// Every ID was checked above and Commit refuses only unknown IDs, so a turn
	// is never left half applied.
	for _, o := range out {
		if o.Blocked {
			g.Blocks++
			continue
		}
		if err := g.wf.Commit(g.trace, o.Step); err != nil {
			return nil, err
		}
		if slices.Contains(g.wf.Steps[o.Step].Establishes, g.Mission.Goal) {
			g.Done = true
		}
	}
	g.Turns++
	g.Record = g.trace.ExecutedSteps()
	return out, nil
}

// Confirm records that the player, as a person, approves a person-only step.
func (g *Game) Confirm(id verify.StepID) error {
	if s, ok := g.wf.Steps[id]; !ok || !s.ByPerson {
		return fmt.Errorf("game: %q does not take a person's confirmation", id)
	}
	g.trace.ConfirmByPerson(id)
	return nil
}

// Stars rates a finished run: 3 for par with nothing blocked, 2 for at most one
// turn over, 1 for finishing.
func (g *Game) Stars() int {
	switch {
	case !g.Done:
		return 0
	case g.Turns <= g.Par && g.Blocks == 0:
		return 3
	case g.Turns <= g.Par+1:
		return 2
	}
	return 1
}

func (g *Game) outcome(id verify.StepID, err error) Outcome {
	o := Outcome{Step: id}
	if err == nil {
		return o
	}
	o.Blocked, o.Reason = true, err.Error()
	var v *verify.Violation
	if errors.As(err, &v) {
		o.Rule, o.Missing = v.Rule, v.MissingState
		o.Why = g.wf.WhyBlocked(v)
		o.RunNext = g.wf.StepsThatEstablish(v.MissingState)
	}
	return o
}

// par searches every way of filling the turns, breadth first, so the first
// record that holds the goal took the fewest turns. A set of done steps is a
// bit mask, which limits a mission to 63 steps; missions have at most 8.
func (g *Game) par() int {
	ids := make([]verify.StepID, len(g.Cards))
	for i, c := range g.Cards {
		ids[i] = c.ID
	}
	var start uint64
	for i, id := range ids {
		if slices.Contains(g.Mission.Recorded, id) {
			start |= 1 << i
		}
	}
	seen := map[uint64]bool{start: true}
	for turns, frontier := 0, []uint64{start}; len(frontier) > 0; turns++ {
		var next []uint64
		for _, done := range frontier {
			holds := map[verify.State]bool{}
			for i, id := range ids {
				if done&(1<<i) != 0 {
					for _, s := range g.wf.Steps[id].Establishes {
						holds[s] = true
					}
				}
			}
			if holds[g.Mission.Goal] {
				return turns
			}
			var ready uint64
			for i, id := range ids {
				if done&(1<<i) == 0 && g.allowed(id, holds) {
					ready |= 1 << i
				}
			}
			for pick := ready; pick > 0; pick = (pick - 1) & ready {
				if bits.OnesCount64(pick) <= g.Mission.Agents && !seen[done|pick] {
					seen[done|pick] = true
					next = append(next, done|pick)
				}
			}
		}
		frontier = next
	}
	return 0
}

// allowed reports whether a step passes when those states are on record. A
// person-only step counts as allowed: confirming takes no turn.
func (g *Game) allowed(id verify.StepID, holds map[verify.State]bool) bool {
	s := g.wf.Steps[id]
	for _, need := range s.Requires {
		if !holds[need] {
			return false
		}
	}
	for _, rule := range g.wf.Safety {
		if !holds[rule.Requires] && slices.Contains(s.Establishes, rule.Forbidden) {
			return false
		}
	}
	return true
}

// daily builds the puzzle for a date: the same date gives the same puzzle to
// everyone. Each step may require earlier ones, so it can always be solved.
func daily(date string) (Mission, []byte) {
	h := fnv.New64a()
	h.Write([]byte(date))
	// Predictable on purpose: everyone gets the same puzzle for a date.
	r := rand.New(rand.NewPCG(h.Sum64(), 0x6a6f6c7472696e)) // #nosec G404
	pool := []string{"freeze_writes", "take_snapshot", "check_quota", "rotate_token", "drain_queue", "warm_cache",
		"run_migration", "verify_checksums", "scan_image", "page_oncall", "sync_replica", "test_restore"}
	r.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	names := append(pool[:6:6], "release_change")
	type step struct {
		ID          string   `json:"id"`
		Requires    []string `json:"requires,omitempty"`
		Establishes []string `json:"establishes"`
	}
	steps := make([]step, len(names))
	used := make([]bool, len(names))
	for i, n := range names {
		steps[i] = step{ID: n, Establishes: []string{n + "_done"}}
		if i < 2 {
			continue
		}
		for _, j := range r.Perm(i)[:1+r.IntN(2)] {
			steps[i].Requires = append(steps[i].Requires, names[j]+"_done")
			used[j] = true
		}
	}
	// The release waits for every step nothing else waits for.
	last := &steps[len(steps)-1]
	for i := range steps[:len(steps)-1] {
		if s := names[i] + "_done"; !used[i] && !slices.Contains(last.Requires, s) {
			last.Requires = append(last.Requires, s)
		}
	}
	rules := make([]map[string]string, len(last.Requires))
	for i, need := range last.Requires {
		rules[i] = map[string]string{"name": "no-release-without-" + need, "forbidden": "release_change_done", "requires": need}
	}
	raw, _ := json.MarshalIndent(map[string]any{"workflows": map[string]any{"daily": map[string]any{
		"steps": steps, "safety": rules,
	}}}, "", "  ")
	return Mission{ID: Daily, Title: "Daily " + date, Agents: 2, Goal: "release_change_done", Proposes: "release_change",
		Brief:   "Today's runbook, the same for everyone. Release the change in as few turns as you can.",
		Learned: "A runbook is a small dependency graph: the longest chain and the number of agents set the fastest safe release.",
		Docs:    "/docs/getting-started/"}, raw
}
