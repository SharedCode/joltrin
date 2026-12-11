# GPU Kubernetes policy pack

A runbook file for Joltrin's gate. It makes the risky GPU operations an agent might attempt wait for the steps that should come first.

| Workflow | Blocked until |
| --- | --- |
| `gpu-model-rollout` | health, GPU capacity, quota and rollback readiness are checked and the rollout is approved |
| `gpu-node-maintenance` | the node is cordoned, running jobs are listed and the eviction is approved, before `drain-node` |
| `gpu-node-pool-delete` | the config is exported, nodes are drained and the delete is approved, before `delete-node-pool` |
| `dcgm-alert-rules-edit` | the rule diff is reviewed and the change is approved, before `apply-alert-rules` |

## Try it

Needs a built `sop-mcp-server` (`go build -o /tmp/sop-mcp-server ./cmd/sop-mcp-server`). Nothing here touches a cluster.

```bash
sop-mcp-server check examples/gpu-policy/runbooks.json
sop-mcp-server try examples/gpu-policy/runbooks.json gpu-node-pool-delete delete-node-pool
```

The second command exits 1 and says to run `approve-pool-delete` first. In order, every step is allowed:

```bash
sop-mcp-server try examples/gpu-policy/runbooks.json gpu-node-pool-delete \
  export-node-pool-config drain-all-nodes approve-pool-delete delete-node-pool
```

To use it with an agent, point `setup` at the file: `sop-mcp-server setup --apply --runbooks examples/gpu-policy/runbooks.json`. Map each step name to the command your agent runs, such as `kubectl drain`.

## What it does not do

- It checks order only. It does not run `kubectl`, and it cannot tell whether a step really happened. The agent reports each step.
- It cannot tell who ran an approval step. If the agent can call `approve-pool-delete` itself, it can approve its own delete. Run approval steps from a tool the agent cannot reach, such as a hook or a person at a prompt.
- A drain with no running jobs still needs the approval step. The gate cannot say "only when jobs are running".
- It was tested with the gate and `try`. It has not been run against a real cluster or GPU Operator.
