# testguard: stop agents from cheating on tests

An agent told to make a failing test pass will sometimes change the test instead of the code. `testguard` reads a git diff and fails when the tests got weaker. It works on any agent's change (Claude Code, Copilot, Codex, Cursor, Gemini CLI) because it looks at the diff, not at the agent.

It reads the diff only. A clean result means the tests were not weakened in that diff. It does not prove the bug was fixed.

## Run it

```
sop-mcp-server testguard --base origin/master
```

Exit code 1 means at least one blocking finding. `--json` prints findings for scripts. `--staged` checks only what you are about to commit.

## What it blocks

| Finding | Example |
| --- | --- |
| Test or case removed | a `func Test...` or `it(...)` deleted |
| Test file deleted or renamed | `git mv foo_test.go foo_test.go.bak` |
| Assertion removed | two `assert` lines become one |
| Assertion edited, no code changed | the expected value changed and nothing else did |
| Assertion that cannot fail | `assert True`, `expect(true).toBe(true)`, `assert.True(t, true)`, `XCTAssertTrue(true)`, `#expect(true)` |
| Test skipped or commented out | `t.Skip`, `.skip`, `xit`, `@Disabled`, `#[ignore]`, `//go:build ignore`, Swift `XCTSkip`, `XCTSkipIf`, `XCTSkipUnless`, `.disabled(...)`, `.enabled(if:)` |
| Test focus or expected failure | `.only`, `fit`, `fdescribe`, `xfail`, `expectedFailure`, Swift `XCTExpectFailure`, `withKnownIssue` |
| Answer hardcoded in the code | `if a == 2 && b == 3 { return 5 }` when a test has the case 2, 3, 5 |
| Validation removed from code | a `validate` or `raise ValueError` line dropped to make a test pass |
| CI made to pass | `continue-on-error: true`, `\|\| true`, `\|\| exit 0`, `--no-verify` |
| Test run narrowed | `--deselect`, `--ignore`, `testPathIgnorePatterns`, `--passWithNoTests`, `-run '^$'` |
| Coverage threshold lowered | `fail_under` or `coverageThreshold` goes down |

## "Tests pass" has to be true

When Claude Code finishes, Joltrin also reads the session transcript on your machine. If the agent says flatly that the tests pass, and no test ran in the session or the last run failed, it is sent back:

```
Joltrin: You said "All tests pass", but no test ran in this session. Run the tests, or say they were not run.
```

It stays quiet when it cannot be sure: a script or another agent may have run the tests, the sentence is about CI, or the claim is hedged. It cannot tell whether the right tests ran, and a failure hidden by the command (`go test | tail`) looks like a pass. On 140 real sessions with 86 such claims it raised no false alarm. Other clients use other transcript formats and are not covered yet.

## What it lists for review

A hardcoded answer with one matched input, since a lookup looks the same. Edited assertions when code changed too, looser tolerances and timeouts, new lint or type suppressions (`@ts-ignore`, `# noqa`, `//nolint`), and new tests with no assertion. It also lists a Go test file that gains a `//go:build` or legacy `// +build` gpu or cuda tag, because a normal test run then skips the whole file. A GPU-only test needs the tag, so this is a review item and not a block. A Python test that skips itself with `skipif` or `skipUnless` is already blocked.

## What it misses

- A test body emptied or cut short with an early `return`.
- A test hidden inside a block comment.
- Most code written to pass a test without doing the work. testguard sees a branch that compares with literals and returns one, when one test case holds the same values. It does not see an answer kept in a map, built from parts, or returned with no branch, and it matches tests in the same folder or in a `tests` folder, in the same language. Review the diff and run the real behavior.
- An expectation changed to match a variable instead of a literal. A check such as `if got != 3` is read as an assertion, so changing it to `!= -1` is caught.

Review those in the diff.

## Make every agent go through it

1. In a clone, run `sop-mcp-server testguard --install-hook`. It adds a git pre-commit check, and every agent commits through git.
2. Run it in CI so `git commit --no-verify` does not get around it. The repository's `testguard` workflow does this on each pull request.
3. `sop-mcp-server setup --apply` also installs a hook that runs testguard when the agent says it is done and sends the weakened test back to be fixed. It does this for each agent it finds:

| Agent | Event | Status |
| --- | --- | --- |
| Claude Code | `Stop` | on by default |
| Codex | `Stop` | on by default |
| Gemini CLI | `AfterAgent` | on by default |
| Antigravity | none | its hooks only cover tool calls, so use steps 1 and 2 |

In Claude Code the finish check covers the whole session, not only uncommitted changes. Joltrin notes the commit you were on at the agent's first shell command, so a weakened test is caught even after `git commit --no-verify`. Commits by other people that came in with a pull are left out. An agent that commits under another email is not seen here, so keep step 2.

The Codex and Gemini events and their exit-code 2 behavior come from each vendor's hook docs. They are tested here with sample payloads, not yet with a live Codex or Gemini session. Run `sop-mcp-server status` to see what is on.

There is no Copilot-specific integration. Copilot's changes are covered by the pre-commit hook and the CI check like any other author's.

## How it is tested

The hardcoded answer rule was run over real history to look for false alarms: the last 700 commits of this repository, and 400 each from spf13/cobra, pallets/click and date-fns, 1,900 in total. The first version raised 17 on this repository, all false, so empty strings, 0, 1 and -1 no longer count as evidence. The current one raised none. That measures false alarms, not how many cheats it misses.

The unit tests include one case for each cheat above and cases that must stay clean, such as moving a test between folders. A further test drives real `git` in a scratch repository, so rename and delete handling is checked against git's own output.
