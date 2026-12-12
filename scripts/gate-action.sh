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
  installer_sha256=407c45017ac3a5dca22e549a22d45ded75289031006e935d143a04b50b159660
  installer_url="https://raw.githubusercontent.com/SharedCode/joltrin/$installer_commit/scripts/install.sh"
  installer_file=$(mktemp)
  trap 'rm -f "$installer_file"' 0 HUP INT TERM
  curl -fsSL "$installer_url" -o "$installer_file"
  if command -v sha256sum >/dev/null 2>&1; then
    printf '%s  %s\n' "$installer_sha256" "$installer_file" | sha256sum -c -
  elif command -v shasum >/dev/null 2>&1; then
    printf '%s  %s\n' "$installer_sha256" "$installer_file" | shasum -a 256 -c -
  else
    echo 'cannot verify the pinned installer: no SHA-256 utility found' >&2
    exit 1
  fi
  JOLTRIN_NO_SETUP=1 JOLTRIN_BIN_DIR="$bindir" sh "$installer_file"
  rm -f "$installer_file"
  trap - 0 HUP INT TERM
fi

set +e
"$bindir/sop-mcp-server" gate --json --state-dir "${GATE_STATE_DIR:-.joltrin-state}" "$GATE_RUNBOOKS" "$GATE_WORKFLOW" "$session" "$GATE_STEP"
code=$?
set -e

if [ "$code" -eq 1 ]; then echo "joltrin blocked step \"$GATE_STEP\". Read the reason above and run the steps it names first." >&2; fi
exit "$code"
