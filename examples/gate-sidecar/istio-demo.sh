#!/usr/bin/env bash
# Envoy external authorization with the gate, on a throwaway kind cluster. Needs docker, kind, kubectl,
# istioctl on PATH, and the image: docker build -f deploy/gate-sidecar/Dockerfile -t joltrin-gate:dev .
set -euo pipefail
cd "$(dirname "$0")"
CLUSTER=gate-lab
kind delete cluster --name $CLUSTER >/dev/null 2>&1 || true
kind create cluster --name $CLUSTER --wait 120s >/dev/null
kind load docker-image joltrin-gate:dev --name $CLUSTER >/dev/null
TOKEN=$(openssl rand -hex 24)
sed "s/TOKEN/$TOKEN/" mesh-config.yaml | istioctl install -y -f - >/dev/null
kubectl -n istio-system rollout status deploy/istiod --timeout=180s >/dev/null
kubectl apply -f gate.yaml >/dev/null
kubectl -n joltrin-system create secret generic joltrin-gate-token --from-literal=token="$TOKEN" >/dev/null
kubectl apply -f app.yaml >/dev/null
kubectl -n joltrin-system rollout status deploy/joltrin-gate --timeout=180s >/dev/null
for d in web client; do kubectl -n demo rollout status deploy/$d --timeout=240s >/dev/null; done

call() { # session step -> status code
  kubectl -n demo exec deploy/client -c curl -- curl -s -o /dev/null -w '%{http_code}' \
    -H "x-joltrin-session: $1" -H "x-joltrin-step: $2" http://web:5678/
}
expect() { # label want got
  if [ "$2" != "$3" ]; then echo "FAIL $1: want $2, got $3"; exit 1; fi
  echo "ok   $1 -> $3"
}
sleep 5   # let the sidecar proxies pick up the policy
expect "apply before plan is stopped at the proxy" 403 "$(call s1 apply)"
expect "no step headers is denied" 403 "$(kubectl -n demo exec deploy/client -c curl -- curl -s -o /dev/null -w '%{http_code}' http://web:5678/)"
expect "plan is allowed" 200 "$(call s1 plan)"
expect "apply after plan is allowed" 200 "$(call s1 apply)"
expect "another session is still blocked" 403 "$(call s2 apply)"
echo "PASS"
echo "remove the lab with: kind delete cluster --name $CLUSTER"
