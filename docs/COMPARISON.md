# How Joltrin compares to policy engines and workflow tools

Joltrin answers one question: has the work that must happen before this action actually been recorded, and by something allowed to record it? If an existing tool already answers your question, use that tool. This page says where that is likely.

Statements about other projects describe their documented design, not a test run by this repository. Check their current documentation before deciding.

## What Joltrin does

A runbook lists steps and the states each step needs. Something trusted records steps for a trace. When an agent or a webhook asks to run a step, Joltrin refuses it unless the states it needs are already in that trace, and the refusal names the missing state. See [Agent protocols](AGENT_PROTOCOLS.md) and [Kubernetes admission gate](KUBERNETES_GATE.md).

Joltrin has two parts that differ in what they prove:

- **The verification barrier** (MCP server, A2A, Kubernetes gate) checks recorded steps. It does not check that a backup happened, only that something holding the commit token said so. The Kubernetes gate keeps its state in memory unless you give it `--state-file`, and runs on one replica.
- **Private Intent** adds Ed25519-signed evidence and approvals, approvals bound to the exact action and single use, expiry, revocation, and a signed receipt that an in-process `Guard` checks before running the action. See [Private Intent](PRIVATE_INTENT.md), which lists the tests behind each claim and its limits. Its used-nonce set and approval store are in memory, so a restart forgets them. The default receipt lifetime is 60 seconds.

Neither part executes the operation for you or confirms it finished. Enforcement exists only where an integration calls it, such as the admission webhook, or an MCP tool whose handler runs the operation inside `Guard.Run`.

## Comparison

| What it does | Joltrin | OPA / Gatekeeper | Kyverno | Cedar | Workflow engines (Temporal, Argo) |
|---|---|---|---|---|---|
| Main job | Refuse a step until earlier steps are recorded | General policy decisions over input and data | Kubernetes-native policies as YAML | Authorization: may this principal do this action on this resource | Run steps in order and retry them |
| Where it enforces | Where you call it: MCP tool, admission webhook | Anywhere you call it. Gatekeeper is the Kubernetes admission integration | Kubernetes admission | Anywhere you call it | Inside the engine, because it runs the steps |
| Holds history of earlier steps | Yes, a recorded trace per run | Not by itself. History has to be supplied as input or data | Can look up cluster objects, not a run history | No. Evaluation is stateless | Yes, it owns the workflow state |
| Checks who produced evidence | Barrier: a shared commit token. Private Intent: Ed25519 signatures | Can verify signed tokens in policy, if you write that | Can verify image signatures and attestations | Not part of the language | Not its purpose |
| Approval bound to one exact action | Private Intent: yes, single use. Barrier: no | Possible if you encode it in your policy and data | Possible for Kubernetes objects | Natural fit, a request names principal, action and resource | Signals and approvals are supported, bound by your workflow |
| Replay protection, expiry, revocation | Private Intent: yes, with in-memory state. Kubernetes gate: expiry of a trace with `--trace-ttl`, no replay protection or revocation. Rest of the barrier: no | You build it | You build it | You build it | Partly, through workflow design |
| Maturity | Young project | Widely used, large community | Widely used | Newer, with published formal analysis work | Widely used |

## Download size, checked 2026-12-23

The size of the command line tool each project publishes for macOS on Apple silicon, read from its latest GitHub release with `gh release view <tag> -R <repo> --json assets`. These tools do different jobs, so this says what you wait for on install and nothing about speed or features.

The Joltrin row was updated on 2026-12-24 for v5.19.0.

| Tool | Release | Asset | Size |
|---|---|---|---|
| Joltrin MCP server | v5.19.0 | `sop-mcp-server-darwin-arm64.gz` | 4.3 MiB |
| Temporal CLI | v1.11.0 | `temporal_cli_1.11.0_darwin_arm64.tar.gz` | 34.5 MiB |
| Gatekeeper `gator` | v3.24.0 | `gator-v3.24.0-darwin-arm64.tar.gz` | 39 MiB |
| Kyverno CLI | v1.20.0 | `kyverno-cli_v1.20.0_darwin_arm64.tar.gz` | 43.7 MiB |
| OPA | v1.23.3 | `opa_darwin_arm64` (uncompressed) | 60.2 MiB |
| Argo CLI | v4.1.8 | `argo-darwin-arm64.gz` | 76.5 MiB |

## Runtime guards for coding agents, checked 2026-12-02

These products check an agent's calls as they happen. The columns come from each vendor's own pages, linked below, not from a test run here. "Not stated" means the pages I read do not say, which is not the same as "no".

| What it does | Joltrin | [Microsoft Agent Governance Toolkit](https://opensource.microsoft.com/blog/2026/04/02/introducing-the-agent-governance-toolkit/) | [JFrog Agent Guard](https://jfrog.com/blog/agent-guard-control-ai-assets-before-they-become-shadow-ai/) | [Arcjet agent guards](https://arcjet.com/learn/prevent-irreversible-ai-agent-actions) |
|---|---|---|---|---|
| What it checks | Whether the steps a risky call depends on are already recorded | Each MCP tool call against policy before it runs | Which AI assets, MCP servers first, an agent may use, from project allow and deny policies | Each action against policy before it runs, such as blocking DROP and DELETE from a database tool |
| Policy language | Runbook of steps and required states | YAML, OPA Rego or Cedar | Allow and deny lists from the JFrog AI Catalog | Not stated |
| Record of decisions | Signed receipts, optional Merkle log | Append-only, hash-chained audit log | Not stated | Every decision recorded |
| Human approval | Single-use approval bound to the exact action (Private Intent) | Not stated | Not stated | Treated as a hold after a policy allow, resumed from a stored approval record |
| Requires an earlier step first | Yes, this is the main job | Not stated | Not stated | Not stated |
| License | MIT | MIT | Not checked | Not checked |

What this means: all three check a call against a rule. Joltrin's rule is about order, so it is a second layer to run next to them, not a replacement. If one of them already covers your rule, use it.

## Guardrails from model and platform vendors, checked 2026-12-13

The columns come from each vendor's own pages, linked below, not from a test run here. "Not stated" means the pages I read do not say, which is not the same as "no".

| What it does | Joltrin | [NVIDIA NeMo Guardrails](https://docs.nvidia.com/nemo/guardrails/v0.25.0/configure-guardrails/guardrail-catalog/tool-calling) | [OpenAI Agents SDK](https://developers.openai.com/api/docs/guides/agents/guardrails-approvals) | [Claude Code hooks and permissions](https://code.claude.com/docs/en/hooks) |
|---|---|---|---|---|
| What it checks | Whether the steps a risky call depends on are already recorded | Tool calls and tool results at the request and response boundary. A call must name a declared tool and match its JSON Schema, and a [judge model](https://docs.nvidia.com/nemo/guardrails/latest/configure-guardrails/guardrail-catalog/tool-safety-check) can check a tool's arguments | Input, output and tool guardrails that run automatically, and approvals for tools flagged as needing them | Permission rules, and `PreToolUse` hooks that run before a tool executes and can deny it |
| Where it runs | Where you call it: MCP tool, client hook, `gate` command, Kubernetes webhook | In your application's guardrails layer. The rails do not run the tools, your app does | In the SDK's run loop | Inside Claude Code |
| Requires an earlier step first | Yes, this is the main job | Not stated | Not stated | Not stated |
| Human approval | Single-use approval bound to one exact action (Private Intent) | Not stated | Yes. A flagged tool pauses the run until your app approves or rejects it | Permission prompts, and a `PermissionRequest` hook that can answer one |
| Needs your own code | A runbook and a recorder for steps | Rails configuration, and for structural checks an opt-in experimental engine | Guardrail and approval handlers in your app | Hook scripts you write or install |

What this means: these products check one call against a rule about that call, such as its shape, its content or who approved it. Joltrin checks a different thing, whether the work the call depends on has happened. That makes it a second layer next to them, not a replacement. Joltrin does not moderate content, validate argument schemas or judge intent, and these products do.

### Run Joltrin next to them

- **NeMo Guardrails:** `joltrin-nemo` in `bindings/nemo` runs a Joltrin gate check before a tool or a NeMo flow does anything. It is tested with `nemoguardrails` 0.25.0 on Python 3.12, and its README lists what did not install on other Python versions.
- **Claude Code, Codex and the Gemini CLI:** the pre-tool hook that `setup` adds checks the Joltrin barrier before a matching shell command runs. It refuses the command until its steps ran, and `--warn` only warns. What it cannot see is listed in [Agent protocols](AGENT_PROTOCOLS.md).
- **OpenAI Agents SDK:** the SDK supports MCP servers, so the Joltrin MCP server is the integration point. I have not tested it with the Agents SDK here.
- **Apple platforms:** the `JoltrinSwift` package in `bindings/swift-gate` checks a Joltrin decision before a Swift app action runs. I found no Apple product for guarding agent actions to compare it against.

## Where Joltrin is weaker today

- Policy engines are mature, reviewed and widely deployed. Joltrin is not.
- The verification barrier, including the Kubernetes gate, has no signed evidence, no action-bound approvals, no expiry, no replay protection and no revocation. A commit token is its whole trust boundary. Those controls exist in Private Intent, not yet in the gate.
- Private Intent keeps used nonces and approvals in memory, can record receipts in a Merkle log (`translog`) but does not by default, and a host that can edit its vault and engine can change policy.
- The Kubernetes gate is a single replica. Its state can be kept in a file with `--state-file`, which is one local file and not a replicated store.
- Enforcement is only as complete as the places you route through it.

## Where it may be worth using

- You want an agent told exactly which prior step is missing, in a form the agent can act on, without writing the policy and the state tracking yourself.
- Your rule is about order ("validate the backup before dropping the database") and not about who may do what.
- You can give the recording of steps to a different job than the agent being controlled.

OPA with external data, or a Cedar check plus your own step table, can express the same rule. Joltrin's case is that the trace and the refusal message come built in, not that the logic is impossible elsewhere.

## When not to use it

- You need an audited, widely adopted authorization layer. Use OPA, Kyverno or Cedar.
- You need steps run, retried and resumed. Use a workflow engine.
- You need the Kubernetes gate to reject forged evidence. It trusts anyone holding the commit token. Private Intent signs evidence, but it is not wired into the gate.
- You need highly available enforcement on Kubernetes today.
