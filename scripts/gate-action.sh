#!/bin/sh
# Used by action.yml. Installs the joltrin binary if it is not already there, then asks the gate about one step.
# Exit 0 when the step is allowed, 1 when it is blocked, anything else on bad input. Inputs arrive as environment variables.
set -eu

bindir=${JOLTRIN_BIN_DIR:-$HOME/.joltrin/bin}
: "${GATE_RUNBOOKS:?runbooks is required}" "${GATE_WORKFLOW:?workflow is required}" "${GATE_STEP:?step is required}"
session=${GATE_SESSION:-local}

if [ ! -x "$bindir/sop-mcp-server" ]; then
  # Same installer as the README. It checks the release checksum. Set JOLTRIN_VERIFY=1 to also verify signed provenance.
  curl -fsSL https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.sh | JOLTRIN_NO_SETUP=1 JOLTRIN_BIN_DIR="$bindir" sh
fi

set +e
"$bindir/sop-mcp-server" gate --json --state-dir "${GATE_STATE_DIR:-.joltrin-state}" "$GATE_RUNBOOKS" "$GATE_WORKFLOW" "$session" "$GATE_STEP"
code=$?
set -e

if [ "$code" -eq 1 ]; then echo "joltrin blocked step \"$GATE_STEP\". Read the reason above and run the steps it names first." >&2; fi
exit "$code"
