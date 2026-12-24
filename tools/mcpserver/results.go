package mcpserver

import "github.com/sharedcode/joltrin/v5/verify"

// This file defines the structured (JSON) result shapes read_sop,
// validate_step, and execute_step return, and the tool output schemas
// mcp.WithOutputSchema derives from them (see server.go). A blocked or
// malformed call never returns a bare error string: it returns one of
// these, so a calling agent can branch on fields instead of parsing text,
// and always gets at least "what's missing" and "what would fix it," never
// just "no" or a flat 0/1 confidence with nothing behind it.
//
// A malformed request (unknown workflow or step) gets its own shape
// (UnknownWorkflowResult, UnknownStepResult) and is reported with
// CallToolResult.IsError true, since no precondition could ever make it
// succeed. A barrier block (BlockReason) is not an error: the request was
// well-formed and could succeed later once its precondition is met, so it
// is reported as a normal, non-error result with Safe/Executed false. This
// mirrors the distinction tools/a2aagent already draws between
// TaskStateFailed and TaskStateInputRequired for the same two cases.

// BlockReason explains why a step was not safe to execute: either its own
// precondition has not been established yet, or it would violate a named
// SafetyRule.
type BlockReason struct {
	// BlockedBy is "precondition" when the step's own Requires state hasn't
	// been established yet, or the name of the SafetyRule it would violate.
	BlockedBy string `json:"blocked_by" jsonschema_description:"'precondition' or the name of the violated safety rule."`
	// MissingState is the specific state that has not been established in
	// this trace yet.
	MissingState verify.State `json:"missing_state" jsonschema_description:"The state that must be established before this step is safe."`
	// Message is the human-readable form of the same fact, for logging or
	// display; agents should branch on the fields above, not parse this.
	Message string `json:"message" jsonschema_description:"Human-readable explanation of the block."`
	// Why explains what the check protects, so an agent learns the reason and
	// not only the refusal. It is built from the runbook, never from anything
	// an agent sent.
	Why string `json:"why,omitempty" jsonschema_description:"Why this check exists: what it protects and what has to be true first. Read it, it is the reason for the block."`
	// Lesson is what earlier runs learned about this same block, when the
	// server's memory is on and an earlier run was blocked here too.
	Lesson string `json:"lesson,omitempty" jsonschema_description:"Present when the server remembers earlier runs blocked here: how many, and the order that worked. Advisory."`
	// EstablishedBy lists every registered step whose Establishes includes
	// MissingState, so the caller has a concrete next action rather than
	// just the name of a gap. Empty if no step in this workflow establishes
	// it, which itself is useful evidence: the workflow may need a step
	// added, not just a different call order.
	EstablishedBy []verify.StepID `json:"established_by_steps,omitempty" jsonschema_description:"Steps that would establish missing_state, if any are registered."`
	// Attempts is how many times this step has been blocked for this reason
	// in this trace, counting this call. Two or more means the same call is
	// being repeated and will keep failing until the missing state exists.
	// Absent from validate_step, which never counts.
	Attempts int `json:"attempts,omitempty" jsonschema_description:"How many times this step has been blocked for this reason in this trace, including this call. 2 or more means retrying the same call will not help. Absent on validate_step."`
	// Next says what to do instead of retrying: run the steps in
	// established_by_steps, or stop and ask when no step can fix it.
	Next string `json:"next,omitempty" jsonschema_description:"'run_established_by_steps' when a registered step establishes missing_state, 'stop_and_ask' when none does. Replan; do not retry the blocked step with different parameters."`
}

// ValidateStepResult is validate_step's result for a well-formed request.
// Safe is always meaningful, and Reason is populated whenever Safe is false.
type ValidateStepResult struct {
	Safe   bool         `json:"safe" jsonschema_description:"True if the step is safe to execute right now."`
	Reason *BlockReason `json:"reason,omitempty" jsonschema_description:"Present only when safe is false."`
}

// ExecuteStepResult is execute_step's result for a well-formed request.
// Executed and Blocked are mutually exclusive and exhaustive: a blocked
// call never advances the trace, so Step and Trace are only meaningful
// when Executed is true, and Blocked is only present when it is false.
type ExecuteStepResult struct {
	Executed bool            `json:"executed" jsonschema_description:"True if the step ran and the trace advanced."`
	Step     string          `json:"step,omitempty" jsonschema_description:"The step ID that executed. Empty when executed is false."`
	Trace    []verify.StepID `json:"trace,omitempty" jsonschema_description:"Every step committed to this trace so far, in order, including this one. Empty when executed is false."`
	Blocked  *BlockReason    `json:"blocked,omitempty" jsonschema_description:"Present only when executed is false."`
	// WouldHaveBlocked is set only in observe mode, when the step ran even
	// though the barrier would have refused it.
	WouldHaveBlocked *BlockReason `json:"would_have_blocked,omitempty" jsonschema_description:"Present only in observe mode: the step ran, but enforcing mode would have blocked it for this reason."`
	// Replayed is true when idempotency_key was supplied and had already
	// been seen for this trace: the rest of the result is the original
	// outcome (success or blocked), not a fresh check. Always false when no
	// idempotency_key was given.
	Replayed bool `json:"replayed" jsonschema_description:"True if this call was a retry recognized by idempotency_key: the result is the original outcome, replayed, not a fresh check."`
	// Hint is present only when a blocked result is replayed. A replayed
	// block is the original answer, not a fresh check, so an agent that has
	// since run the steps it was missing needs a new idempotency_key to get
	// a real answer. The decision itself is unchanged.
	Hint string `json:"hint,omitempty" jsonschema_description:"Present only on a replayed blocked result: says the answer is the original one and to retry with a new idempotency_key after running the missing steps."`
}

// UnknownWorkflowResult is returned instead of a plain error when a caller
// names a workflow this server has never heard of: a typo or a guess, not
// something establishing a missing precondition could ever fix, so it gets
// the server's actual inventory back instead of just "no."
type UnknownWorkflowResult struct {
	Error     string   `json:"error" jsonschema_description:"Human-readable description of the problem."`
	Workflow  string   `json:"workflow" jsonschema_description:"The workflow name that was requested."`
	Available []string `json:"available_workflows" jsonschema_description:"Workflow names actually registered on this server, sorted. Empty means none are registered yet."`
}

// UnknownStepResult is returned instead of a plain error when workflow is
// real but step is not one of its registered steps: also a malformed
// request, not a barrier block, so it is never reported alongside a real
// precondition gap.
type UnknownStepResult struct {
	Error    string          `json:"error" jsonschema_description:"Human-readable description of the problem."`
	Workflow string          `json:"workflow" jsonschema_description:"The workflow the step was requested against."`
	Step     string          `json:"step" jsonschema_description:"The step ID that was requested."`
	Steps    []verify.StepID `json:"available_steps" jsonschema_description:"Step IDs actually registered on this workflow, sorted."`
}

// StepDescription is one step's preconditions and postconditions, as
// returned by read_sop.
type StepDescription struct {
	Requires    []verify.State `json:"requires" jsonschema_description:"States that must already be recorded in the trace before this step is safe to execute."`
	Establishes []verify.State `json:"establishes" jsonschema_description:"States this step records in the trace once it is executed."`
	By          string         `json:"by,omitempty" jsonschema_description:"Set to person when only a person can confirm this step. Ask them, do not try to confirm it yourself."`
}

// SafetyRuleDescription is one safety rule, as returned by read_sop.
type SafetyRuleDescription struct {
	Name      string       `json:"name" jsonschema_description:"Name of the safety rule. A blocked call reports this name in blocked_by."`
	Forbidden verify.State `json:"forbidden" jsonschema_description:"The state this rule guards: a step that would establish it is refused until the required state exists."`
	Requires  verify.State `json:"requires" jsonschema_description:"The state that must already be recorded before the forbidden state may be established."`
}

// WorkflowDescription is read_sop's result for a well-formed request: the
// full step graph and safety rules for one registered runbook.
type WorkflowDescription struct {
	Steps  map[string]StepDescription `json:"steps" jsonschema_description:"Every step in the runbook, keyed by step ID, with what each requires and establishes."`
	Safety []SafetyRuleDescription    `json:"safety" jsonschema_description:"The safety rules that refuse a step until the state it depends on is recorded."`
}

// KeyReusedResult is returned instead of a replay when an idempotency_key that
// was already used in this trace for one step is sent for a different step. A
// key names one call, so the server does not check or run the second step with
// it. The fix is a new key.
type KeyReusedResult struct {
	Error          string        `json:"error" jsonschema_description:"Human-readable description of the problem."`
	IdempotencyKey string        `json:"idempotency_key" jsonschema_description:"The key that was reused."`
	UsedForStep    verify.StepID `json:"used_for_step" jsonschema_description:"The step this key was first used for in this trace."`
	RequestedStep  verify.StepID `json:"requested_step" jsonschema_description:"The step the call asked for."`
}

// Lesson is one thing earlier runs on this server got blocked on. It is advice:
// the barrier still checks every call.
type Lesson struct {
	Workflow     string        `json:"workflow" jsonschema_description:"The runbook the block happened in."`
	Step         verify.StepID `json:"step" jsonschema_description:"The step that was blocked."`
	BlockedBy    string        `json:"blocked_by" jsonschema_description:"'precondition' or the name of the safety rule that blocked it."`
	MissingState verify.State  `json:"missing_state" jsonschema_description:"The state that was missing."`
	Runs         int           `json:"runs" jsonschema_description:"How many separate runs hit this block."`
	// RunFirst is the steps to run, in order, to establish MissingState. It is
	// omitted when the path is not clear, for example when two steps could
	// establish it.
	RunFirst      []verify.StepID `json:"run_first,omitempty" jsonschema_description:"Steps to run, in order, before this one. Omitted when the path is not clear."`
	EstablishedBy []verify.StepID `json:"established_by_steps,omitempty" jsonschema_description:"Steps that would establish the missing state."`
	Text          string          `json:"text" jsonschema_description:"The same lesson as one plain sentence."`
}

// RuleStat is how often one rule blocked runs of a runbook, and how many of
// those runs got past it.
type RuleStat struct {
	BlockedBy     string `json:"blocked_by" jsonschema_description:"'precondition' or the name of the safety rule."`
	BlockedRuns   int    `json:"blocked_runs" jsonschema_description:"How many runs this rule blocked at least once."`
	RecoveredRuns int    `json:"recovered_runs" jsonschema_description:"Of those runs, how many went on to run every step this rule had blocked."`
}

// WorkflowStats puts a runbook's blocks next to its run total. A rule that
// blocks most runs and is usually recovered from is being hit early and then
// followed, which points at ordering the agent could not see up front. A rule
// that blocks runs that rarely recover is stopping runs that did not finish
// the step. Neither says whether the rule is right.
type WorkflowStats struct {
	Workflow string     `json:"workflow" jsonschema_description:"The runbook."`
	Runs     int        `json:"runs" jsonschema_description:"How many runs called execute_step against this runbook."`
	Rules    []RuleStat `json:"rules" jsonschema_description:"Each rule that blocked a run, most runs first. Empty when nothing was blocked."`
}

// ReadLessonsResult is read_lessons' result.
type ReadLessonsResult struct {
	Lessons []Lesson        `json:"lessons" jsonschema_description:"What earlier runs got blocked on, most frequent first. Empty when nothing has been recorded."`
	Stats   []WorkflowStats `json:"stats" jsonschema_description:"Per runbook: how many runs there were and how many each rule blocked and recovered from. Empty when nothing has been recorded."`
}
