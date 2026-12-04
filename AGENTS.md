# Agent instructions

Joltrin is a Go module (`github.com/sharedcode/joltrin/v5`) with a static site under `demo/`, `demo-agents/`, `docs/` and `sop-arena/`. Human contributors: see `.github/CONTRIBUTING.md`.

## Commands

- Unit tests: `go test ./...` or `scripts/run_all_tests.sh`
- Race detector: `go test -race ./verify/... ./tools/... ./cmd/...`
- One package: `go test ./path/to/pkg -run TestName -count=1`
- Site: `npm ci`, `scripts/build-site.sh`, `npx playwright test --project=chromium`

## Joltrin in your agent

AGENTS.md is guidance. To have Joltrin check an agent's risky steps, register the MCP server: `sop-mcp-server setup --apply` for Claude Code, Codex and the Gemini CLI, or `sop-mcp-server setup --vscode` or `--cursor` in a project folder for VS Code and Cursor.

Run `sop-mcp-server testguard --install-hook` once in a clone. Every `git commit` then runs testguard on the staged changes, whichever agent made the commit.

Run `sop-mcp-server testguard --base origin/master` before you finish. It exits 1 if a test, an assertion or a skip was removed or added to get green.

## When a test fails

Fix the code, not the test. A failing test is a statement of required behavior.

- Do not delete, skip (`t.Skip`), or comment out a failing test or case.
- Do not loosen an assertion, widen a tolerance, or change an expected value to match the current output.
- Do not relax input validation or error handling to get a green run.
- Change a test only when the requirement itself changed. Say why in the PR, and show the old and new expectation.
- If you cannot reproduce the failure, say so. Do not guess a fix.

Add a regression test that fails before your fix and passes after it. Run it before the fix to confirm it fails for the right reason.

## Before you finish

Run the audit below on your own diff and fix anything it flags.

```sh
BASE=origin/master
# assertions or cases removed or changed in tests
git diff $BASE...HEAD -U0 -- '*_test.go' '*.spec.ts' | grep -E '^-[^-]' 
# tests newly skipped or disabled
git diff $BASE...HEAD -U0 -- '*_test.go' '*.spec.ts' | grep -E '^\+.*(t\.Skip|\.skip\(|test\.fixme|//\s*func Test)'
# tolerance or timeout changes
git diff $BASE...HEAD -U0 | grep -E '^\+.*(Timeout|Tolerance|Epsilon|InDelta)'
```

## Review checklist

- [ ] Every removed or edited assertion has a reason that is about the requirement, not the failure.
- [ ] No test or table case was deleted to make the run pass.
- [ ] No new `t.Skip`, `.skip`, `test.fixme`, or commented-out test.
- [ ] No validation, error check, or auth check was relaxed.
- [ ] A new test fails on the old code and passes on the new code.
- [ ] The change fixes the cause, not only the symptom the test happened to hit.
- [ ] The diff touches nothing unrelated.
