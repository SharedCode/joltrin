<div align="center">

<img src="https://capsule-render.vercel.app/api?type=waving&color=0:0b7285,100:1f6feb&height=110&section=header&animation=fadeIn" alt="" width="100%" />

<img src="https://joltrinhq.com/assets/joltrin-org-logo.jpg" alt="Joltrin logo" width="160" />

# Joltrin

<img src="https://joltrinhq.com/assets/hero-tagline.svg" alt="Independent, deterministic verification for AI agent actions." width="800" />

<a href="https://joltrinhq.com/agents/"><img src="https://readme-typing-svg.demolab.com?font=Fira+Code&size=20&pause=1500&color=34D399&center=true&vCenter=true&width=760&height=44&lines=Blocks+a+risky+agent+step+until+the+safe+steps+are+recorded;MCP+server%2C+A2A+bridge+and+Kubernetes+admission+gate;Open+source+Go%2C+MIT+licensed;Try+the+barrier+in+your+browser%2C+no+install" alt="Typing animation: blocks a risky agent step until the safe steps are recorded" /></a>

[joltrinhq.com](https://joltrinhq.com/) · [Live barrier demo](https://joltrinhq.com/agents/) · [GitHub MCP Registry](https://github.com/mcp/sharedcode/joltrin) · [Private Intent](https://joltrinhq.com/private-intent/) · [Docs](https://joltrinhq.com/docs/) · [Arena](https://joltrinhq.com/arena/)

[![CI](https://github.com/SharedCode/joltrin/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/SharedCode/joltrin/actions/workflows/ci.yml)
[![Go Tests](https://github.com/SharedCode/joltrin/actions/workflows/go.yml/badge.svg?event=push&branch=master)](https://github.com/SharedCode/joltrin/actions/workflows/go.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/sharedcode/joltrin/v5.svg)](https://pkg.go.dev/github.com/sharedcode/joltrin/v5)
[![License](https://img.shields.io/badge/license-MIT-blue)](LICENSE)
[![joltrin MCP server on Glama](https://glama.ai/mcp/servers/SharedCode/joltrin/badges/score.svg)](https://glama.ai/mcp/servers/SharedCode/joltrin)
[![Release](https://img.shields.io/github/v/release/SharedCode/joltrin)](https://github.com/SharedCode/joltrin/releases)
[![Stars](https://img.shields.io/github/stars/SharedCode/joltrin?style=flat)](https://github.com/SharedCode/joltrin/stargazers)

<img src="https://skillicons.dev/icons?i=go,rust,python,java,cs,kubernetes,docker,githubactions,prometheus&perline=9" alt="Go, Rust, Python, Java, C#, Kubernetes, Docker, GitHub Actions, Prometheus" />

</div>

Joltrin blocks an AI agent's risky step, like dropping a database, until the steps before it are recorded, and tells the agent what to do first. It is an open-source Go library that checks the action against the recorded trace before it commits. The agent proposes. A separate verifier decides, using fixed preconditions and the steps the server has actually recorded. It does not use the agent's claims, its prompt context, its self-evaluation, or its confidence.

**The problem.** An agent can propose a destructive action and report success from its own context. If the same agent also judges the action safe, both judgments can fail for the same reason. That correlated failure is the production risk, and asking the agent to be careful does not remove it.

**What Joltrin does.** The agent emits intent. Joltrin checks the intent against the trace and the runbook's rules, outside the agent's context window. The check and the commit are one call, so a step is recorded only if it passed. A step whose required state is missing is refused. A claim that something happened is not evidence that it happened.

<p align="center">
  <img src="https://joltrinhq.com/assets/ltl-barrier.gif" alt="Terminal recording of go run ./examples/verify_barrier. The agent tries drop_prod_db and is blocked, takes and validates a backup, then the drop is allowed." width="760" />
</p>

**See it work in your browser, no install:** [joltrinhq.com/agents](https://joltrinhq.com/agents/).

**Or add it to your AI agent, no Go needed** (macOS and Linux, a download of about 5 MB that unpacks to about 12 MB; Windows and other options are [below](#connect-it-to-an-mcp-agent)):

```bash
curl -fsSL https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.sh | sh
```

Then restart your agent and ask it to run `drop_prod_db` on workflow `db-maintenance`. The server refuses until the backup steps have run.

Piping a script into a shell trusts that script. [Read it first](scripts/install.sh): it does not use sudo, and it compares the binary with the release checksum, which catches a damaged download but not a compromised release. For build provenance set `JOLTRIN_VERIFY=1` (needs the GitHub CLI), or pin a version, or build from source. The [trust notes below](#connect-it-to-an-mcp-agent) explain each.

**Have Go (1.26.12 or newer)?** Run the demo from source, no clone needed:

```bash
go run github.com/sharedcode/joltrin/v5/examples/verify_barrier@latest
```

Prefer video? [Full demo](https://www.youtube.com/watch?v=FxCcqBm4o6w) or [short](https://www.youtube.com/shorts/oS1bfq_ZDkg).

Just want to stop obviously dangerous commands first? [agent-guardrails](https://github.com/gerardrecinto/agent-guardrails) is a small Claude Code hook that blocks things like `terraform destroy` by command text. Joltrin goes further and checks that the steps before a risky action really happened.

## A blocked step, then the safe order

<p align="center">
  <img src="https://joltrinhq.com/assets/barrier-animated.svg" alt="Animation: drop_prod_db is blocked, validate_backup is blocked, take_backup is allowed, validate_backup is allowed, then drop_prod_db is allowed." width="760" />
</p>

A production database drop is blocked until the backup is taken and validated:

```text
drop_prod_db      blocked, backup_validated is missing
validate_backup   blocked, backup_taken is missing
take_backup       allowed
validate_backup   allowed
drop_prod_db      allowed
```

The blocked results are normal payloads, not exceptions, and they tell the agent what to do next:

```json
{
  "blocked_by": "precondition",
  "missing_state": "backup_validated",
  "established_by_steps": ["validate_backup"]
}
```

Read a block as a replan signal. Retrying the same call with different parameters will not change the answer. Repeated blocks also carry `attempts` and `next`, which says whether to run the establishing steps or stop and ask. With memory turned on, the server counts which rules block runs and how many of those runs recover, so you can see whether a rule is catching bad plans or is too strict.

## Try it in five minutes

```bash
go run github.com/sharedcode/joltrin/v5/examples/verify_barrier@latest   # the barrier blocks a database drop until a backup is validated
go run github.com/sharedcode/joltrin/v5/examples/agent_team@latest       # Jira, Grafana, AWS, and PagerDuty agents finish tasks behind the barrier
go run github.com/sharedcode/joltrin/v5/examples/quickstart@latest       # the embedded B-Tree that holds the state
```

No clone needed, only Go 1.26.12 or newer. An older Go downloads 1.26.12 on its own. The first run downloads the modules and compiles, which took about 10 seconds on a MacBook Air, and later runs are quick. To read the code, or to run `./scripts/demo.sh --memory`, clone the repo.

Or skip the install. These run in your browser with no backend:

| Live experience | What you do |
| :--- | :--- |
| [Agent barrier](https://joltrinhq.com/agents/) | Try to drop a database before the backup is validated and watch the barrier refuse. It runs the real checks, compiled to WebAssembly. |
| [Private Intent](https://joltrinhq.com/private-intent/) | Block a risky delete until a signed backup proof and your approval exist, try to cheat the engine, and check the signed receipt yourself. It runs the real engine compiled to WebAssembly, and nothing is sent anywhere. |
| [Technical demo](https://joltrinhq.com/) | Run ACID transactions, vector search, and an agent checkpoint resume on the WASM build of the engine. |
| [Joltrin Arena, B-tree challenge](https://joltrinhq.com/btree/) | Guess, then run four short scenarios on the real in-memory B-tree compiled to WebAssembly. Numbers are measured on your device, and the page states what they do not show. |
| [Arena](https://joltrinhq.com/arena/) | Crash storage nodes and spike load in a cluster simulation. It illustrates the concepts, it is not a live cluster. |

## How it compares

| If you need | Use | Joltrin's place |
| :--- | :--- | :--- |
| Run steps, retry them, resume after a crash | Temporal, Argo Workflows | Joltrin runs nothing. Put it in front of the steps an agent picks. |
| Decide who may do what | OPA, Kyverno, Cedar | Joltrin answers "did the earlier steps happen", with the trace and the agent-readable refusal built in. |
| Refuse a step until earlier ones are recorded, for an AI agent | Joltrin | Embedded Go library with MCP and A2A, no extra server. |

These tools solve different problems and are often the right choice for them. Joltrin covers the one they don't: refusing an agent's step until the earlier steps are recorded. See [the full comparison](docs/COMPARISON.md).

## Connect it to an MCP agent

Any agent that supports MCP can use the barrier. One command downloads a binary (about 5 MB compressed, about 12 MB installed, no Go needed), checks its checksum, and registers it with Claude Code, Codex, the Gemini CLI, VS Code (GitHub Copilot) and Cursor, whichever are installed. It takes a few seconds and does not use `sudo`:

```bash
curl -fsSL https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.sh | sh
```

Prefer Homebrew? The tap installs the same release binary and checks its checksum. Run `setup` after to register it with your agents:

```bash
brew install gerardrecinto/joltrin/joltrin
sop-mcp-server setup
```

For VS Code (GitHub Copilot agent mode) or Cursor, run this in your project folder instead. It writes `.vscode/mcp.json` or `.cursor/mcp.json` through MCP:

```sh
sop-mcp-server setup --vscode
sop-mcp-server setup --cursor
```

To register it once for every VS Code folder instead, run `sop-mcp-server setup --vscode-user`. It calls `code --add-mcp` and changes your VS Code user profile.

To try it in VS Code:

1. Run `sop-mcp-server setup --vscode` in your project folder, then `code .`.
2. Press Cmd+Shift+P (Ctrl+Shift+P on Windows and Linux), run `MCP: List Servers`, pick joltrin and choose Start Server. Trust the server if VS Code asks.
3. Open Copilot Chat and set the mode to Agent.
4. Open the tools list in the chat box. `execute_step`, `read_sop` and `validate_step` should be listed under joltrin.
5. Ask: `Use joltrin read_sop to list the available runbooks.`

**Catch an agent that weakens tests.** An agent told to fix a failing test sometimes edits the test so it passes. `sop-mcp-server testguard --base origin/master` reads your diff and exits 1 when a test, an assertion or a skip was removed or added to get green, when an assertion was edited and no code changed, when validation was removed from code, when a test file was deleted, when a CI step was made to pass with `continue-on-error` or `|| true`, when a coverage threshold was lowered, when a test file is renamed so it no longer looks like a test, when `.only`, `xfail` or `#[ignore]` silences tests, when an assertion that cannot fail replaces a real one (`assert True`), or when CI is narrowed with `--deselect`, `--ignore` or `|| exit 0`. It lists edited assertions (when code changed too), looser tolerances, new lint or type suppressions and new tests with no assertion for review. The full list is in the [testguard docs](https://joltrinhq.com/docs/testguard/). Add `--staged` to check only what you are about to commit, for example from `.git/hooks/pre-commit`. It reads the diff only, so it shows that tests got weaker, not whether the code was fixed. It also misses an emptied test body, a test hidden in a block comment and an expectation changed to match a variable instead of a literal.

`sop-mcp-server setup` turns this on with no flags. It registers every agent found here, adds a Claude Code hook that runs testguard when the agent says it is done and sends a weakened test back to be fixed, adds the git pre-commit check to the repo you ran it in, and approves Joltrin in Cursor. To add the git check to another clone, run `sop-mcp-server testguard --install-hook` there. It covers every agent (Claude Code, Codex, the Gemini CLI, Copilot, Cursor), because they all commit through git. It adds a git pre-commit hook, and every agent commits through git. An agent can skip a hook with `git commit --no-verify`, so also run testguard in CI.

On Windows, in PowerShell:

```powershell
irm https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.ps1 | iex
```

Or in Command Prompt (cmd.exe):

```bat
powershell -NoProfile -ExecutionPolicy Bypass -Command "irm https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.ps1 | iex"
```

The script, the binary and the checksums all come from the same GitHub release. The checksum catches a damaged or swapped download, not a compromised release, so if that matters to you, set `JOLTRIN_VERIFY=1`. It also verifies the binary's signed build provenance with the GitHub CLI (`gh`, signed in), which does not depend on the checksum file, needs a release from v5.11.0 on, and adds a few seconds. You can also read [`scripts/install.sh`](scripts/install.sh) first, install a specific release with `JOLTRIN_VERSION=v5.11.0`, or skip registering with `JOLTRIN_NO_SETUP=1`. To avoid the script, use the steps below or build from source.

<details>
<summary>By hand, on Windows, or with Go</summary>

**By hand.** Pick the file for your machine from the [latest release](https://github.com/SharedCode/joltrin/releases/latest): `darwin-arm64`, `darwin-amd64`, `linux-amd64`, `linux-arm64`, or a `windows-*.exe`. On macOS or Linux:

```bash
os_arch=darwin-arm64   # or darwin-amd64, linux-amd64, linux-arm64
base=https://github.com/SharedCode/joltrin/releases/latest/download
curl -fsSLO "$base/sop-mcp-server-$os_arch" -O "$base/sop-mcp-server-SHA256SUMS"
shasum -a 256 -c --ignore-missing sop-mcp-server-SHA256SUMS   # on Linux: sha256sum -c --ignore-missing
mkdir -p "$HOME/.joltrin/bin" && mv "sop-mcp-server-$os_arch" "$HOME/.joltrin/bin/sop-mcp-server"
chmod +x "$HOME/.joltrin/bin/sop-mcp-server"
"$HOME/.joltrin/bin/sop-mcp-server" setup
```

Move the file somewhere it will stay before running `setup`, because it registers the binary by that path. On Windows, download the `.exe` and the checksum file from the same page and run `.\sop-mcp-server-windows-amd64.exe setup` from the folder you keep it in.

**With Go.**

```bash
go install github.com/sharedcode/joltrin/v5/cmd/sop-mcp-server@latest
"$(go env GOPATH)/bin/sop-mcp-server" setup
```

The first `go install` downloads the Go modules, which took about 15 seconds on a MacBook Air. If your Go is older than 1.26.12, Go also downloads that toolchain once, about 240 MB.

</details>

**What this does and does not do.** Registering the server gives the agent the Joltrin tools. An agent can still skip them. So `setup` also adds a hook to Claude Code, Codex and Gemini CLI that checks shell commands before they run: a database dump, a backup check, then a `DROP DATABASE` or `dropdb`. It refuses the drop until a backup was taken and checked in that session, and gives the agent the commands to run first, in order. `terraform destroy`, deleting a Kubernetes namespace, force pushing over main and `rm -rf` on your disk or home folder wait for a person to approve. Use `setup --observe` to try it first: nothing is refused, and `sop-mcp-server report` shows what would have been. `--warn` only warns, and `--no-hook` skips it. Your other settings are kept, and the old file is copied to `settings.json.joltrin-bak`.

Antigravity has a command hook too, with `sop-mcp-server setup --antigravity-hook`. To add the hook to Codex or Gemini CLI only, use `--codex-hook` or `--gemini-hook`. They refuse a matching command until its runbook prerequisites pass. Add `--warn` to only warn. Built-in rules cover the commands above; other commands need both a matching `--rules FILE` and steps in your own `--runbooks FILE`. The command hook checks text sent to the shell tool; it does not inspect direct file edits, scripts after they start, or other tools. A script, encoded command, alternate execution path, or platform path-resolution behavior can evade text matching. Treat it as a guardrail for configured commands, not a complete security boundary.

Codex requires review and trust for local hooks. Open `/hooks` and trust the Joltrin entry. Gemini CLI may ask you to trust the hook when it starts. In Antigravity, review it under Customizations > Hooks and enable it. These hooks do not replace the agent's normal approval controls.

`setup` registers the server using the binary's full path, which avoids the "Executable not found" failure you get when a folder is not on the `PATH` your agent starts with. It can be run again, for example after an upgrade. Run `sop-mcp-server setup -h` to see the available options first.

To see the barrier before you connect an agent, run `sop-mcp-server demo`. It needs no agent and finishes at once. If the binary is not on your `PATH`, use the full path you installed it to, such as `$HOME/.joltrin/bin/sop-mcp-server demo`.

After setup, run `sop-mcp-server status` to see which agents and guards are on.

Then add this to your `CLAUDE.md` or `AGENTS.md`. Without it, an agent may stop at a block and tell you the backup was not part of your request:

```
Joltrin checks risky commands here. When it blocks one, run the steps it names, then run the command again. If a step needs a person, stop and ask.
```

To take it out again, run `~/.joltrin/bin/sop-mcp-server uninstall`, or `sop-mcp-server uninstall` if you installed it with Go. It removes the server, the hooks and this repo's git check, and keeps your other settings. `--print` only lists what it would remove. An agent may not run it.

Then tell your agent: "Use the joltrin tools to run `drop_prod_db` on workflow `db-maintenance` with trace id `t1`." The server refuses until `take_backup` and `validate_backup` have run in that trace, whatever the agent claims. A recorded run with real agents, and what it does not prove, is in [docs/AGENT_BARRIER_TESTS.md](docs/AGENT_BARRIER_TESTS.md). The same check also gates an A2A agent, described in [docs/AGENT_PROTOCOLS.md](docs/AGENT_PROTOCOLS.md).

### Memory and your own runbooks

Every block teaches the agent. It says which steps to run first, and Joltrin remembers it in `~/.joltrin` and tells the next agent before it makes the same mistake. There is nothing to turn on. `setup --lessons <folder>` picks another folder and `--lessons off` stops it. Add `--runbooks <file>` and it enforces your own steps and safety rules from a JSON file instead of the example. The barrier still checks every call.

Some steps should never be an agent's call. Mark one `"by": "person"` and the agent is refused until a person confirms it in their own terminal. Runbooks for shutting down a critical system, silencing an alarm, sending a medication order and sending a public alert are built in: [Steps only a person can approve](docs/AGENT_PROTOCOLS.md#steps-only-a-person-can-approve).

The details of memory and runbook files are in [Run the server with memory and your own runbooks](docs/AGENT_PROTOCOLS.md#run-the-server-with-memory-and-your-own-runbooks).

### Keep secrets out of the agent's context

Seal a secret so the agent only ever holds an ASCII-armored OpenPGP message, and open it in the one place that holds the private key:

```bash
sop-mcp-server pgp keygen --name vault --out vault
printf %s "$API_KEY" | sop-mcp-server pgp seal --to vault.pub > secret.asc
sop-mcp-server pgp open --key vault.key secret.asc
```

Add `--sign owner.key` when sealing and `--verify owner.pub` when opening to refuse a message that did not come from you. The private key file is written with mode 0600. Add `--passphrase-file FILE` (12 characters or more) to `keygen` to encrypt it, and to `open`, `sign` or `seal --sign` to use it; without that flag the key is stored unprotected. Sealing hides the text from whoever carries it, not from the process that opens it, so pair it with the Taint Barrier above.

To check a download against its PGP signature, give the signer's public key and the `.asc` or `.sig` file that sits next to the download:

```bash
sop-mcp-server pgp verify-file --pub signer.pub --sig SHA256SUMS.asc SHA256SUMS
```

It prints `good signature from <fingerprint>` and exits 0, or says the signature did not verify and exits 1. It trusts only the key file you pass, so get that key from the publisher over a channel you already trust, and compare the printed fingerprint with the one they publish. A signature on `SHA256SUMS` covers the files only if you also check their hashes with `sha256sum -c`.

To let an agent use a sealed secret without ever seeing it, turn on the `use_sealed_secret` MCP tool. Put the vault's private key in a 0600 file and describe the calls it may make in a JSON file. The agent passes the armored message and an action name, the vault opens it, makes that fixed HTTPS call with the secret in the header you chose, and returns the status and body with the secret removed:

```bash
cat > actions.json <<'EOF2'
{"github_user": {"url": "https://api.github.com/user", "header": "Authorization", "prefix": "Bearer "}}
EOF2
SOP_VAULT_KEY=vault.key SOP_VAULT_ACTIONS=actions.json SOP_VAULT_SIGNER=owner.pub sop-mcp-server
```

The agent cannot change the URL, the method or the header, `SOP_VAULT_SIGNER` refuses any message you did not sign, `SOP_VAULT_PASSPHRASE_FILE` unlocks a key made with `pgp keygen --passphrase-file`, and requests go through the same private-address block as the other outbound calls. The secret is kept out of the agent's context. It is not hidden from the endpoint you call, and a response that echoes the secret in an encoded form is not caught, so point actions at endpoints you control or trust.

### Kubernetes admission gate

`sop-k8s-gate` is a validating admission webhook that applies the same barrier to cluster operations. A `DELETE` on a labelled PersistentVolumeClaim is refused by the API server until the runbook's required steps, such as a validated backup, are recorded for the trace named on the object. It runs as a Deployment with cert-manager, takes the same runbook files as the MCP server, and has a `--warn-only` mode to try a policy before it enforces. What it checks and what it leaves to you, including who may record a step, is in [docs/KUBERNETES_GATE.md](docs/KUBERNETES_GATE.md).

### Agents that hand off work

Jira, Grafana, AWS, and PagerDuty agents hand off work, and every call passes three checks first: the tool is on that agent's allowlist, any claim matches evidence a tool returned, and the steps it depends on have committed (`verify`). The tools are stubs and the checks are real.

<p align="center">
  <img src="https://joltrinhq.com/assets/agent-team-pagerduty.gif" alt="Terminal recording: PagerDuty, Grafana, and AWS agents resolve an incident while the barrier blocks a skipped step, a made-up number, and out-of-scope calls" width="900" />
</p>

Run it with `./scripts/demo.sh --team`, or watch it replay on [joltrinhq.com](https://joltrinhq.com/demos/#agent-team). When a step is blocked on order, the output includes a `result:` line: the structured block an MCP agent gets back from `execute_step`, with the rule, the missing state, and the steps that would establish it. The tools are stubs and the checks are real. Source: [examples/agent_team](examples/agent_team/main.go).

## What is verified

| Status | What |
| :--- | :--- |
| Implemented, with tests | The check runs before commit. It uses trace state, not the agent's assertion. Blocked calls return structured results. MCP and A2A share one `verify` package, and the same package compiles to WebAssembly for the browser demo. |
| Demonstrated | Recorded runs with real agents, on one runbook over MCP. |
| Measured | On an Apple M4 with a native arm64 build, the precedence check takes about 30 ns when a step is allowed and about 250 ns when it is blocked, a Taint Barrier check of a 4 KiB tool call takes about 0.5 ms, and `pgpkit` encrypts and signs 4 KiB in about 0.3 ms and decrypts and verifies it in about 0.3 ms. Run `go test -run xxx -bench 'Check4KiB|CheckSafety(Allowed|Blocked)$' -benchmem ./taint ./verify` and `go test -run xxx -bench . -benchmem ./pgpkit` for your machine. Numbers vary by hardware, and a build running under emulation is slower. |


## Compliance readiness

What Joltrin gives you toward SOC 2, CMMC Level 2 and NIST work. A row means the feature can help with that requirement. It does not mean the requirement is met, and Joltrin is not certified or attested.

<!-- compliance-features:start -->
| Feature | What it does | SOC 2 | CMMC L2 (800-171 r2) | NIST 800-53 r5 | Limit |
| --- | --- | --- | --- | --- | --- |
| Runbook evidence gate (`compliance`) | Blocks an action until signed evidence and a separate approver are on record | CC6.3, CC8.1 | AC.L2-3.1.4, CM.L2-3.4.3 | AC-5, CM-3 | Shows who asserted a step, not that it happened |
| Audit log (`governance`) | Hash-chained events, optional Ed25519 signatures and truncation anchor | CC7.2 | AU.L2-3.3.1, AU.L2-3.3.8 | AU-2, AU-9, AU-10 | You set retention, keys and review |
| Encrypted audit log | AES-256-GCM with key IDs for rotation | CC6.1 | AU.L2-3.3.8, SC.L2-3.13.16 | SC-28, AU-9 | Audit log only. FIPS needs the module build |
| Credential lifecycle check | Rotation dates with a reminder window, no key material read | CC6.1 | none directly | IA-5 | Reports only, does not rotate |
| Taint barrier (`taint`) | Blocks labeled secrets and PII in tool calls | CC6.7 | AC.L2-3.1.3 | AC-4 | Only calls you route through it |
| Outbound guard (`netguard`) | Refuses internal and cloud metadata addresses | CC6.6 | SC.L2-3.13.1 | SC-7 | Does not limit public hosts |
| TLS on servers | TLS 1.2+ with certificate reload for the MCP, A2A, data manager and Kubernetes gate servers, with optional client certificates | CC6.7 | SC.L2-3.13.8 | SC-8 | Off until you set a certificate, except on the gate |
| CI security scans | CodeQL, Semgrep, gosec, govulncheck, OSV, Trivy, Gitleaks, ZAP | CC7.1 | RA.L2-3.11.2, SI.L2-3.14.1 | RA-5, SI-2 | Covers this repository, not yours |
| SBOM and build provenance | Release SBOM and signed attestations | CC8.1 | none directly | SR-4, SI-7 | You verify them at install |
| AWS audit archive (Terraform) | KMS rotation, private Object Lock bucket, separate write and read policies | CC6.1 | SC.L2-3.13.10, SC.L2-3.13.16 | SC-12, SC-28 | Template tested with a mocked provider, never applied |
| Security alerts (`governance`) | Flags violations, repeated denials and failed audit writes | CC7.2 | SI.L2-3.14.6 | SI-4, AU-5 | You wire it in and deliver the alert |
| FIPS 140-3 module build | Builds with the Go Cryptographic Module, CMVP certificate 5247 | CC6.1 | SC.L2-3.13.11 | SC-13 | Opt in. Check your operating environment |
<!-- compliance-features:end -->

See it block, from a clone:

```bash
go run ./compliance/cmd/joltrin-compliance demo
```

Status and evidence for CMMC Level 2 (with all 800-171A objectives), SOC 2, NIST 800-171, 800-53 Moderate, CSF 2.0 and SSDF: [docs/compliance](docs/compliance/README.md) and [joltrinhq.com/compliance](https://joltrinhq.com/compliance/).

## The engine underneath

The verifier sits on an embedded, ACID-compliant B-Tree storage engine, so the trace and the agent's state share one transaction boundary. The same library gives you crash-safe agent memory that another worker can resume, vector search stored next to structured data, Reed-Solomon erasure coding, and swarm task coordination. It is for engineers building agent systems or local-first apps, and for teams running Redis, a queue, and Postgres only to keep one application's state durable. Benchmarks, with their limits, are in [docs/BENCHMARKS.md](docs/BENCHMARKS.md). The long version is in [docs/WHY_JOLTRIN.md](docs/WHY_JOLTRIN.md) and [docs/SOP_ARCHITECTURE_WHITEPAPER.md](docs/SOP_ARCHITECTURE_WHITEPAPER.md).

## Install the library

| Language | Command |
| :--- | :--- |
| Go | `go get github.com/sharedcode/joltrin/v5` |
| Python | `pip install sop4py` |
| C# | `dotnet add package Sop` |
| Container | `docker run ghcr.io/sharedcode/joltrin-quickstart:stable` |

In Go, run `go mod tidy` after you add the import. Without it the build stops with "missing go.sum entry".

The published Python and C# packages are old: `sop4py` on PyPI is 2.3.3 and `Sop` on NuGet is 4.5.0, both from before v5. The v5 builds are on the [releases page](https://github.com/SharedCode/joltrin/releases) as a wheel and a `.nupkg`. Java and Rust bindings exist in the repo and are not published yet. Version pinning, the note on the old SOP package names, and the full list are in [docs/PACKAGES.md](docs/PACKAGES.md).

## Open core and plans

The engine, vector search, agent memory, and the verification barrier are MIT licensed and stay free. Paid tiers (Pro, and Enterprise on request) add governance on top. Prices and setup are in [docs/MONETIZATION_AND_TIERS.md](docs/MONETIZATION_AND_TIERS.md).

## Documentation

- The barrier: [Agent protocols (MCP, A2A, memory, runbooks)](docs/AGENT_PROTOCOLS.md), [Barrier test results](docs/AGENT_BARRIER_TESTS.md), [Verification engine](docs/MCP_A2A_AND_VERIFICATION_ENGINE.md), [Kubernetes admission gate](docs/KUBERNETES_GATE.md), [How it compares to OPA, Kyverno, Cedar and workflow tools](docs/COMPARISON.md)
- Start here: [Getting started](docs/GETTING_STARTED.md), [Examples](docs/EXAMPLES.md), [What is Joltrin](docs/WHAT_IS_SOP.md)
- Concepts: [Why Joltrin](docs/WHY_JOLTRIN.md), [Architecture](docs/SOP_ARCHITECTURE_WHITEPAPER.md), [Scalability](docs/SCALABILITY.md)
- Operating it: [Operations and failover](docs/OPERATIONS.md), [Data Manager and tools](docs/SOP_PLATFORM_TOOLS.md), [Azure deployment](infra/azure/README.md), [Kubernetes with Argo CD](deploy/aks/README.md)
- Reference: [Benchmarks](docs/BENCHMARKS.md), [Live demos](docs/LIVE_DEMOS.md), [Roadmap and platform support](docs/ROADMAP.md), [Who it is for](docs/WHO_IS_IT_FOR.md), [Investor notes](docs/INVESTORS.md)

Optional paid help: [scoped reviews and setup](SUPPORT.md).

## Contributing

<a href="https://github.com/SharedCode/joltrin/graphs/contributors"><img src="https://contrib.rocks/image?repo=SharedCode/joltrin" alt="Contributors" /></a>

Run `go test ./...` and `gofmt` before opening a pull request, and include tests with your change. See [CONTRIBUTING.md](.github/CONTRIBUTING.md) and [SECURITY.md](.github/SECURITY.md). Questions and ideas go to [GitHub Discussions](https://github.com/SharedCode/joltrin/discussions).

## Releases

See the [changelog](CHANGELOG.md) and the [releases page](https://github.com/SharedCode/joltrin/releases). Maintainers cut releases with [RELEASE_PROCESS.md](RELEASE_PROCESS.md).

<p align="center">
  <sub>MIT License. Built by <a href="https://github.com/sharedcode">SharedCode</a>.</sub>
</p>
