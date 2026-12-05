#!/bin/sh
set -eu

root=$(CDPATH='' cd "$(dirname "$0")" && pwd)
machine=$(uname -m)

case "$machine" in
  x86_64|amd64) binary="$root/sop-mcp-server-amd64" ;;
  arm64|aarch64) binary="$root/sop-mcp-server-arm64" ;;
  *) printf 'Joltrin MCP does not support this CPU: %s\n' "$machine" >&2; exit 2 ;;
esac

if [ ! -x "$binary" ]; then
  printf 'Joltrin MCP binary is missing or not executable: %s\n' "$binary" >&2
  exit 2
fi

exec "$binary" "$@"
