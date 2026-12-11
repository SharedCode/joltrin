"""Register Joltrin checks as NeMo Guardrails actions.

Needs `pip install joltrin-nemo[nemo]`. Colang 1.0 can then call them:

    define flow joltrin check
      $allowed = execute joltrin_check(session=$joltrin_session, step=$joltrin_step)
      if not $allowed
        $reason = execute joltrin_refusal(session=$joltrin_session, step=$joltrin_step)
        bot say "$reason"
        stop

The calling application sets `joltrin_session` and `joltrin_step` as context variables. A flow
in `rails.input.flows` runs before the model is called.
"""

from __future__ import annotations

from typing import Any

from .gate import Gate


def register(rails: Any, gate: Gate, check_name: str = "joltrin_check", refusal_name: str = "joltrin_refusal") -> None:
    """Add two actions to an LLMRails object. A step the gate cannot answer for blocks, not allows."""

    async def joltrin_check(session: str, step: str) -> bool:
        try:
            return (await gate.check_async(session, step)).allowed
        except Exception:
            return False

    async def joltrin_refusal(session: str, step: str) -> str:
        # Only called after joltrin_check blocked, and a blocked step records nothing, so asking
        # again returns the same answer and says what to run first.
        try:
            decision = await gate.check_async(session, step)
        except Exception as exc:
            return f"I could not check {step} with Joltrin, so I did not run it ({exc})."
        if decision.allowed:
            return f"{step} is allowed."
        first = f" Run {', '.join(decision.run_first)} first." if decision.run_first else ""
        return f"I can't run {step} yet: {decision.reason}.{first}"

    rails.register_action(joltrin_check, check_name)
    rails.register_action(joltrin_refusal, refusal_name)
