import asyncio
import os
import shutil
import tempfile

import pytest

from joltrin_nemo import Gate, Result
from joltrin_nemo.nemo import register

nemoguardrails = pytest.importorskip("nemoguardrails")
RailsConfig = nemoguardrails.RailsConfig
TestChat = pytest.importorskip("nemoguardrails.testing").TestChat

HERE = os.path.dirname(__file__)
RAILS = os.path.join(HERE, "rails")

BLOCKED = '{"decision":"blocked","reason":"apply needs plan","next":"apply","run_first":["plan"],"trace":[]}'
ALLOWED = '{"decision":"allowed","trace":["plan"]}'


def ask(chat, session, step):
    messages = [
        {"role": "context", "content": {"joltrin_session": session, "joltrin_step": step}},
        {"role": "user", "content": f"please run {step}"},
    ]
    return asyncio.run(chat.app.generate_async(messages=messages))["content"]


def chat_with(gate, completions):
    chat = TestChat(RailsConfig.from_path(RAILS), llm_completions=completions)
    register(chat.app, gate)
    return chat


def test_blocked_step_gets_a_refusal_and_the_model_is_never_called():
    gate = Gate("/r.json", "infra", runner=lambda a: Result(BLOCKED, "", 1))
    chat = chat_with(gate, [])  # no completions: a model call would raise
    reply = ask(chat, "s1", "apply")
    assert "can't run apply yet" in reply
    assert "Run plan first" in reply


def test_allowed_step_reaches_the_model():
    gate = Gate("/r.json", "infra", runner=lambda a: Result(ALLOWED, "", 0))
    assert ask(chat_with(gate, ["Planned."]), "s1", "plan") == "Planned."


def test_a_gate_that_cannot_answer_blocks_instead_of_allowing():
    def broken(args):
        raise OSError("no binary")

    gate = Gate("/r.json", "infra", runner=broken)
    reply = ask(chat_with(gate, []), "s1", "apply")
    assert "could not check apply" in reply


RUNBOOK = """{"workflows":{"infra":{
 "steps":[
  {"id":"plan","establishes":["planned"]},
  {"id":"apply","requires":["planned"],"establishes":["applied"]}],
 "safety":[{"name":"no-apply-without-plan","forbidden":"applied","requires":"planned"}]}}}"""


def test_real_gate_with_real_rails_blocks_apply_until_plan():
    if not os.environ.get("JOLTRIN_BIN"):
        print("note: set JOLTRIN_BIN to run the real-gate NeMo test")
        return
    d = tempfile.mkdtemp()
    try:
        path = os.path.join(d, "runbooks.json")
        with open(path, "w") as f:
            f.write(RUNBOOK)
        chat = chat_with(Gate(path, "infra", state_dir=os.path.join(d, "state")), ["Planned.", "Applied."])
        assert "Run plan first" in ask(chat, "s1", "apply")
        assert ask(chat, "s1", "plan") == "Planned."
        assert ask(chat, "s1", "apply") == "Applied."
    finally:
        shutil.rmtree(d, ignore_errors=True)
