"""Wrap a tool so it runs only when the gate allows its step."""

from __future__ import annotations

import functools
import inspect
from typing import Any, Callable

from .gate import Decision, Gate


class BlockedByJoltrin(Exception):
    """Raised instead of running the tool. `run_first` lists the steps to run before it."""

    def __init__(self, step: str, decision: Decision) -> None:
        self.step = step
        self.decision = decision
        self.run_first = list(decision.run_first)
        first = f" Run {', '.join(self.run_first)} first." if self.run_first else ""
        super().__init__(f"{step} is blocked: {decision.reason}.{first}")


def guard_tool(gate: Gate, step: str, session: Callable[[], str] | str) -> Callable[[Callable], Callable]:
    """Decorator. The tool body does not run unless `gate` allows `step` for the session.

    `session` is a string, or a function that returns the current session id.
    The gate records the step as allowed when it answers, before the tool body runs.
    """

    def wrap(fn: Callable) -> Callable:
        def current() -> str:
            return session() if callable(session) else session

        if inspect.iscoroutinefunction(fn):

            @functools.wraps(fn)
            async def run_async(*args: Any, **kwargs: Any) -> Any:
                decision = await gate.check_async(current(), step)
                if not decision.allowed:
                    raise BlockedByJoltrin(step, decision)
                return await fn(*args, **kwargs)

            return run_async

        @functools.wraps(fn)
        def run(*args: Any, **kwargs: Any) -> Any:
            decision = gate.check(current(), step)
            if not decision.allowed:
                raise BlockedByJoltrin(step, decision)
            return fn(*args, **kwargs)

        return run

    return wrap
