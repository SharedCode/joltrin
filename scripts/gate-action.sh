#!/bin/sh
# Used by action.yml. Installs the joltrin binary if it is not already there, then asks the gate about one step.
# Exit 0 when the step is allowed, 1 when it is blocked, anything else on bad input. Inputs arrive as environment variables.
set -eu

bindir=${JOLTRIN_BIN_DIR:-$HOME/.joltrin/bin}
: "${GATE_RUNBOOKS:?runbooks is required}" "${GATE_WORKFLOW:?workflow is required}" "${GATE_STEP:?step is required}"
session=${GATE_SESSION:-local}

if [ ! -x "$bindir/sop-mcp-server" ]; then
  # Pin the installer to a reviewed commit so this action does not execute
  # whatever happens to be on master when a workflow runs.
  installer_commit=6edbc8cd3a12b7d8d7e10e3eb6b2c985c0589ac2
  installer_url="https://raw.githubusercontent.com/SharedCode/joltrin/$installer_commit/scripts/install.sh"
  curl -fsSL "$installer_url" |
    JOLTRIN_NO_SETUP=1 JOLTRIN_BIN_DIR="$bindir" sh
fi

set +e
"$bindir/sop-mcp-server" gate --json --state-dir "${GATE_STATE_DIR:-.joltrin-state}" "$GATE_RUNBOOKS" "$GATE_WORKFLOW" "$session" "$GATE_STEP"
code=$?
set -e

if [ "$code" -eq 1 ]; then echo "joltrin blocked step \"$GATE_STEP\". Read the reason above and run the steps it names first." >&2; fi
exit "$code"
