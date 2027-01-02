#!/usr/bin/env bash
# Needs DATAPATH. REDIS_PORT and WAIT_SECONDS are optional.
set -euo pipefail
port=${REDIS_PORT:-6379}
deadline=$((SECONDS + ${WAIT_SECONDS:-120}))

# An open port is not enough: Redis accepts connections while it is still loading.
answers() {
  (
    exec 3<>"/dev/tcp/127.0.0.1/$port" || exit 1
    printf 'PING\r\n' >&3
    IFS= read -r -t 2 reply <&3 && [ "${reply%$'\r'}" = "+PONG" ]
  ) 2>/dev/null
}

until answers; do
  if [ "$SECONDS" -ge "$deadline" ]; then
    echo "::error::Redis did not answer PING on 127.0.0.1:$port in ${WAIT_SECONDS:-120}s"
    exit 1
  fi
  sleep 1
done
mkdir -p "$DATAPATH"
echo "Redis answers on port $port. Data folder: $DATAPATH"
