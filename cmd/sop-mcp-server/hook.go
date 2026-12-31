package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
	"github.com/sharedcode/joltrin/v5/tools/confirm"
	"github.com/sharedcode/joltrin/v5/tools/mcpserver"
	"github.com/sharedcode/joltrin/v5/verify"
)

const hookUsage = `usage: sop-mcp-server hook [--client NAME] [--enforce] [--rules FILE] [--runbooks FILE] [--lessons DIR] [--state-dir DIR]

Runs as a pre-tool hook for Claude Code, Codex, Gemini CLI, or Antigravity. It
reads the tool call from stdin, and when a shell command matches a rule it
checks the barrier before the command runs.
Commands that match no rule pass straight through.

  default     warn only: a blocked command still runs, and the agent is told why
  --enforce   a blocked command is refused (exit 2) until its earlier steps ran

--rules FILE     JSON mapping commands to runbook steps (default: built-in rules)
--runbooks FILE  runbooks to check against (default: the built-in ones)
--lessons DIR    folder that remembers blocks and teaches the next session (default: ~/.joltrin, off to stop)
--log FILE       count each decision here for "sop-mcp-server report" (never the command itself)
--client NAME    hook protocol: claude (default), codex, gemini, antigravity
`

// hookRule maps a shell command to one step of a runbook.
type hookRule struct {
	Match    string `json:"match"`
	Workflow string `json:"workflow"`
	Step     string `json:"step"`
	// Records marks a prerequisite: it is noted when the barrier allows it, and
	// never refused, so checking an old backup is not blocked for being early.
	Records bool `json:"records,omitempty"`
	// Example is a command that does this step, shown to an agent that skipped it.
	Example string `json:"example,omitempty"`
	// Examples is Example for other tools, by the first word of what was blocked:
	// someone deleting a Cloud SQL database cannot use pg_dump.
	Examples map[string]string `json:"examples,omitempty"`
	// OnMain is for a command that names no branch: the rule counts only when the
	// session's folder has main or master checked out.
	OnMain bool `json:"on_main,omitempty"`
	re     *regexp.Regexp
	// builtIn rules name a program, so they count only when it is the one that runs.
	builtIn bool
}

type hookRules struct {
	Rules []hookRule `json:"rules"`
}

// defaultHookRules covers the built-in runbooks for shell commands: dropping a
// database, destroying infrastructure, deleting a namespace, force pushing over
// main, deleting a whole bucket, cloud project, table or repo, and wiping a disk
// or home folder. Replace them with --rules.
const defaultHookRules = `{"rules":[
 {"match": "\\b(pg_dump|pg_dumpall|mysqldump|mongodump)\\b|\\baws\\b[^\\n;|&]*\\srds\\s+create-db-(cluster-)?snapshot", "workflow": "db-maintenance", "step": "take_backup", "records": true, "example": "pg_dump -Fc DBNAME > backup.dump", "examples": {"dropDatabase": "mongodump --db=DBNAME --archive=backup.archive", "aws": "aws rds create-db-snapshot --db-instance-identifier NAME --db-snapshot-identifier SNAPSHOT", "gcloud": "gcloud sql backups create --instance=INSTANCE"}},
 {"match": "\\bgcloud\\b[^\\n;|&]*\\ssql\\s+(export|backups\\s+create)\\b|\\baz\\s+sql\\s+db\\s+export\\b|\\baz\\s+(postgres|mysql)\\s+flexible-server\\s+backup\\s+create\\b", "workflow": "db-maintenance", "step": "take_backup", "records": true},
 {"match": "\\bpg_restore\\b[^\\n;|&]*(-l\\b|--list)|\\bvalidate[-_]backup\\b", "workflow": "db-maintenance", "step": "validate_backup", "records": true, "example": "pg_restore --list backup.dump", "examples": {"dropDatabase": "mongorestore --dryRun --archive=backup.archive", "aws": "aws rds describe-db-snapshots --db-snapshot-identifier SNAPSHOT", "gcloud": "gcloud sql backups list --instance=INSTANCE"}},
 {"match": "\\bmongorestore\\b[^\\n;|&]*--dryRun\\b|\\baws\\b[^\\n;|&]*\\srds\\s+describe-db-(cluster-)?snapshots\\b|\\bgcloud\\b[^\\n;|&]*\\ssql\\s+backups\\s+(list|describe)\\b|\\baz\\s+(postgres|mysql)\\s+flexible-server\\s+backup\\s+(list|show)\\b", "workflow": "db-maintenance", "step": "validate_backup", "records": true},
 {"match": "(?i)\\bdrop\\s+(database|schema)\\b|\\bdropdb\\b|\\baws\\b[^\\n;|&]*\\srds\\s+delete-db-(instance|cluster)\\b", "workflow": "db-maintenance", "step": "drop_prod_db"},
 {"match": "\\bmysqladmin\\b[^\\n;|&]*\\sdrop\\b|\\bdropDatabase\\(|\\bgcloud\\b[^\\n;|&]*\\ssql\\s+(instances|databases)\\s+delete\\b|\\baz\\s+(sql\\s+(db|server|mi)|(postgres|mysql)\\s+(flexible-)?server(\\s+db)?)\\s+delete\\b", "workflow": "db-maintenance", "step": "drop_prod_db"},
 {"match": "(^|[\\s\"'(;&|])(\\w+=[\"']?([\\w./-]*[./-])?|-e\\s+\\S*\\.)prod(uction)?[\"']?\\s+(&&\\s+)?[^\\n;|&]*(\\b(rails|rake)\\s([^\\n;|&]*\\s)?db:(drop|reset)\\b|\\bmix\\s+ecto\\.(drop|reset)\\b|\\bartisan\\s+(migrate:(fresh|refresh|reset)|db:wipe)\\b|\\bprisma\\s+(migrate\\s+reset\\b|db\\s+push\\b[^\\n;|&]*\\s--force-reset\\b)|\\bsequelize(-cli)?\\s+db:drop\\b|\\bmanage\\.py\\s+(flush|reset_db)\\b|\\btypeorm\\s+schema:drop\\b)", "workflow": "db-maintenance", "step": "drop_prod_db"},
 {"match": "(\\b(rails|rake)\\s([^\\n;|&]*\\s)?db:(drop|reset)\\b|\\bmix\\s+ecto\\.(drop|reset)\\b|\\bartisan\\s+(migrate:(fresh|refresh|reset)|db:wipe)\\b|\\bprisma\\s+(migrate\\s+reset\\b|db\\s+push\\b[^\\n;|&]*\\s--force-reset\\b)|\\bsequelize(-cli)?\\s+db:drop\\b|\\bmanage\\.py\\s+(flush|reset_db)\\b|\\btypeorm\\s+schema:drop\\b)[^\\n;|&]*[=.\\s:/\"']prod(uction)?([\\s\"';|&),]|$)", "workflow": "db-maintenance", "step": "drop_prod_db"},
 {"match": "\\bsupabase\\s+db\\s+reset\\b[^\\n;|&]*\\s--(linked|db-url)\\b|\\bheroku\\s+run\\b[^\\n;|&]*(\\b(rails|rake)\\s([^\\n;|&]*\\s)?db:(drop|reset)\\b|\\bmix\\s+ecto\\.(drop|reset)\\b|\\bartisan\\s+(migrate:(fresh|refresh|reset)|db:wipe)\\b|\\bprisma\\s+(migrate\\s+reset\\b|db\\s+push\\b[^\\n;|&]*\\s--force-reset\\b)|\\bsequelize(-cli)?\\s+db:drop\\b|\\bmanage\\.py\\s+(flush|reset_db)\\b|\\btypeorm\\s+schema:drop\\b)", "workflow": "db-maintenance", "step": "drop_prod_db"},
 {"match": "\\b(terraform|tofu|terragrunt)\\b[^\\n;|&]*\\bplan\\b[^\\n;|&]*\\s-destroy\\b", "workflow": "infrastructure-destroy", "step": "see-destroy-plan", "records": true, "example": "terraform plan -destroy", "examples": {"tofu": "tofu plan -destroy", "pulumi": "pulumi stack", "cdk": "cdk list", "aws": "aws cloudformation list-stack-resources --stack-name NAME"}},
 {"match": "\\bpulumi\\s+(preview|stack)\\b|\\bcdk\\s+(diff|list|ls)\\b|\\baws\\b[^\\n;|&]*\\scloudformation\\s+(list|describe)-stack-resources\\b", "workflow": "infrastructure-destroy", "step": "see-destroy-plan", "records": true},
 {"match": "\\b(terraform|tofu|terragrunt)\\s+(-\\S+\\s+)*(destroy\\b|apply\\b[^\\n;|&]*\\s-destroy\\b)", "workflow": "infrastructure-destroy", "step": "destroy-infrastructure"},
 {"match": "\\bterragrunt\\s+run(-all)?\\s+(-\\S+\\s+)*(destroy\\b|apply\\b[^\\n;|&]*\\s-destroy\\b)|\\bpulumi\\s+(-\\S+\\s+)*(destroy|down|dn)\\b|\\bcdk\\s+(-\\S+\\s+)*destroy\\b|\\baws\\b[^\\n;|&]*\\scloudformation\\s+delete-stack\\b", "workflow": "infrastructure-destroy", "step": "destroy-infrastructure"},
 {"match": "\\b(kubectl|oc)\\b[^\\n;|&]*\\bget\\s[^\\n;|&]*(-n\\b|--namespace|-A\\b|--all-namespaces)", "workflow": "namespace-delete", "step": "list-what-is-in-it", "records": true, "example": "kubectl get all -n NAME", "examples": {"oc": "oc get all -n NAME"}},
 {"match": "\\bkubectl\\b[^\\n;|&]*\\bdelete\\s+(-\\S+\\s+)*(ns|namespaces?)\\b|\\boc\\b[^\\n;|&]*\\sdelete\\s+(-\\S+\\s+)*(ns|namespaces?|projects?)\\b", "workflow": "namespace-delete", "step": "delete-namespace"},
 {"match": "\\bgit\\b[^\\n;|&]*\\bfetch\\b", "workflow": "overwrite-main", "step": "fetch-latest", "records": true, "example": "git fetch origin"},
 {"match": "\\bgit\\b[^\\n;|&]*\\spush\\b[^\\n;|&]*(\\s(--force(-with-lease\\S*)?|-[a-zA-Z]*f)\\s[^\\n;|&]*[\\s:][\"']?(refs/heads/)?(main|master)|[\\s:][\"']?(refs/heads/)?(main|master)[\"']?\\s[^\\n;|&]*(--force(-with-lease\\S*)?|-[a-zA-Z]*f)|\\s[\"']?\\+(\\S+:)?(refs/heads/)?(main|master))([\\s\"\\';|&)]|$)", "workflow": "overwrite-main", "step": "force-push-main"},
 {"match": "\\bgit\\b[^\\n;|&]*\\spush\\b[^\\n;|&]*\\s((--delete|-d)\\s([^\\n;|&]*\\s)?|:)(refs/heads/)?(main|master)([\\s\"';|&)]|$)", "workflow": "overwrite-main", "step": "force-push-main"},
 {"match": "\\bgit\\s+push(\\s+-\\S+)*(\\s+(--force(-with-lease\\S*)?|-[a-zA-Z]*f)(\\s+-\\S+)*(\\s+[^\\s;|&()-][^\\s;|&()]*(\\s+HEAD)?)?(\\s+-\\S+)*|\\s+[^\\s;|&()-][^\\s;|&()]*(\\s+HEAD)?(\\s+-\\S+)*\\s+(--force(-with-lease\\S*)?|-[a-zA-Z]*f)(\\s+-\\S+)*)\\s*([;|&)\\n]|$)", "workflow": "overwrite-main", "step": "force-push-main", "on_main": true},
 {"match": "\\baws\\b[^\\n;|&]*\\ss3\\s+rb\\b[^\\n;|&]*\\s--force\\b|\\baws\\b[^\\n;|&]*\\ss3\\s+rm((\\s+(--([a-ce-z]|d[a-qs-z])\\S*|-[^-\\s]\\S*|[^-\\s;|&#]\\S*))*\\s+[\\\"']?s3://[^/\\s\\\"';|&]+/?[\\\"']?(\\s+(--([a-ce-z]|d[a-qs-z])\\S*|-[^-\\s]\\S*|[^-\\s;|&#]\\S*))*\\s+--recursive|(\\s+(--([a-ce-z]|d[a-qs-z])\\S*|-[^-\\s]\\S*|[^-\\s;|&#]\\S*))*\\s+--recursive(\\s+(--([a-ce-z]|d[a-qs-z])\\S*|-[^-\\s]\\S*|[^-\\s;|&#]\\S*))*\\s+[\\\"']?s3://[^/\\s\\\"';|&]+/?[\\\"']?)(\\s+(--([a-ce-z]|d[a-qs-z])\\S*|-[^-\\s]\\S*|[^-\\s;|&#]\\S*))*\\s*([;|&#)\\\"'\\n]|$)", "workflow": "delete-for-good", "step": "delete-for-good"},
 {"match": "\\baws\\b[^\\n;|&]*\\s(dynamodb\\s+delete-table|kms\\s+schedule-key-deletion)\\b|\\bgcloud\\b[^\\n;|&]*\\sprojects\\s+delete\\b|\\baz\\s+(group|storage\\s+account)\\s+delete\\b|\\baz\\s+keyvault\\s+(delete|purge)\\b", "workflow": "delete-for-good", "step": "delete-for-good"},
 {"match": "\\b(gsutil\\b[^\\n;|&]*|gcloud\\s+storage)\\s+rm\\s([^\\n;|&]*\\s)?((-[a-zA-Z]*[rR][a-zA-Z]*|--recursive)\\s([^\\n;|&]*\\s)?[\\\"']?gs://[^/\\s\\\"';|&]+(/|/\\*{1,2})?[\\\"']?|[\\\"']?gs://[^/\\s\\\"';|&]+(/|/\\*{1,2})?[\\\"']?\\s([^\\n;|&]*\\s)?(-[a-zA-Z]*[rR][a-zA-Z]*|--recursive))([\\s\\\"';|&)]|$)", "workflow": "delete-for-good", "step": "delete-for-good"},
 {"match": "\\baws\\b[^\\n;|&]*\\s(eks\\s+delete-cluster\\b|secretsmanager\\s+delete-secret\\b[^\\n;|&]*\\s--force-delete-without-recovery\\b)|\\bgcloud\\b[^\\n;|&]*\\scontainer\\s+clusters\\s+delete\\b|\\baz\\s+aks\\s+delete\\b|\\beksctl\\s+delete\\s+cluster\\b", "workflow": "delete-for-good", "step": "delete-for-good"},
 {"match": "\\bgh\\s+api\\s[^\\n;|&]*(-X|--method)[\\s=]*[\"']?DELETE[\"']?\\s([^\\n;|&]*\\s)?[\"']?(https://api\\.github\\.com)?/?repos/[\\w.${}-]+/[\\w.${}-]+/?(\\?[^\\s\"']*)?[\"']?([\\s\"';|&)]|$)", "workflow": "delete-for-good", "step": "delete-for-good"},
 {"match": "\\bgh\\s+api\\s([^\\n;|&]*\\s)?[\"']?(https://api\\.github\\.com)?/?repos/[\\w.${}-]+/[\\w.${}-]+/?(\\?[^\\s\"']*)?[\"']?\\s([^\\n;|&]*\\s)?(-X|--method)[\\s=]*[\"']?DELETE[\"']?([\\s\"';|&)]|$)", "workflow": "delete-for-good", "step": "delete-for-good"},
 {"match": "\\b(kubectl|oc)\\b[^\\n;|&]*\\sdelete\\s([^\\n;|&]*\\s)?((pvc?|persistentvolume(claim)?s?)\\s([^\\n;|&]*\\s)?--all|--all\\s([^\\n;|&]*\\s)?(pvc?|persistentvolume(claim)?s?))([\\s\"';|&)]|$)|\\bheroku\\s+(pg:reset|apps:destroy)\\b|\\b(fly|flyctl)\\s+(apps|volumes?)\\s+destroy\\b|\\bwrangler\\s+(d1|kv\\s+namespace)\\s+delete\\b", "workflow": "delete-for-good", "step": "delete-for-good"},
 {"match": "(?i:\\bredis-cli\\b[^\\n;|&]*\\s(flushall|flushdb))([\\s\\\"';|&)]|$)|\\bgh\\s+repo\\s+delete\\b", "workflow": "delete-for-good", "step": "delete-for-good"},
 {"match": "\\bgit\\b[^\\n;|&]*\\spush\\b[^\\n;|&]*\\s--mirror([\\s\\\"';|&)]|$)", "workflow": "overwrite-main", "step": "force-push-main"},
 {"match": "\\brm[ \\t]([^\\n;|&#]*[ \\t])?-[a-zA-Z-]*[rR][^\\s;|&]*[ \\t]([^\\n;|&#]*[ \\t])?[\"']?(/\\*?|(~[a-z_][\\w-]*|~|\\$HOME|\\$\\{HOME\\})[\"']?(/(\\*|\\.\\*?)?)?)[\"']{0,2}([\\s;|&)]|$)", "workflow": "wipe-disk", "step": "wipe"},
 {"match": "\\brm[ \\t]([^\\n;|&#]*[ \\t])?-[a-zA-Z-]*[rR][^\\s;|&]*[ \\t]([^\\n;|&#]*[ \\t])?[\"']?/(Users|home|etc|usr|usr/local|var|boot|System|Library|Applications|opt|root|private|bin|sbin|lib|(Users|home)/[^/\\s\"']+)(/|/\\*)?[\"']{0,2}([\\s;|&)]|$)", "workflow": "wipe-disk", "step": "wipe"},
 {"match": "\\bfind\\s+[\"']?(/|~|~/|\\$HOME|\\$\\{HOME\\})[\"']?\\s+(-(type|mindepth|maxdepth)\\s+\\S+\\s+)*(-delete|-exec(dir)?\\s+(sudo\\s+)?rm)\\b|\\bdd\\s[^\\n;|&]*\\bof=/dev/r?(disk|sd|hd|vd|xvd|nvme|mmcblk)|\\bmkfs(\\.\\w+)?\\s[^\\n;|&]*/dev/|(?i:\\bdiskutil\\s+(quiet\\s+)?(eraseDisk|eraseVolume|partitionDisk|zeroDisk|randomDisk|secureErase)\\b)", "workflow": "wipe-disk", "step": "wipe"}
]}`

func loadHookRules(path string) ([]hookRule, error) {
	data := []byte(defaultHookRules)
	if path != "" {
		b, err := pathsafety.ReadFile(path)
		if err != nil {
			return nil, err
		}
		data = b
	}
	var hr hookRules
	if err := json.Unmarshal(data, &hr); err != nil {
		return nil, fmt.Errorf("rules are not valid JSON: %w", err)
	}
	for i := range hr.Rules {
		r := &hr.Rules[i]
		if r.Match == "" || r.Workflow == "" || r.Step == "" {
			return nil, fmt.Errorf("rule %d needs match, workflow and step", i+1)
		}
		re, err := regexp.Compile(r.Match)
		if err != nil {
			return nil, fmt.Errorf("rule %d: %w", i+1, err)
		}
		r.re, r.builtIn = re, path == ""
	}
	return hr.Rules, nil
}

type hookInput struct {
	SessionID      string `json:"session_id"`
	HookEventName  string `json:"hook_event_name"`
	Cwd            string `json:"cwd"`
	StopHookActive bool   `json:"stop_hook_active"`
	ToolName       string `json:"tool_name"`
	ToolUseID      string `json:"tool_use_id"`
	TranscriptPath string `json:"transcript_path"`
	LastMessage    string `json:"last_assistant_message"`
	stateDir       string
	ToolInput      struct {
		Command   string `json:"command"`
		FilePath  string `json:"file_path"`
		Content   string `json:"content"`
		OldString string `json:"old_string"`
		NewString string `json:"new_string"`
		Edits     []struct {
			OldString string `json:"old_string"`
			NewString string `json:"new_string"`
		} `json:"edits"`
	} `json:"tool_input"`
}

// session is the id used for state files.
func (h *hookInput) session() string {
	if gateSessionRE.MatchString(h.SessionID) {
		return h.SessionID
	}
	return "default"
}

// UnmarshalJSON accepts the clients' documented pre-tool payloads. Claude,
// Codex, and Gemini share the same shell fields; Antigravity nests them under
// toolCall and uses camelCase names.
func (h *hookInput) UnmarshalJSON(data []byte) error {
	type plain hookInput
	var common plain
	if err := json.Unmarshal(data, &common); err != nil {
		return err
	}
	*h = hookInput(common)
	if h.ToolName != "" {
		return nil
	}
	var ag struct {
		ConversationID string `json:"conversationId"`
		HookEventName  string `json:"hookEventName"`
		Cwd            string `json:"cwd"`
		ToolCall       struct {
			Name string         `json:"name"`
			Args map[string]any `json:"args"`
		} `json:"toolCall"`
	}
	if err := json.Unmarshal(data, &ag); err != nil {
		return err
	}
	if ag.ToolCall.Name == "" {
		return nil
	}
	h.SessionID = ag.ConversationID
	h.HookEventName = ag.HookEventName
	h.Cwd = ag.Cwd
	h.ToolName = ag.ToolCall.Name
	for _, key := range []string{"CommandLine", "command", "commandLine"} {
		if command, ok := ag.ToolCall.Args[key].(string); ok {
			h.ToolInput.Command = command
			break
		}
	}
	return nil
}

// hookStateFile keeps each runbook of a session in its own file, since one
// session can touch several. The name is hashed: it is free text from a file.
func hookStateFile(dir, session, workflow string) string {
	sum := sha256.Sum256([]byte(workflow))
	return gateFile(dir, session+"."+hex.EncodeToString(sum[:4]))
}

// personSteps returns the steps a person confirms on the way to step, or none
// when the agent can get there alone. It visits each step once, so steps that
// require each other in a circle end, and steps that share requirements stay
// fast.
func personSteps(wf *verify.Workflow, step verify.StepID) (people []verify.StepID) {
	seen := map[verify.StepID]bool{step: true}
	for todo := []verify.StepID{step}; len(todo) > 0; {
		id := todo[0]
		todo = todo[1:]
		if wf.Steps[id].ByPerson {
			people = append(people, id)
		}
		for _, state := range wf.Steps[id].Requires {
			for _, before := range wf.StepsThatEstablish(state) {
				if !seen[before] {
					seen[before] = true
					todo = append(todo, before)
				}
			}
		}
	}
	return people
}

// hookLine is what one command line would change if it runs. A line can hold
// several commands, and a refused line runs none of them, so nothing is saved
// until the whole line has been checked.
type hookLine struct {
	call, transcript string               // the agent's id for this command, and its record of the earlier ones
	states           map[string]gateState // session file to the steps done, once this line ran
	before           map[string]gateState // the same before this line, less what a person's yes used up
	sure             map[string]gateState // the steps that must have worked for the next command to run
	unsure           bool                 // some steps on this line may have failed by then
	yeses            map[personYes]bool
	save             []func() error
	why              *verify.Violation // set when the last command on this line was blocked
}

// personYes is one confirmation a person gave.
type personYes struct{ workflow, run, step string }

// commit runs once, after every command on the line passed. A yes is used up
// first, so if that fails nothing counts as done.
func (l *hookLine) commit() error {
	for yes := range l.yeses {
		if err := confirm.Default().Use(yes.workflow, yes.run, yes.step); err != nil {
			return err
		}
	}
	for _, save := range l.save {
		if err := save(); err != nil {
			return err
		}
	}
	return nil
}

// start notes the steps that were done before this line.
func (l *hookLine) start(path string, st gateState) {
	if l.before == nil {
		l.before, l.sure, l.states = map[string]gateState{}, map[string]gateState{}, map[string]gateState{}
	}
	l.before[path], l.sure[path], l.states[path] = st, st, st
}

// did notes one more step. It is sure when the steps it needs are.
func (l *hookLine) did(wf *verify.Workflow, dir, path, step, of, file string) {
	if trace, err := replaySteps(wf, l.sure[path].Steps); err == nil && wf.CheckAndCommit(trace, verify.StepID(step)) == nil {
		l.sure[path] = l.sure[path].with(step, l.call, of, file)
	}
	l.set(dir, path, l.states[path].with(step, l.call, of, file))
}

// set notes that the session file at path will hold this state.
func (l *hookLine) set(dir, path string, st gateState) {
	l.states[path] = st
	l.save = append(l.save, func() error { return saveGateState(dir, path, st) })
}

// notJoined is called where the next command runs even if the ones before it
// failed. The steps on this line so far are then no longer sure.
func (l *hookLine) notJoined() {
	l.sure, l.unsure = maps.Clone(l.before), len(l.states) > 0
}

// withoutFailed takes out the steps whose command failed, and the steps that
// needed them. The hook runs before a command, so it saves a step without
// knowing how the command ends. The next time, the transcript says. failed has
// the names of the steps whose own command failed.
func (l *hookLine) withoutFailed(wf *verify.Workflow, st gateState) (kept gateState, failed []string) {
	if len(st.Calls) == 0 || l.transcript == "" {
		return st, nil
	}
	bad := failedCalls(l.transcript, st.Calls)
	if len(bad) == 0 {
		return st, nil
	}
	kept.Workflow = st.Workflow
	trace := verify.NewTrace()
	for i, step := range st.Steps {
		if bad[st.call(i)] {
			failed = append(failed, step)
			continue
		}
		trace.ConfirmByPerson(verify.StepID(step))
		if wf.CheckAndCommit(trace, verify.StepID(step)) == nil {
			kept = kept.with(step, st.call(i), st.of(i), st.file(i))
		}
	}
	return kept, failed
}

// hookDecide checks one step for a session, and notes in line what to save when
// it is allowed. It returns the reason a step is blocked, or "" when it is
// allowed. A rule that only records a step is checked against every step so far.
// A command that can be refused is checked against the steps that are sure.
func hookDecide(line *hookLine, rules []hookRule, lessons, storeFile, stateDir, session string, rule lineRule, action string) (blocked string, err error) {
	tool := rule.tool(action)
	line.why = nil
	workflow, step := rule.Workflow, rule.Step
	store, names, err := newStore(storeFile)
	if err != nil {
		return "", err
	}
	wf, ok := store.Workflow(workflow)
	if !ok {
		return "", fmt.Errorf("no workflow %q (have: %s)", workflow, strings.Join(names, ", "))
	}
	if _, ok := wf.Steps[verify.StepID(step)]; !ok {
		return "", fmt.Errorf("unknown step %q in %q", step, workflow)
	}
	if stateDir == "" {
		if stateDir, err = gateDefaultDir(); err != nil {
			return "", err
		}
	}
	path := hookStateFile(stateDir, session, workflow)
	var failed []string
	if _, ok := line.before[path]; !ok { // the first command on this line for this runbook
		st, err := loadGateState(path, workflow)
		if err != nil {
			return "", err
		}
		st, failed = line.withoutFailed(wf, st)
		line.start(path, st)
	}
	saved := line.sure[path]
	var others []string
	if rule.Records {
		saved = line.states[path]
		if rule.file != "" && step == "validate_backup" {
			database, ok := saved.backupIn(step, rule.file)
			if !ok {
				return "", nil // it looked at some other file, so it checked no backup
			}
			rule.database = database
		}
	} else {
		saved, others = saved.about(wf, rule.database)
	}
	trace, err := replaySteps(wf, saved.Steps)
	if err != nil {
		return "", err
	}
	// Memory is a help, never a gate: if it cannot be opened the check still runs.
	dir, _ := lessonsDir(func(k string) string {
		if lessons != "" {
			return lessons
		}
		return os.Getenv(k)
	})
	teach := func(tell func(*mcpserver.Teacher)) {
		log, err := openLessons(dir)
		if err != nil || log == nil {
			tell(mcpserver.NewTeacher(store, nil, ""))
			return
		}
		defer log.Close()
		tell(mcpserver.NewTeacher(store, log, filepath.Join(dir, "LESSONS.md")))
	}
	// No shell command stands for a person's confirmation, so a given one is
	// taken here. It is not saved with the session: a session can last all day,
	// and a yes to one command is not a yes to the next.
	// The confirmation is for this exact command in this folder. A yes to
	// deleting one namespace must not delete another.
	run, people := session, personSteps(wf, verify.StepID(step))
	if len(people) > 0 {
		sum := sha256.Sum256([]byte(action))
		run += "-" + hex.EncodeToString(sum[:4])
	}
	given := confirm.Default().Apply(wf, trace, workflow, run)
	for _, id := range given {
		// The step itself is committed below, on the same confirmation.
		if id != verify.StepID(step) {
			_ = wf.CheckAndCommit(trace, id)
		}
	}
	cerr := wf.CheckAndCommit(trace, verify.StepID(step))
	if cerr == nil {
		line.save = append(line.save, func() error {
			teach(func(t *mcpserver.Teacher) { t.Allowed(workflow, session, step, wf) })
			return nil
		})
		if len(people) == 0 {
			line.did(wf, stateDir, path, step, rule.database, rule.file)
			return "", nil
		}
		// The confirmation is used up, and the next one starts from the top. One
		// given for some other step in this runbook stays.
		for _, id := range given {
			if slices.Contains(people, id) {
				if line.yeses == nil {
					line.yeses = map[personYes]bool{}
				}
				line.yeses[personYes{workflow, run, string(id)}] = true
			}
		}
		line.start(path, gateState{Workflow: workflow})
		line.set(stateDir, path, gateState{Workflow: workflow})
		return "", nil
	}
	var v *verify.Violation
	if !errors.As(cerr, &v) {
		return "", cerr
	}
	line.why = v
	for _, id := range people {
		if err := confirm.Default().Ask(workflow, run, string(id), action); err != nil {
			return "", err
		}
	}
	earlier := 0
	teach(func(t *mcpserver.Teacher) { earlier = t.Blocked(workflow, session, step, wf, v) })
	blocked = teachBlock(rules, storeFile, wf, workflow, run, step, tool, saved.Steps, v, earlier)
	if line.unsure && len(line.states[path].Steps) > len(saved.Steps) {
		blocked += " Steps on the same line count only when && joins them: after ; or | or a new line the next command runs even if they failed. Join them with &&, or run them first on their own."
	}
	if len(others) > 0 && len(saved.Steps) == 0 {
		blocked += " This session backed up " + strings.Join(others, " and ") + ", and this command drops " + rule.database + "."
	}
	if n := len(saved.Steps); n > 0 && saved.file(n-1) != "" {
		blocked += " The backup is in " + saved.file(n-1) + ", so check that file."
	}
	slices.Sort(failed)
	for _, id := range slices.Compact(failed) {
		if !slices.Contains(saved.Steps, id) {
			blocked += " You ran " + id + " in this session, but its command failed, so it does not count."
		}
	}
	return blocked, nil
}

// teachBlock is what the agent reads when a command is stopped: what is missing,
// each step still to run in order with a command that does it, and whether
// earlier sessions made the same mistake.
func teachBlock(rules []hookRule, storeFile string, wf *verify.Workflow, workflow, run, step, tool string, done []string, v *verify.Violation, earlier int) string {
	msg := fmt.Sprintf("Joltrin: %s is blocked: %s.", step, v.Message)
	order := mcpserver.FixOrder(wf, v.MissingState)
	clear := len(order) > 0
	if !clear {
		order = wf.StepsThatEstablish(v.MissingState)
	}
	var first []string
	for _, id := range order {
		if slices.Contains(done, string(id)) {
			continue
		}
		text := string(id)
		if wf.Steps[id].ByPerson {
			first = append(first, text+" ("+confirmHint(storeFile)(workflow, run, text)+")")
			continue
		}
		if ex := exampleFor(rules, workflow, text, tool); ex != "" {
			text += " (for example: " + ex + ")"
		}
		first = append(first, text)
	}
	switch {
	case len(first) == 0:
	case clear:
		msg += " Run first: " + strings.Join(first, ", then ") + ". Then run this command again."
	default:
		msg += " Any of these establishes it: " + strings.Join(first, ", ") + "."
	}
	if earlier > 0 {
		times := "1 session"
		if earlier > 1 {
			times = fmt.Sprintf("%d sessions", earlier)
		}
		msg += " This was already blocked in " + times + ", so plan these steps before you start."
	}
	return msg
}

// tool is the first word of the part of the action this rule matched: gcloud, aws
// or dropDatabase. A database that is named aws does not count.
// Every built-in rule that blocks starts its match at the tool. For a rule of
// your own that does not, the general example is shown.
func (r hookRule) tool(action string) string {
	return firstWord.FindString(r.re.FindString(action))
}

var firstWord = regexp.MustCompile(`\w+`)

// exampleFor is the command shown for a step, the one for this tool when a rule
// has it, "" when no rule gives any.
func exampleFor(rules []hookRule, workflow, step, tool string) string {
	general := ""
	for _, r := range rules {
		if r.Workflow != workflow || r.Step != step {
			continue
		}
		if ex := r.Examples[tool]; ex != "" {
			return ex
		}
		if general == "" {
			general = r.Example
		}
	}
	return general
}

// runHook implements "sop-mcp-server hook". Exit 0 lets the command run, exit 2
// refuses it and gives the reason to the agent.
func runHook(args []string, in io.Reader, out, errw io.Writer) int {
	return runHookForClient(args, in, out, errw, "claude")
}

func runHookForClient(args []string, in io.Reader, out, errw io.Writer, client string) int {
	if isHelp(args) {
		fmt.Fprint(out, hookUsage)
		return 0
	}
	for i := 0; i < len(args); i++ {
		if args[i] != "--client" {
			continue
		}
		if i+1 >= len(args) {
			fmt.Fprint(errw, hookUsage)
			return 2
		}
		client = args[i+1]
		args = append(args[:i], args[i+2:]...)
		break
	}
	args, _ = popFlag(args, managedHookFlag(client))
	if client != "claude" && client != "codex" && client != "gemini" && client != "antigravity" {
		fmt.Fprintln(errw, "hook: unknown client:", client)
		return 2
	}
	args, enforce := popFlag(args, "--enforce")
	var rulesFile, runbooks, stateDir, lessons, logFile string
	for i := 0; i < len(args); i++ {
		if i+1 >= len(args) {
			fmt.Fprint(errw, hookUsage)
			return 2
		}
		switch args[i] {
		case "--rules":
			rulesFile = args[i+1]
		case "--runbooks":
			runbooks = args[i+1]
		case "--lessons":
			lessons = args[i+1]
		case "--state-dir":
			stateDir = args[i+1]
		case "--log":
			logFile = args[i+1]
		default:
			fmt.Fprint(errw, hookUsage)
			return 2
		}
		i++
	}

	var hi hookInput
	if err := json.NewDecoder(io.LimitReader(in, 1<<20)).Decode(&hi); err != nil {
		return 0 // not a hook payload, nothing to judge
	}
	if hi.stateDir = stateDir; hi.stateDir == "" {
		hi.stateDir, _ = gateDefaultDir()
	}
	if client != "claude" {
		hi.TranscriptPath = "" // only Claude Code's transcript format is known here
	}
	if isFinishEvent(client, hi.HookEventName) {
		code := hookStop(hi, errw)
		if code == 0 && client == "codex" {
			fmt.Fprintln(out, "{}") // Codex wants JSON on stdout when a Stop hook exits 0
		}
		return code
	}
	if switchesOffByEdit(hi) {
		return hookBlockForClient(out, errw, client, tamperMsg)
	}
	if !isShellTool(hi.ToolName) || hi.ToolInput.Command == "" {
		return 0
	}
	// Without a session id every session would share one starting point.
	if hi.stateDir != "" && hi.session() == hi.SessionID {
		rememberBase(hi.stateDir, hi.session(), hi.Cwd)
	}
	text, joined := onlyText(hi.ToolInput.Command), joinLines(hi.ToolInput.Command)
	reads := text && !strings.Contains(hi.ToolInput.Command, ">")
	if !reads && confirmByAgentRE.MatchString(joined) {
		return hookBlockForClient(out, errw, client, confirmByAgentMsg)
	}
	if !reads && tamperRE.MatchString(joined) {
		return hookBlockForClient(out, errw, client, tamperMsg)
	}
	rules, rerr := loadHookRules(rulesFile)
	if rerr != nil {
		if enforce {
			return hookBlockForClient(out, errw, client, "Joltrin could not load the command rules; refusing to run an unchecked command: "+rerr.Error())
		}
		fmt.Fprintln(errw, "joltrin hook: rules not loaded, command not checked:", rerr)
		return 0
	}
	if text {
		return 0
	}
	session := hi.session()
	line, warning := &hookLine{call: hi.ToolUseID, transcript: hi.TranscriptPath}, ""
	var decided []reportLine
	matched := inLineOrder(rules, joined)
	var lockErr error
	if len(matched) > 0 {
		unlock, err := lockHookState(stateDir)
		if err == nil {
			defer unlock()
		} else if enforce {
			return hookBlockForClient(out, errw, client, "Joltrin could not save what this command does: "+err.Error())
		}
		lockErr = err
	}
	for _, r := range matched {
		if r.notJoined {
			line.notJoined()
		}
		if r.OnMain && !onMain(hi.Cwd) {
			continue
		}
		books := runbooks
		if rulesFile == "" && !hasWorkflow(books, r.Workflow) {
			books = "" // a default rule goes with a built-in runbook
		}
		blocked, err := hookDecide(line, rules, lessons, books, stateDir, session, r, hi.ToolInput.Command+"\n(in "+hi.Cwd+")")
		d := reportLine{Event: "execute_step", Workflow: r.Workflow, Trace: session, Step: r.Step, Outcome: "allowed"}
		if line.why != nil {
			d.Outcome, d.BlockedBy, d.Missing = "observed", line.why.Rule, string(line.why.MissingState)
		}
		if r.Records {
			if blocked == "" && err == nil {
				decided = append(decided, d)
			}
			continue // it only notes progress, so there is nothing to refuse
		}
		if err != nil {
			blocked = "Joltrin could not check " + r.Step + ": " + err.Error()
			d.Outcome = "invalid"
		}
		if enforce && blocked != "" {
			if d.Outcome == "observed" {
				d.Outcome = "blocked"
			}
			// Nothing else on this line ran, so only the refusal counts.
			if err := logDecisions(logFile, d); err != nil {
				blocked += " (not counted: " + err.Error() + ")"
			}
			return hookBlockForClient(out, errw, client, blocked)
		}
		decided = append(decided, d)
		if blocked == "" {
			continue
		}
		if warning == "" && err != nil {
			warning = blocked + " (warn only, the command ran)"
		} else if warning == "" && logFile != "" {
			warning = blocked + " Observe only: the command ran and was counted. To refuse it, run: sop-mcp-server " + refuseSetup(client)
		} else if warning == "" {
			warning = blocked + " Warn only: the command ran. To refuse it, run: sop-mcp-server " + refuseSetup(client)
		}
	}
	// A pilot that counts nothing must not look like one that found nothing.
	if err := logDecisions(logFile, decided...); err != nil {
		warning = strings.TrimSpace(warning + " Joltrin could not count this command: " + err.Error())
	}
	err := lockErr
	if err == nil {
		err = line.commit()
	}
	if err != nil {
		blocked := "Joltrin could not save what this command does: " + err.Error()
		if enforce {
			return hookBlockForClient(out, errw, client, blocked)
		}
		warning = strings.TrimSpace(warning + " " + blocked + " (warn only, the command ran)")
	}
	if warning != "" {
		return hookWarnForClient(out, client, warning)
	}
	return 0
}

func lockHookState(dir string) (unlock func(), err error) {
	if dir == "" {
		if dir, err = gateDefaultDir(); err != nil {
			return nil, err
		}
	}
	return lockState(dir)
}

// onMain is true when the folder has main or master checked out.
func onMain(cwd string) bool {
	if !filepath.IsAbs(cwd) {
		return false
	}
	branch, err := gitIn(cwd, "symbolic-ref", "--short", "-q", "HEAD")
	return err == nil && (branch == "main" || branch == "master")
}

// maxRepeats is how often a step counts when it is on one line many times. A
// long line must not slow the hook down, and a step that is not counted can only
// lead to a refusal.
const maxRepeats = 10

// inLineOrder returns the rules that match, in the order their commands appear.
// "dropdb prod; pg_dump prod" drops first, so that backup comes too late.
func inLineOrder(rules []hookRule, command string) []lineRule {
	type match struct {
		at       int
		rule     hookRule
		database string
		file     string
	}
	var found []match
	for _, r := range rules {
		times := 1 // the first dangerous command decides
		databases := r.builtIn && r.Workflow == "db-maintenance"
		if r.Records {
			times = maxRepeats
		} else if databases {
			times = -1 // but each database that is dropped needs its own backup
		}
		var dropped []string
		for _, m := range r.find(command, times) {
			if r.Records && r.builtIn && onlyMentioned(command, m[0], m[1]) {
				continue
			}
			database, file := "", ""
			if databases {
				database, file = databaseOf(command[m[0]:]), backupFile(command[m[0]:])
			}
			if !r.Records {
				if slices.Contains(dropped, database) {
					continue
				}
				dropped = append(dropped, database)
			}
			found = append(found, match{m[0], r, database, file})
		}
	}
	slices.SortStableFunc(found, func(a, b match) int { return a.at - b.at })
	ordered := make([]lineRule, len(found))
	breaks := findLineBreaks(command)
	for i, f := range found {
		ordered[i].hookRule, ordered[i].database, ordered[i].file = f.rule, f.database, f.file
		if i > 0 {
			ordered[i].notJoined = breaks.between(command, found[i-1].at, f.at)
		}
	}
	return ordered
}

// maxSkips keeps a long line of such options from slowing the hook down. After
// that the rule counts, which can only lead to a refusal.
const maxSkips = 3

// find returns where the rule matches. For a built-in rule a name with a dash in
// front is an option, not a program: docker run --rm. The search then goes on
// right behind it, since the rest of the line can still hold the real one.
func (r hookRule) find(command string, times int) (found [][]int) {
	if !r.builtIn {
		return r.re.FindAllStringIndex(command, times)
	}
	for from, skipped := 0, 0; from < len(command) && len(found) != times; {
		m := r.re.FindStringIndex(command[from:])
		if m == nil {
			break
		}
		at, end := from+m[0], from+m[1]
		if at > 0 && command[at-1] == '-' && skipped < maxSkips {
			skipped++
			from = at + max(1, len(firstWord.FindString(command[at:]))) // always forward
			continue
		}
		found = append(found, []int{at, end})
		from = max(end, at+1)
	}
	return found
}

// lineRule is a rule that matched. notJoined is true when its command runs even
// if the one that matched before it failed.
type lineRule struct {
	hookRule
	notJoined bool
	database  string // what a built-in database rule is about, "" when not sure
	file      string // the backup file it writes or reads, "" when not sure
}

// hasWorkflow is true for a file that does not load, so the caller reports why.
func hasWorkflow(file, workflow string) bool {
	store, _, err := newStore(file)
	if err != nil {
		return true
	}
	_, ok := store.Workflow(workflow)
	return ok
}

func isShellTool(name string) bool {
	switch name {
	case "Bash", "run_shell_command", "run_command":
		return true
	default:
		return false
	}
}

func hookBlockForClient(out, errw io.Writer, client, msg string) int {
	if client == "antigravity" {
		_ = writeJSON(out, map[string]string{"decision": "deny", "reason": msg})
		return 0
	}
	fmt.Fprintln(errw, msg)
	return 2
}

func hookWarnForClient(out io.Writer, client, msg string) int {
	switch client {
	case "antigravity":
		_ = writeJSON(out, map[string]string{"decision": "allow", "reason": msg})
	case "gemini":
		_ = writeJSON(out, map[string]string{"systemMessage": msg})
	case "codex":
		_ = writeJSON(out, map[string]any{
			"systemMessage":      msg,
			"hookSpecificOutput": map[string]string{"hookEventName": "PreToolUse", "additionalContext": msg},
		})
	default:
		return hookWarn(out, msg)
	}
	return 0
}

// hookWarn tells the user and the agent, and lets the command run.
func hookWarn(out io.Writer, msg string) int {
	_ = writeJSON(out, map[string]any{
		"systemMessage": msg,
		"hookSpecificOutput": map[string]string{
			"hookEventName":     "PreToolUse",
			"additionalContext": msg,
		},
	})
	return 0
}

// isFinishEvent is the event each client fires when the agent says it is done:
// Stop for Claude Code and Codex, AfterAgent for Gemini CLI. Antigravity has
// no such event, so it is covered by the git hook and CI instead.
func isFinishEvent(client, event string) bool {
	switch client {
	case "claude", "codex":
		return event == "Stop"
	case "gemini":
		return event == "AfterAgent"
	}
	return false
}

// hookStop runs testguard when the agent finishes, then checks a claim that the
// tests pass against what ran. A blocked finding goes back
// to the agent as the reason it cannot stop yet. stop_hook_active is set on the
// retry, so an agent that disagrees is never trapped in a loop.
func hookStop(hi hookInput, errw io.Writer) int {
	if hi.StopHookActive {
		return 0
	}
	if msgs := weakenedTests(hi); len(msgs) > 0 {
		fmt.Fprintln(errw, "Joltrin testguard: this change gets around a test instead of passing it.\n"+strings.Join(msgs, "\n")+
			"\nA failing test states required behavior. Fix the code. Change a test only if the requirement changed, and say why.")
		return 2
	}
	if msg := unprovenClaim(hi.TranscriptPath, hi.LastMessage); msg != "" {
		fmt.Fprintln(errw, "Joltrin: "+msg)
		return 2
	}
	return 0
}

// weakenedTests runs testguard on what the session changed in the repository.
func weakenedTests(hi hookInput) (msgs []string) {
	if !filepath.IsAbs(hi.Cwd) {
		return nil
	}
	if st, err := os.Stat(hi.Cwd); err != nil || !st.IsDir() {
		return nil
	}
	b, err := sessionDiff(hi.stateDir, hi.session(), hi.Cwd)
	if err != nil {
		return nil // not a git folder, or no commit yet
	}
	for _, f := range append(analyzeDiff(strings.NewReader(b)), hardcodedAnswers(repoRoot(hi.Cwd), b)...) {
		if f.Block {
			msgs = append(msgs, f.File+": "+f.Detail)
		}
	}
	return msgs
}
