import asyncio
import os
import shutil
import tempfile

import pytest

from joltrin_nemo import BlockedByJoltrin, Decision, Gate, GateError, Result, guard_tool, parse_decision

ALLOWED = '{"decision":"allowed","trace":["plan","apply"]}'
BLOCKED = '{"decision":"blocked","reason":"apply needs plan","next":"apply","run_first":["plan"],"trace":[]}'


def fake_gate(stdout, returncode=0, calls=None):
    def run(args):
        if calls is not None:
            calls.append(list(args))
        return Result(stdout, "", returncode)

    return Gate("/runbooks.json", "infra", runner=run)


def test_parses_allowed_and_blocked():
    assert parse_decision(ALLOWED) == Decision(True, trace=("plan", "apply"))
    d = parse_decision(BLOCKED)
    assert not d.allowed and d.run_first == ("plan",) and d.reason == "apply needs plan"


def test_rejects_unknown_decision_and_bad_json():
    with pytest.raises(GateError):
        parse_decision('{"decision":"maybe"}')
    with pytest.raises(GateError):
        parse_decision("not json")


def test_missing_binary_gives_a_clear_error():
    gate = Gate("/r.json", "w", binary="/nonexistent/sop-mcp-server")
    with pytest.raises(GateError) as err:
        gate.check("s", "x")
    assert "JOLTRIN_BIN" in str(err.value)


def test_blocked_tool_never_runs_and_says_what_to_run_first():
    ran = []

    @guard_tool(fake_gate(BLOCKED, 1), "apply", "s1")
    def apply():
        ran.append(1)

    with pytest.raises(BlockedByJoltrin) as err:
        apply()
    assert ran == []
    assert err.value.run_first == ["plan"]
    assert "Run plan first" in str(err.value)


def test_allowed_tool_runs_and_keeps_its_result():
    @guard_tool(fake_gate(ALLOWED), "apply", lambda: "s1")
    def apply(x, y=1):
        return x + y

    assert apply(1, y=2) == 3


def test_async_tool_is_guarded_too():
    ran = []

    @guard_tool(fake_gate(BLOCKED, 1), "apply", "s1")
    async def apply():
        ran.append(1)

    with pytest.raises(BlockedByJoltrin):
        asyncio.run(apply())
    assert ran == []

    @guard_tool(fake_gate(ALLOWED), "apply", "s1")
    async def apply_ok():
        return "done"

    assert asyncio.run(apply_ok()) == "done"


def test_gate_failure_is_an_error_not_an_allow():
    gate = Gate("/r.json", "w", runner=lambda a: Result("", "boom", 3))

    @guard_tool(gate, "apply", "s1")
    def apply():
        return "ran"

    with pytest.raises(GateError):
        apply()


def test_gate_is_called_with_the_state_dir_and_step():
    calls = []
    gate = Gate("/r.json", "infra", state_dir="/state", runner=lambda a: (calls.append(list(a)), Result(ALLOWED, "", 0))[1])
    gate.check("s1", "plan")
    assert calls == [["gate", "--json", "--state-dir", "/state", "/r.json", "infra", "s1", "plan"]]


RUNBOOK = """{"workflows":{"infra":{
 "steps":[
  {"id":"plan","establishes":["planned"]},
  {"id":"apply","requires":["planned"],"establishes":["applied"]}],
 "safety":[{"name":"no-apply-without-plan","forbidden":"applied","requires":"planned"}]}}}"""


@pytest.fixture
def real_gate():
    binary = os.environ.get("JOLTRIN_BIN")
    if not binary:
        print("note: set JOLTRIN_BIN to a built sop-mcp-server to run the real-gate tests")
        return None
    d = tempfile.mkdtemp()
    path = os.path.join(d, "runbooks.json")
    with open(path, "w") as f:
        f.write(RUNBOOK)
    yield Gate(path, "infra", state_dir=os.path.join(d, "state"))
    shutil.rmtree(d, ignore_errors=True)


def test_real_gate_blocks_apply_until_plan(real_gate):
    if real_gate is None:
        return
    first = real_gate.check("s1", "apply")
    assert not first.allowed and first.run_first == ("plan",)
    assert real_gate.check("s1", "plan").allowed
    assert real_gate.check("s1", "apply") == Decision(True, trace=("plan", "apply"))


def test_real_gate_guarded_tool_order(real_gate):
    if real_gate is None:
        return
    ran = []

    @guard_tool(real_gate, "apply", "g1")
    def apply():
        ran.append("apply")

    @guard_tool(real_gate, "plan", "g1")
    def plan():
        ran.append("plan")

    with pytest.raises(BlockedByJoltrin):
        apply()
    plan()
    apply()
    assert ran == ["plan", "apply"]


def test_real_gate_reset_forgets_the_session(real_gate):
    if real_gate is None:
        return
    real_gate.check("r1", "plan")
    real_gate.reset("r1")
    assert not real_gate.check("r1", "apply").allowed


def test_an_unexpected_exit_code_is_an_error_even_with_output():
    for code in (2, 3, 137):
        gate = Gate("/r.json", "w", runner=lambda a, c=code: Result(ALLOWED, "killed", c))
        with pytest.raises(GateError):
            gate.check("s", "x")


def test_blocked_exit_code_with_json_is_a_decision():
    assert not Gate("/r.json", "w", runner=lambda a: Result(BLOCKED, "", 1)).check("s", "apply").allowed


def test_values_that_look_like_flags_never_reach_the_binary():
    calls = []
    gate = Gate("/r.json", "w", runner=lambda a: (calls.append(a), Result(ALLOWED, "", 0))[1])
    for session, step in [("s1", "--reset"), ("s1", "--json"), ("--reset", "plan"), ("../x", "plan"), ("a b", "plan"), ("s1", "")]:
        with pytest.raises(GateError):
            gate.check(session, step)
    assert calls == []


@pytest.mark.parametrize("runbooks,workflow", [("-x.yaml", "wf"), ("rb.yaml", "--reset"), ("", "wf"), ("rb.yaml", "")])
def test_gate_refuses_runbooks_or_workflow_that_read_as_flags(runbooks, workflow):
    with pytest.raises(GateError):
        Gate(runbooks, workflow, runner=lambda args: Result("", "", 0))


def test_environment_cannot_select_an_unrelated_executable(monkeypatch):
    monkeypatch.setenv("JOLTRIN_BIN", "/bin/echo")
    with pytest.raises(GateError) as rejected:
        Gate("/r.json", "w").check("s", "plan")
    assert "absolute path to sop-mcp-server" in str(rejected.value)
