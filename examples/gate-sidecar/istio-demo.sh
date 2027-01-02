#!/usr/bin/env bash
# The gate as Istio's external authorizer, on a throwaway kind cluster. Needs docker, kind, kubectl,
# istioctl on PATH, and the image: docker build -f deploy/gate-sidecar/Dockerfile -t joltrin-gate:dev .
set -euo pipefail
cd "$(dirname "$0")"
CLUSTER=gate-lab
for tool in docker kind kubectl istioctl openssl; do
  command -v "$tool" >/dev/null || { echo "missing: $tool" >&2; exit 2; }
done
docker image inspect joltrin-gate:dev >/dev/null 2>&1 || {
  echo "build the image first, from the repository root: docker build -f deploy/gate-sidecar/Dockerfile -t joltrin-gate:dev ." >&2; exit 2; }
k() { kubectl --context "kind-$CLUSTER" "$@"; }

kind delete cluster --name $CLUSTER >/dev/null 2>&1 || true
kind create cluster --name $CLUSTER --wait 120s >/dev/null
kind load docker-image joltrin-gate:dev --name $CLUSTER >/dev/null
TOKEN=$(openssl rand -hex 24)
sed "s/TOKEN/$TOKEN/" mesh-config.yaml | istioctl --context "kind-$CLUSTER" install -y -f - >/dev/null; echo  # istioctl ends without a newline
k apply -f gate.yaml >/dev/null
k -n joltrin-system create secret generic joltrin-gate-token --from-literal=token="$TOKEN" >/dev/null
k apply -f app.yaml >/dev/null
k -n joltrin-system rollout status deploy/joltrin-gate --timeout=120s >/dev/null || {
  echo "the gate did not start, its log:" >&2; k -n joltrin-system logs deploy/joltrin-gate -c gate --tail=5 >&2; exit 1; }
for d in web client approver; do k -n demo rollout status deploy/$d --timeout=240s >/dev/null; done

# status code of a curl run from a workload. 000 means the connection was refused before any HTTP.
from() { local who=$1; shift; k -n demo exec "deploy/$who" -c curl -- curl -s -m 10 -o /dev/null -w '%{http_code}' "$@" || true; }
call() { # who session step [extra curl args]
  local who=$1 session=$2 step=$3; shift 3
  from "$who" -H "x-joltrin-session: $session" -H "x-joltrin-step: $step" "$@" http://web:5678/
}
expect() { # label want got
  if [ "$2" != "$3" ]; then echo "FAIL $1: want $2, got $3"; exit 1; fi
  echo "ok   $1 -> $3"
}
# The proxies pick up the policy a moment after they start. A throwaway session shows when.
for _ in $(seq 1 30); do [ "$(call client warmup plan)" = 200 ] && [ "$(from client http://web:5678/)" = 403 ] && break; sleep 1; done

FORGED='x-forwarded-client-cert: By=spiffe://cluster.local/ns/demo/sa/web;Hash=aa;Subject="";URI=spiffe://cluster.local/ns/demo/sa/approver'
expect "apply before plan is stopped at the proxy" 403 "$(call client s1 apply)"
expect "no step headers is denied" 403 "$(from client http://web:5678/)"
expect "the agent can plan" 200 "$(call client s1 plan)"
expect "the agent cannot approve its own plan" 403 "$(call client s1 approve)"
expect "a forged identity header does not help" 403 "$(call client s1 approve -H "$FORGED")"
expect "neither do two of them" 403 "$(call client s1 approve -H "$FORGED" -H "$FORGED")"
expect "apply is still blocked after those tries" 403 "$(call client s1 apply)"
expect "the approver can approve, extra headers or not" 200 "$(call approver s1 approve -H "$FORGED" -H "$FORGED")"
expect "now the agent can apply" 200 "$(call client s1 apply)"
expect "another session is still blocked" 403 "$(call client s2 apply)"
expect "the agent cannot reach the gate, even with the token" 000 \
  "$(from client -H "Authorization: Bearer $TOKEN" http://joltrin-gate.joltrin-system:8787/healthz)"
echo "PASS"
echo "remove the lab with: kind delete cluster --name $CLUSTER"
