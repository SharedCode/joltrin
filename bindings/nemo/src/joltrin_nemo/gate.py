"""Ask `sop-mcp-server gate` whether a step may run. Mirrors the Rust joltrin-gate crate."""

from __future__ import annotations

import asyncio
import json
import os
import re
import shutil
import stat
import subprocess
from dataclasses import dataclass
from typing import Callable, Optional, Sequence

BIN_ENV = "JOLTRIN_BIN"

# The gate reads any "--json" or "--reset" in its arguments as a flag, so a value that starts with a dash
# could change what a call does. Session names are limited the same way the gate limits them.
_SESSION = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$")


class GateError(RuntimeError):
    """The gate could not answer. This is not the same as blocked."""


@dataclass(frozen=True)
class Decision:
    allowed: bool
    reason: str = ""
    next: str = ""
    run_first: tuple = ()
    trace: tuple = ()

    def as_dict(self) -> dict:
        return {
            "allowed": self.allowed,
            "reason": self.reason,
            "next": self.next,
            "run_first": list(self.run_first),
            "trace": list(self.trace),
        }


@dataclass(frozen=True)
class Result:
    stdout: str
    stderr: str
    returncode: int


Runner = Callable[[Sequence[str]], Result]


def _validate(session: str, step: str) -> None:
    if not _SESSION.match(session):
        raise GateError(f"session {session!r} must be 1 to 128 letters, digits, dots, dashes or underscores, and start with a letter or digit")
    if not step or step.startswith("-"):
        raise GateError(f"step {step!r} must not be empty or start with a dash")


def parse_decision(text: str) -> Decision:
    try:
        wire = json.loads(text)
        kind = wire["decision"]
    except (ValueError, KeyError, TypeError) as exc:
        raise GateError(f"unexpected gate output: {exc}") from exc
    trace = tuple(wire.get("trace") or ())
    if kind == "allowed":
        return Decision(True, trace=trace)
    if kind == "blocked":
        return Decision(
            False,
            reason=wire.get("reason", ""),
            next=wire.get("next", ""),
            run_first=tuple(wire.get("run_first") or ()),
            trace=trace,
        )
    raise GateError(f"unknown decision {kind!r}")


def _gate_executable() -> str:
    configured = os.environ.get(BIN_ENV)
    if configured:
        if not os.path.isabs(configured) or os.path.basename(configured) not in (
            "sop-mcp-server", "sop-mcp-server.exe"
        ):
            raise GateError(f"{BIN_ENV} must be an absolute path to sop-mcp-server")
        path = configured
    else:
        path = shutil.which("sop-mcp-server")
        if not path:
            raise GateError(f"Install sop-mcp-server or set {BIN_ENV} to its path")
    resolved = os.path.realpath(path)
    try:
        info = os.stat(resolved)
    except OSError as exc:
        raise GateError(f"Check {BIN_ENV}: {exc}") from exc
    if not stat.S_ISREG(info.st_mode) or not os.access(resolved, os.X_OK):
        raise GateError(f"{BIN_ENV} must point to an executable file")
    if os.name == "posix" and (
        info.st_uid not in (0, os.geteuid()) or info.st_mode & (stat.S_IWGRP | stat.S_IWOTH)
    ):
        raise GateError(f"Check ownership and write permissions on {resolved}")
    return resolved


def _process_runner(binary: Optional[str]) -> Runner:
    def run(args: Sequence[str]) -> Result:
        exe = binary or _gate_executable()
        try:
            done = subprocess.run(
                [exe, *args], capture_output=True, text=True, encoding="utf-8", errors="replace", check=False
            )
        except OSError as exc:
            raise GateError(
                f"could not start {exe} ({exc}). Install sop-mcp-server or set {BIN_ENV} to its path"
            ) from exc
        return Result(done.stdout, done.stderr, done.returncode)

    return run


class Gate:
    """One runbook file and one workflow. The gate remembers allowed steps per session."""

    def __init__(
        self,
        runbooks: str,
        workflow: str,
        state_dir: Optional[str] = None,
        binary: Optional[str] = None,
        runner: Optional[Runner] = None,
    ) -> None:
        # The gate reads a leading dash as a flag, so refuse one in these positional values.
        for name, value in (("runbooks", str(runbooks)), ("workflow", workflow)):
            if not value or value.startswith("-"):
                raise GateError(f"{name} {value!r} must not be empty or start with a dash")
        self.runbooks = str(runbooks)
        self.workflow = workflow
        self.state_dir = str(state_dir) if state_dir else None
        self._run = runner or _process_runner(binary)

    def _state_args(self) -> list:
        return ["--state-dir", self.state_dir] if self.state_dir else []

    def check(self, session: str, step: str) -> Decision:
        _validate(session, step)
        out = self._run(["gate", "--json", *self._state_args(), self.runbooks, self.workflow, session, step])
        # The gate exits 0 when allowed and 1 when blocked, and prints the decision as JSON in both
        # cases. Any other exit code is a failure, even if something was printed.
        if out.returncode in (0, 1) and out.stdout.strip():
            return parse_decision(out.stdout)
        raise GateError(self._failure(out))

    async def check_async(self, session: str, step: str) -> Decision:
        return await asyncio.to_thread(self.check, session, step)

    def reset(self, session: str) -> None:
        _validate(session, "x")
        out = self._run(["gate", "--reset", *self._state_args(), self.runbooks, self.workflow, session])
        if out.returncode != 0:
            raise GateError(self._failure(out))

    @staticmethod
    def _failure(out: Result) -> str:
        text = out.stderr.strip()
        if out.returncode == 2:
            return f"gate rejected the request: {text}"
        return f"gate failed: {text or 'exit status ' + str(out.returncode)}"
