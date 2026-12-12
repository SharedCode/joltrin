# joltrin-nemo

Runs a Joltrin gate check before a tool or a NeMo Guardrails flow does anything. The ordering rules come from `sop-mcp-server gate`, the same engine the Rust and Swift clients use. There is no second policy engine, and no GPU or API key is needed.

It answers one question NeMo's per-call rails do not: "has the step this one depends on already happened in this session?" For example, an agent that proposes `delete-node-pool` is stopped until `approve-pool-delete` is recorded, even when the call itself looks harmless.

## Try it

You need Python 3.12 for the NeMo part (that is what I tested; `nemoguardrails` 0.25.0 did not install on Python 3.14 in my check because its `annoy` dependency failed to build, and I did not try other versions), and a built `sop-mcp-server`. The base package has no dependencies and `requires-python` is 3.10, but only the fake-gate and real-gate guard tests were run outside 3.12 (on 3.14):

```bash
go build -o /tmp/sop-mcp-server ./cmd/sop-mcp-server
cd bindings/nemo
python3.12 -m venv .venv && .venv/bin/pip install -e '.[nemo,test]'
JOLTRIN_BIN=/tmp/sop-mcp-server .venv/bin/pytest -q
```

Without `JOLTRIN_BIN` the real-gate tests print a note and pass, and the NeMo tests use a fake gate. Without `nemoguardrails` the NeMo tests are not collected.

## Guard any Python tool

```python
from joltrin_nemo import Gate, guard_tool, BlockedByJoltrin

gate = Gate("runbooks.json", "gpu-node-pool-delete")

@guard_tool(gate, step="delete-node-pool", session=lambda: current_session_id())
def delete_node_pool(name): ...
```

If the gate blocks, the tool body does not run and `BlockedByJoltrin` says what to run first (`err.run_first`). Works for sync and async functions, so it fits any agent framework that calls plain Python tools. `examples/gpu-policy/runbooks.json` has a runbook for GPU operations.

## Use it in a NeMo Guardrails flow

```python
from nemoguardrails import LLMRails, RailsConfig
from joltrin_nemo.nemo import register

rails = LLMRails(RailsConfig.from_path("config"))
register(rails, gate)          # adds joltrin_check and joltrin_refusal
```

Add an input rail that calls them (`tests/rails/` is a working config):

```colang
define flow joltrin check
  $allowed = execute joltrin_check(session=$joltrin_session, step=$joltrin_step)
  if not $allowed
    $reason = execute joltrin_refusal(session=$joltrin_session, step=$joltrin_step)
    bot say "$reason"
    stop
```

Your app sets `joltrin_session` and `joltrin_step` as context variables. A blocked step never reaches the model, and a gate that cannot answer blocks instead of allowing.

## What is verified

- 18 tests pass with `nemoguardrails` 0.25.0 on Python 3.12: guard behavior with a fake gate, the same checks against a real `sop-mcp-server`, and NeMo rails driven by NeMo's own `TestChat` fake model. In that run a plain NeMo config passed `apply` to the model with no plan first, and with the Joltrin rail it was refused and the model was not called. That is a demonstration on one scripted conversation, not a benchmark, and it says nothing about NeMo's content or safety rails.
- Not tested: a real model, NVIDIA NIM or Nemotron, a GPU, NeMo Agent Toolkit.

## Limits

- Ordering only. The gate does not run the step and cannot tell whether it really happened. It cannot tell who ran an approval step, so run approvals from something the agent cannot call.
- The gate records a step as allowed when it answers, before the tool body runs. A failed tool still counts as done in that session.
- NeMo Guardrails 0.25 has its own tool-call and tool-result rails. This package is not wired in as one of those yet, because I could not confirm a stable way to add a custom one. It uses an input rail and Python actions, which are documented.
