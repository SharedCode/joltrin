# Stop an AI agent from dropping your production database

An agent with shell or database access will sometimes run the destructive step first. Prompts that say "be careful" do not change that. What does change it is a check in front of the step that refuses to run until the safe steps before it are on record.

Joltrin is that check. You write the order once, as a runbook. Before each risky step, the agent (or your script) asks Joltrin. It answers allowed or blocked, and a blocked answer says what to do first.

## Try it in 60 seconds

Save this as `runbooks.json`:

```json
{"workflows":{"db-maintenance":{"steps":[
 {"id":"take_backup","establishes":["backup_taken"]},
 {"id":"validate_backup","requires":["backup_taken"],"establishes":["backup_validated"]},
 {"id":"drop_prod_db","requires":["backup_validated"],"establishes":["db_dropped"]}]}}}
```

Install the binary (macOS and Linux, no Go needed; [read the script first](https://github.com/SharedCode/joltrin/blob/master/scripts/install.sh) if you prefer):

```bash
curl -fsSL https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.sh | sh
```

Ask about the drop before any backup exists:

```bash
sop-mcp-server gate --json --state-dir state runbooks.json db-maintenance run-1 drop_prod_db
```

Real output, exit code 1:

```json
{
  "workflow": "db-maintenance",
  "session": "run-1",
  "step": "drop_prod_db",
  "decision": "blocked",
  "reason": "step \"drop_prod_db\" requires state \"backup_validated\", which has not been established in this trace",
  "next": "run_established_by_steps",
  "run_first": ["validate_backup"],
  "trace": []
}
```

Run `take_backup`, then `validate_backup`, with the same command. Each returns `"decision": "allowed"` and exit code 0. Ask about `drop_prod_db` again and it is now allowed, with the trace `take_backup, validate_backup, drop_prod_db`.

## Wire it in

- **A script or hook in any language:** call `gate --json` before the step and stop on exit code 1.
- **GitHub Actions:** the repo has an action that installs the binary and fails the job when a step is blocked:

  ```yaml
  - uses: SharedCode/joltrin@v5.21.1
    with:
      runbooks: runbooks.json
      workflow: db-maintenance
      step: drop_prod_db
  ```

  Pin a release tag or a commit instead of `master` once you rely on it. Steps recorded earlier in the same run count, because they share a session (the run id by default).
- **An AI agent over MCP:** run `sop-mcp-server` as the agent's tool server, so the agent's own calls go through the barrier. See [Getting started](GETTING_STARTED.md).
- **Kubernetes:** the [admission gate](KUBERNETES_GATE.md) refuses a delete until the runbook step is recorded.
- **Python, Swift, Rust:** see [Agent protocols](AGENT_PROTOCOLS.md).

## What it does not do

It guards the steps you route through it. If an agent can reach the database by another path, with credentials of its own, Joltrin does not see that call. Put the gate on the only path to the dangerous action, and keep the credentials for it out of the agent's reach.

## Next

- Run the same barrier in your browser, nothing to install: [joltrinhq.com/agents](https://joltrinhq.com/agents/)
- Need shared rules for a team, with approvals and a signed record? [Request Pro](https://joltrinhq.com/pricing/#pro).
