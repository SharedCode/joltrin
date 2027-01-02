# Agent protocols: MCP, A2A, and the verification barrier

Joltrin runbooks are reachable from two agent protocols, [Model Context Protocol](https://modelcontextprotocol.io/) and [Agent2Agent](https://a2a-protocol.org/), both gated by the same safety-and-reachability check before a step is allowed to commit. Real, tested code (`verify`, `tools/mcpserver`, `tools/a2aagent`; a run with a real agent is recorded in [AGENT_BARRIER_TESTS.md](AGENT_BARRIER_TESTS.md)), not a diagram of an idea; see [MCP, A2A, and the Verification Engine](MCP_A2A_AND_VERIFICATION_ENGINE.md) for the full audit and design writeup.

<p align="center">
  <img src="assets/mcp-a2a-architecture.svg" alt="An MCP client and an A2A orchestrator each reach a separate protocol server, both backed by the same tools/runbookstore.Store and gated by the same verify safety check before a step commits" width="900" />
</p>

**Try the barrier yourself, live: [joltrinhq.com/agents](https://joltrinhq.com/agents/).** GitHub Pages can't run a real MCP or A2A network server (no backend), so this page runs the actual `verify` check compiled to WASM, wired to buttons instead of protocol calls, the same logic those servers call before committing a step. Click "Drop Prod DB" first and watch it block; the trace persists to OPFS, so a reload picks up where you left off. This is a real recording of that page, not a mockup:

<p align="center">
  <img src="assets/agent-barrier-demo.gif" alt="Real browser recording of the live agent verification barrier demo: dropping the database is blocked until backup and validation steps actually commit, then the same drop is allowed" width="900" />
</p>

The same scenario also runs as a terminal program, `examples/verify_barrier`, and the servers themselves are one command away:

<p align="center">
  <img src="assets/ltl-barrier.gif" alt="Real terminal recording of verify blocking a database drop until a backup is validated, then allowing it once the precondition is actually met" width="760" />
</p>

```bash
# Run the barrier demo yourself
go run ./examples/verify_barrier

# Serve the same runbook over MCP (stdio)
# Note: this speaks JSON-RPC over stdin/stdout for an MCP client (Claude
# Desktop, an SDK, etc). Run bare in a terminal, it'll print "Parse error"
# for every line you type, since your keystrokes aren't valid JSON-RPC -
# that's expected, not a bug. Point an MCP client at this command instead.
go run ./cmd/sop-mcp-server

# Serve it over A2A instead, then fetch its agent card
go run ./cmd/sop-a2a-agent &
curl localhost:8087/.well-known/agent-card.json

# Claude has no native A2A client, so bridge the two: sop-a2a-bridge
# resolves the agent card above and re-exposes execute_step as an MCP tool
go run ./cmd/sop-a2a-bridge -agent-url http://localhost:8087
```

## Wiring `sop-mcp-server` into Claude

`cmd/sop-mcp-server` speaks JSON-RPC over stdio and evaluates the barrier policies below (`verify`'s `CheckSafety`) before `execute_step` is allowed to commit; a blocked step comes back as `input-required`, not a crash. Point either Claude client at the command:

**Claude Desktop** (`claude_desktop_config.json`, stdio transport):

```json
{
  "mcpServers": {
    "joltrin": {
      "command": "go",
      "args": ["run", "./cmd/sop-mcp-server"],
      "cwd": "/absolute/path/to/joltrin"
    }
  }
}
```

Swap `"command"/"args"` for a prebuilt binary once you've run `go build -o sop-mcp-server ./cmd/sop-mcp-server`:

```json
{
  "mcpServers": {
    "joltrin": {
      "command": "/absolute/path/to/joltrin/sop-mcp-server"
    }
  }
}
```

**Claude Code** (CLI):

```bash
claude mcp add --transport stdio joltrin -- go run ./cmd/sop-mcp-server
```

## Other desktop apps

Claude Desktop can open the [Mac](https://github.com/SharedCode/joltrin/releases/latest/download/joltrin-mcpb-darwin.mcpb), [Windows](https://github.com/SharedCode/joltrin/releases/latest/download/joltrin-mcpb-win32.mcpb) or [Linux](https://github.com/SharedCode/joltrin/releases/latest/download/joltrin-mcpb-linux.mcpb) bundle. The apps below start the server the install script puts in `~/.joltrin/bin`. Use the full path, because a desktop app may not read `~`.

| App | How to add it | Vendor docs |
|---|---|---|
| ChatGPT | Shares `~/.codex/config.toml` with the Codex CLI. Or Settings, MCP servers, Add server, STDIO | [OpenAI](https://developers.openai.com/codex/mcp) |
| GitHub Copilot | `copilot mcp add joltrin -- PATH`, or Customize, MCP in the app | [GitHub](https://docs.github.com/en/copilot/how-tos/github-copilot-app/customize-github-copilot-app) |
| LM Studio | Program tab, Install, Edit mcp.json, same `mcpServers` format as above | [LM Studio](https://lmstudio.ai/docs/app/mcp) |
| Gemini for Mac | Customize, Connectors, Add custom app, Local MCP | in the app |
| OpenCode | A `local` server in `~/.config/opencode/opencode.json`. Versions 1 and 2 use different formats | [OpenCode](https://opencode.ai/docs/mcp-servers) |
| goose | Add a `stdio` extension | [goose](https://goose-docs.ai/docs/getting-started/using-extensions) |
| Jan | The + in the MCP settings, path as the command | [Jan](https://www.jan.ai/docs/desktop/mcp) |
| Perplexity for Mac | Not possible yet, it takes remote servers only | [Perplexity](https://www.perplexity.ai/help-center/en/articles/11502712-local-and-remote-mcps-for-perplexity) |

ChatGPT, GitHub Copilot and OpenCode 1.17 were checked with a real registration. The other rows follow the vendor's docs or menus and were not run here.

## Wiring `sop-a2a-agent` into Claude (via `sop-a2a-bridge`)

Claude doesn't speak A2A natively, MCP is the protocol its clients actually implement, so reaching an A2A agent means bridging the two, not writing an A2A client into Claude itself. `tools/a2abridge` is that bridge: an MCP server that resolves a running `sop-a2a-agent`'s card and re-exposes its `execute_step` skill as an MCP tool of the same name, translating each call into a real A2A task delegation over the wire and translating the resulting task state (`completed` / `input-required` / `failed`) back into an MCP tool result. It's built on the official `a2aclient` SDK package, not a hand-rolled JSON-RPC client, and it's covered by its own integration tests (`tools/a2abridge/bridge_test.go`) that drive the full MCP -> bridge -> real A2A wire protocol -> executor round trip, including the blocked, allowed, and remote-failure paths.

Start the agent, then point the bridge at it:

```bash
go run ./cmd/sop-a2a-agent &
go run ./cmd/sop-a2a-bridge -agent-url http://localhost:8087
```

**Claude Desktop:**

```json
{
  "mcpServers": {
    "joltrin-a2a": {
      "command": "go",
      "args": ["run", "./cmd/sop-a2a-bridge", "-agent-url", "http://localhost:8087"],
      "cwd": "/absolute/path/to/joltrin"
    }
  }
}
```

**Claude Code** (CLI):

```bash
claude mcp add --transport stdio joltrin-a2a -- go run ./cmd/sop-a2a-bridge -agent-url http://localhost:8087
```

## Barrier policies `verify` enforces

`verify` is a general-purpose explicit-state precondition/postcondition graph (`Step`, `SafetyRule`, `ReachabilityRule` in `verify/verify.go`) with no built-in notion of databases, clusters, or money. Every state is an opaque string, so a barrier policy for any category of risky action is defined the same way: name the states that must hold, name the step that establishes the dangerous one, and let `CheckSafety` gate it. This repo ships three concrete runbooks in `tools/runbookstore` built on that same generic mechanism, one per risky-action category, plus the generic out-of-order rejection that applies to all of them:

- **Destructive operations** (`DBMaintenanceWorkflow`, e.g. dropping a database): `drop_prod_db` requires `backup_validated`, which only `validate_backup` establishes after `take_backup`. A `SafetyRule` (`no-drop-without-validated-backup`) names the barrier explicitly, and a `ReachabilityRule` guarantees `rollback_complete` stays reachable even after the drop.
- **Resource & topology mutations** (`ClusterTopologyWorkflow`, e.g. draining a node, failing over a cluster): `drain_node` and `failover_cluster` both require `replica_parity_verified`, which requires `health_check_passed` first. Reinstating the node or cluster (`topology_rollback_complete`) stays reachable from every state in the graph, including after a worker is terminated post-drain.
- **Financial / ledger-mutating actions** (`LedgerTransferWorkflow`, e.g. balance updates, account transfers): `commit_transfer` requires `zero_sum_verified`, which only `verify_zero_sum_invariant` establishes after balances are mutated inside a `transaction_serialized` scope (`begin_serializable_transaction` -> `snapshot_balances` -> `apply_debit_credit`). Reversal (`ledger_rollback_complete`) stays reachable both before and after commit.
- **Unverified / out-of-order execution**: this is the same mechanism underlying all three, not a separate check. `CheckSafety` rejects any step whose `Requires` states haven't been established yet in the current `Trace`, and rejects any step that would establish a `Forbidden` state without its paired `Requires` state already holding. An agent (or a client bug) trying to call `drain_node` or `commit_transfer` before its preconditions land gets a named, actionable violation back, never a silent no-op.

Only `DBMaintenanceWorkflow` is registered by the example binaries (`cmd/sop-mcp-server`, `cmd/sop-a2a-agent`) today; `ClusterTopologyWorkflow` and `LedgerTransferWorkflow` are available in `tools/runbookstore` (with tests in `tools/runbookstore/examples_test.go`) as worked examples of modeling the other two categories on the same engine. Register them with `store.RegisterWorkflow` in your own server to serve them.

What this checker is, precisely, matters more than what it sounds like it might be: explicit-state safety and reachability checking over a finite workflow graph, the "P is preceded by Q" precedence pattern from Dwyer/Avrunin/Corbett's property specification patterns (ICSE 1999), not general-purpose LTL/CTL model checking. No formula parser, no Büchi automata, no neural component translating natural language into the graph today. The full accounting of what's built versus proposed is in the linked doc, not summarized rosily here.

## Command hooks for other agents

The MCP barrier only checks operations an agent sends through `execute_step`. Plain `sop-mcp-server setup` also adds a hook that checks matching shell commands before they run in Claude Code, Codex and Gemini CLI. Antigravity needs its flag. The flags also add the hook to one agent only:

```bash
sop-mcp-server setup --codex-hook
sop-mcp-server setup --gemini-hook
sop-mcp-server setup --antigravity-hook
```

Each command writes to that client's user hook configuration and keeps unrelated entries. A matching command is refused until its steps ran. When the steps are on one line, join them with `&&`: after `;`, `|` or a new line the next command runs even if they failed, so they do not count for it. In Claude Code a step whose command failed does not count: the hook reads how it ended from the session transcript on your machine. The other agents do not send one, so there a failed backup still counts as a step. With `--warn` it is reported but still runs. With `--observe` it still runs and is counted, see [Try it without blocking anything](#try-it-without-blocking-anything). Built-in rules cover dropping a database (also through `aws rds`, `gcloud sql` and `az`), destroying infrastructure (`terraform`, `terragrunt`, `pulumi`, `cdk`, CloudFormation), deleting a Kubernetes namespace, force pushing over main or deleting it, deleting a whole S3 or Google Cloud Storage bucket, Google Cloud project, Azure resource group, DynamoDB table or GitHub repo, flushing Redis, and wiping a disk, home or system folder. They do not cover `DROP TABLE`, `TRUNCATE`, deleting part of a bucket, removing Docker volumes or a bare `git push -f` on a branch other than main, which are normal work in many projects; those and other commands need matching rules and steps in your own files, supplied with `--rules FILE` and `--runbooks FILE`. Codex hook entries need review and trust in [`/hooks`](https://learn.chatgpt.com/docs/hooks). Antigravity hooks may need enabling under Customizations > Hooks. Restart Gemini CLI after changing its settings. See the current [Gemini CLI hook reference](https://github.com/google-gemini/gemini-cli/blob/main/docs/hooks/reference.md) and [Antigravity hook reference](https://antigravity.google/docs/hooks/?app=antigravity-ide-&tab=ide) for their input and block behavior.

The hook only inspects shell command text that the client passes to its shell tool. It does not detect whether the user's natural-language request actually authorized a command. It does not cover direct file edits, actions in other MCP servers, scripts after launch, obfuscated commands, or OS path-resolution surprises. Use platform permissions and sandboxing as well. A user-submitted [Gemini CLI report](https://github.com/google-gemini/gemini-cli/issues/16595) describes an attempted deletion after the prompt "list files"; a [Codex report](https://github.com/openai/codex/issues/42355) describes `git clean` removing an ignored parent directory; a [Claude Code report](https://github.com/anthropics/claude-code/issues/24210) describes an attempted deletion after an ambiguous message, and another reports [an unrequested database drop](https://github.com/anthropics/claude-code/issues/45463); an [Antigravity CLI report](https://github.com/google-antigravity/antigravity-cli/issues/459) describes recursive deletion after a Windows reserved-name path. These are user reports, not independently reproduced results. They illustrate why command-level rules should be narrow and paired with the client's own controls.

### Try it without blocking anything

For a pilot, see what Joltrin would have refused before it refuses anything:

```sh
sop-mcp-server setup --observe   # risky commands still run, and are counted
sop-mcp-server report            # after a week or two: what would have been refused
sop-mcp-server setup             # start refusing
```

The counts are in `~/.joltrin/decisions.log` on your machine. Each line has the time, the session id, the runbook step and the rule. The command itself is not saved. The agent is still told what it skipped. Two things still stop an agent during a pilot: testguard when it finishes, and trying to switch Joltrin off.

This covers Claude Code, Codex and Gemini CLI. For Antigravity, add `--antigravity-hook` to the first and last command.

### An agent cannot switch it off

The hook refuses an agent that tries to turn Joltrin off instead of fixing what was blocked: `setup --warn`, `--observe`, `--no-hook` or `--enforce=false`, `uninstall`, removing the `joltrin` MCP server, deleting `~/.joltrin`, overwriting the settings that hold the hook, or an edit in Claude Code that takes it out. You can do all of these yourself in a terminal.

It also refuses removing the installed program, copying over the settings, or setting `disableAllHooks`. An edit in Claude Code is judged by what the settings would say after it: fewer hooks, a hook that only warns or all hooks off is refused.

It reads commands and edits, so a script that does the same is not seen. If you need that, keep the settings in a file the agent's user cannot write, such as [Claude Code managed settings](https://code.claude.com/docs/en/settings).

### The barrier is optional

Joltrin only stands in front of what you list. Over MCP it checks the steps an agent sends through `execute_step`. In the hook, a shell command that matches no rule passes straight through, and with `--warn` even a matching one only warns. If you give an agent no tool that can drop a database or delete a table, there is nothing for the barrier to guard, and it stays out of the way. Whether to add it, and where, is your call as the developer.

## Run the server with memory and your own runbooks

### Let the server remember what blocked

Memory is on from the first run. The server and the command hook record each block once per run in `~/.joltrin`, and the server tells the next agent when it connects. It also keeps a short `LESSONS.md` there that you can add to a `CLAUDE.md` (`@~/.joltrin/LESSONS.md`) or point an `AGENTS.md` at.

To use another folder, or to turn memory off:

```bash
"$HOME/.joltrin/bin/sop-mcp-server" setup --apply --lessons /path/to/folder
"$HOME/.joltrin/bin/sop-mcp-server" setup --apply --lessons off
```

This sets `SOP_LESSONS_DIR`, which Claude Code and Codex support. For the Gemini CLI, set that variable in its settings file. The `http` server is shared by a team, so its memory stays off until you set the variable. The log holds step names, state names and hashed run ids, not your commands or data.

A blocked `execute_step` also carries the matching lesson in `lesson`, next to `why`, so the agent learns the reason and the order that worked at the moment it is refused. Agents can also ask for the full list with the `read_lessons` tool, which exists only while memory is on. That helps with clients that do not show a server's startup instructions to the model, which the Gemini CLI did not in my test.

`read_lessons` also reports, per runbook, how many runs called `execute_step` and, for each rule, how many runs it blocked and how many of those went on to run every step it had blocked. A rule that blocks many runs and is usually recovered from is being hit early and then followed. A rule that blocks runs that rarely recover is stopping runs that never finished the step. The numbers show how often a rule trips and whether agents get past it, not whether the rule is right.

Whenever there are lessons, the instructions and `LESSONS.md` also open with one rule about claims: a step is done only if `execute_step` reported it committed in this run, and an agent that is unsure should say so and check. A precondition block is what an agent hits when it acts as if a step ran that did not, so the rule sits next to those lessons. It is a prompt, not a check; the barrier is what enforces it.

It is advice only: the barrier still checks every call, so history never unlocks a step. Lessons name only steps and states from your runbook, and they expire after 30 days or when the runbook changes. Servers that share a folder all keep recording, but each one only sees what the others recorded after it restarts.

### Use your own runbooks

The built-in `db-maintenance` runbook is only an example. Describe your own steps in a JSON file and the barrier enforces them. A step requires states that other steps establish, and a safety rule forbids a state unless another one already holds:

```json
{
  "workflows": {
    "deploy": {
      "steps": [
        {"id": "run_tests",    "establishes": ["tests_passed"]},
        {"id": "get_approval", "requires": ["tests_passed"], "establishes": ["approved"]},
        {"id": "deploy_prod",  "requires": ["tests_passed", "approved"], "establishes": ["deployed"]}
      ],
      "safety": [{"name": "no-deploy-without-approval", "forbidden": "deployed", "requires": "approved"}]
    }
  }
}
```

```bash
"$HOME/.joltrin/bin/sop-mcp-server" setup --apply --runbooks "$PWD/runbooks.json"
```

Run `sop-mcp-server check runbooks.json` first to see what the file enforces, or the reason it will not load. `setup` runs the same check and refuses a file the server could not start with.

Use `sop-mcp-server check --diagnose runbooks.json` to find a runnable order and steps that cannot run from a fresh trace. A file can load while its steps depend on each other in a cycle or its safety rules prevent progress. Diagnostics use the actual barrier checks, print blocked reasons and the steps that establish missing states, and exit 1 if any step remains blocked. Fix the prerequisites or safety rules and rerun the check.

Add `--json` for `workflows[].diagnostics.runnable_order` and `blocked` decisions. The top-level `valid` field still means the file loads. Each workflow has a limit of 100,000 barrier checks; hitting it exits 1 with `diagnostics.error` and a partial runnable order, without claiming the remaining steps are blocked. Diagnostics simulate declared state changes in memory, execute no tools, and do not validate external evidence or prove the reachability rules.

To test it without an agent, `sop-mcp-server try runbooks.json deploy deploy_prod run_tests` replays a list of steps against one workflow and prints which the barrier allows, which it blocks and why, and what to run first. It exits 1 if any step is blocked, so it can sit in CI as a test for the runbook.

With a file, the server serves exactly those runbooks. It refuses a file with a typo, such as an unknown field or a state that no step establishes, instead of quietly never blocking anything.

What this catches: an agent that skips a required step, breaks a safety rule, or names a step that does not exist. What it does not do: judge whether an agent's own claim is true. That needs evidence from a tool the agent cannot fake, so it is not something a runbook file can add.

## Steps only a person can approve

Some actions can hurt people when they go wrong. An approval step does not help if the agent can approve itself, so a runbook step can say `"by": "person"`:

```json
{"id": "approve-shutdown", "by": "person", "requires": ["backup_serving"], "establishes": ["shutdown_approved"]}
```

The agent is refused at that step and shown a command to give to a person. The person runs it in their own terminal and types the step name:

```bash
"$HOME/.joltrin/bin/sop-mcp-server" confirm alarm-silence RUN confirm-someone-is-watching
```

The confirmation counts for that one step in that one run, for 15 minutes. In the command hook it covers one exact command in one folder: the person sees that command before they confirm, and a different one needs its own yes. Over MCP, use a new `trace_id` for each action, such as each order or each alarm. It does not skip the other checks. The command hook refuses `confirm` when an agent runs it, even with `--warn`.

These runbooks are built in. The command hook sends the first five there by itself, with nothing to set up:

| Runbook | What waits | For what |
| --- | --- | --- |
| `infrastructure-destroy` | `terraform destroy`, `tofu destroy`, `apply -destroy` | `plan -destroy` was run, a person approves |
| `namespace-delete` | `kubectl delete namespace`, `oc delete project` | `kubectl get` with a namespace was run, a person approves |
| `overwrite-main` | a force push that names `main` or `master` | `git fetch` was run, a person approves |
| `delete-for-good` | `aws s3 rb --force`, `aws s3 rm --recursive` on a whole bucket, `gcloud projects delete`, `az group delete`, `aws dynamodb delete-table`, `redis-cli FLUSHALL`, `gh repo delete`, a whole EKS, GKE or AKS cluster, `kubectl delete pvc --all`, `heroku pg:reset`, `fly apps destroy`, `wrangler d1 delete` | a person approves |
| `wipe-disk` | `rm -r` on `/`, `~` or `$HOME` | a person approves |
| `critical-system-maintenance` | `shut-down-critical-system` | the backup is serving, people on duty are told, a person approves |
| `alarm-silence` | `silence-alarm` | no live emergency, a person says someone is watching |
| `medication-order` | `send-medication-order` | patient, allergy, interaction and dose checks, a clinician signs off |
| `public-emergency-alert` | `send-public-alert` | drill or real is known, a second person checks |

Turning an alarm back on, bringing a system back and sending a correction never wait for anything.

To use the last four, tell the agent to run its steps through Joltrin. To stop shell commands as well, map them in a rules file. Copy [`life_safety.json`](../tools/runbookstore/life_safety.json) and change the names to fit your systems:

```json
{"rules": [
  {"match": "amtool\\s+silence\\s+add", "workflow": "alarm-silence", "step": "silence-alarm"}
]}
```

What this does not do:

- It reads the command text. A force push that does not name the branch, or a script that destroys something, is not seen.
- It checks order and a person's yes. It does not check a dose, an allergy or an alarm itself, and it is not a medical device or an emergency system.
- It trusts the agent's word for the steps that are not marked `person`.
- It stops an agent that would approve itself through its shell tool. A program running as your user can still write the confirmation file. Run the server as another user if that matters to you.
- With the `http` server, the person runs `confirm` on the machine the server runs on. The A2A agent and the Kubernetes gate have no confirm command yet, so they always refuse these steps.

## Pick a way in

The barrier is one Go binary. You do not need Go, or a binding for your language, to use it.

| You are | Use | Needs |
| :--- | :--- | :--- |
| An agent client (Claude Code, Codex, Gemini CLI, any MCP client) | `sop-mcp-server` over MCP stdio, or `sop-mcp-server http` for one team | The binary |
| A script or hook in any language | `sop-mcp-server gate --json`, read the exit code (0 allowed, 1 blocked, 2 usage) | The binary |
| A service in any language | `sop-mcp-server http`, which speaks MCP over HTTP | The binary and an HTTP client |
| A Rust program | The `joltrin-gate` crate in `bindings/rust-gate`, which wraps `gate` | The binary on `PATH` or `JOLTRIN_BIN` |
| A Swift app on macOS | The `JoltrinSwift` package in `bindings/swift-gate`, which wraps `gate` and adds confirmation, single-use requests and signed receipts | The binary on `PATH` or `JOLTRIN_BIN` |
| A container next to your agent, or Envoy and Istio | `sop-mcp-server gate-serve`, an HTTP service with a `/v1/check` route and an external-authorization route. Behind Istio, `--step-caller` keeps an agent from approving its own step. See `examples/gate-sidecar` | The image from `deploy/gate-sidecar` |
| A Python agent or NeMo Guardrails | The `joltrin-nemo` package in `bindings/nemo`, which wraps `gate` for any Python tool and as NeMo Guardrails actions | The binary on `PATH` or `JOLTRIN_BIN` |
| A Go program | The `verify` package directly | Go |

The binary builds for Linux, macOS and Windows. The CLI route is the one that works the same everywhere, so a binding for another language is a thin wrapper over it, which is how the Rust crate works. Python, C# and Java bindings for the storage engine exist separately under `bindings/`. They do not cover the barrier.

## Command reference

`sop-mcp-server help` prints this list. With no arguments it serves MCP over stdio, which is how an agent launches it.

| Command | What it does |
| :--- | :--- |
| `sop-mcp-server` (or `stdio`, `serve`) | Serve the barrier over MCP on stdin and stdout. |
| `sop-mcp-server setup [--apply] [--lessons DIR] [--runbooks FILE]` | Print, or with `--apply` run, the commands that register the server with Claude Code, Codex, the Gemini CLI, VS Code and Cursor by its full path. It can be run again. A runbook file that does not load is refused. |
| `sop-mcp-server check [--json] [--diagnose] FILE` | Load a runbook file and show what it enforces, or why it does not load. `--json` prints one JSON document, including the error when the file is invalid. `--diagnose` also simulates a fresh trace and exits 1 for blocked steps or incomplete diagnostics. |
| `sop-mcp-server try [--json] FILE WORKFLOW STEP...` | Replay steps in order against a runbook, in one fresh run, and show which are allowed or blocked. A blocked step changes nothing and the replay goes on. Exit 0 if all are allowed, 1 if any is blocked, 2 for an unknown workflow or step. |
| `sop-mcp-server confirm [--runbooks FILE] WORKFLOW RUN STEP` | A person confirms a step marked `"by": "person"`, for one run and 15 minutes. It needs a terminal and asks you to type the step name. Exit 0 when confirmed, 1 when not, 2 for a usage error. |
| `sop-mcp-server gate [--json] [--state-dir DIR] [--reset] FILE WORKFLOW SESSION [STEP]` | Ask the barrier about one step and remember the answer between calls, for a hook or script that runs once per command. Allowed steps are kept in a small file per session (default: your user cache folder, `joltrin/gate`). Exit 0 when allowed, 1 when blocked (nothing is recorded, and the reason and the steps to run first go to stderr), 2 for a usage error. `--reset` clears the session. It checks ordering only. It does not run anything. |
| `sop-mcp-server uninstall [--print]` | Take Joltrin's server and hooks out of every agent `setup` adds it to, and the git check out of this repo. Other settings are kept, a file it cannot read as JSON is left alone and named, and the program and `~/.joltrin` stay for you to delete. `--print` changes nothing. The Claude Desktop bundle is removed in the app. |
| `sop-mcp-server status` | Show which agents have Joltrin registered and which guards (agent hooks, git pre-commit) are on here. On macOS and Linux it also hands each installed hook a sample command, to see that it really refuses. The sample is never run. It starts no agent, and exits 1 when no agent has Joltrin or a hook does not work. Your VS Code user profile is not checked. |
| `sop-mcp-server demo [--json]` | Watch the barrier block a database drop until a backup is validated. It needs no agent. `--json` prints each decision. |
| `sop-mcp-server version` | Print the version. A published binary reports its release tag, and a build from a working copy reports `dev`. |
| `sop-mcp-server help` | Print the commands. |

Environment variables: `SOP_RUNBOOKS` serves your own runbooks instead of the example, and `SOP_LESSONS_DIR` picks the folder for the memory of earlier blocks (`off` turns it off). `JOLTRIN_DEMO_PAUSE` sets the pause between steps in `go run ./examples/verify_barrier` (`0` removes it).

Exit codes are the same everywhere: 0 for success, 1 for a failure, and 2 for a usage error such as an unknown command. An unknown command no longer starts a server.

`sop-a2a-agent`, `sop-a2a-bridge` and `sop-daemon` list their flags with `-h`. `sop-a2a-agent` listens on loopback unless you set `-addr`, and `-token` requires a shared secret.

## Troubleshooting

- **"Executable not found" in the agent.** The agent was registered with a bare `sop-mcp-server` that is not on the `PATH` it starts with. Run `setup --apply` from the installed binary, which registers its full path.
- **The tools do not show up after `setup --apply`.** Restart the agent, or reconnect the server from its MCP menu. `claude mcp list`, `codex mcp list` and `gemini mcp list` show what is registered.
- **`setup --apply` says a CLI failed.** The CLI's own message is shown under the failure. Run `setup --print` to see the exact commands and run them yourself.
- **The server exits when the agent starts it.** Run it by hand: `sop-mcp-server` prints the reason on stderr. The usual cause is a runbook file that does not load, so run `sop-mcp-server check runbooks.json`.
- **A block you did not expect.** The result names the rule, the missing state and the steps that establish it. `sop-mcp-server check` shows the runbook's steps and what each needs.
- **Memory is on but there are no lessons.** Lessons appear once a block has been recorded for the current runbook. A runbook that has changed starts fresh, and entries expire after 30 days.
- **A call is refused for an id that is too long.** `trace_id`, `idempotency_key`, workflow and step names are limited to 256 bytes.
- **The first `go install` takes minutes.** It downloads the Go modules, and a Go older than 1.26.12 also downloads a toolchain. The prebuilt binary skips both: see the install command in the README.
- **Windows.** Use the `.exe` from the release page and run `setup --apply` from the folder you keep it in, because it registers that path.
