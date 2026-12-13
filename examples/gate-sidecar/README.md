# Gate sidecar

`sop-mcp-server gate-serve` runs the gate as a small HTTP service, so a container next to your agent, or Envoy itself, can ask "may this step run now?" and get a 200 or a 403. It is the same engine as `sop-mcp-server gate`, with the steps it allowed kept per session.

```
POST /v1/check       {"session":"s1","step":"apply"}   200 allowed, 403 blocked, with run_first
ANY  /ext-authz/...  Envoy and Istio external authorization, reads x-joltrin-session and x-joltrin-step
GET  /healthz
```

It listens on `127.0.0.1:8787`. Any other address needs `--token-file`, and callers send `Authorization: Bearer TOKEN`. Requests with no step are denied.

## Run it in a container

```bash
docker build -f deploy/gate-sidecar/Dockerfile -t joltrin-gate:dev .
mkdir -p /tmp/gate && cp runbooks.json /tmp/gate/ && echo -n "$(openssl rand -hex 24)" > /tmp/gate/token
docker run -d -p 8787:8787 -v /tmp/gate:/etc/joltrin:ro joltrin-gate:dev   # workflow "default"
curl -s -X POST localhost:8787/v1/check -H "Authorization: Bearer $(cat /tmp/gate/token)" \
  -d '{"session":"s1","step":"apply"}'
```

To use another workflow, pass it as the command: `joltrin-gate:dev --token-file /etc/joltrin/token /etc/joltrin/runbooks.json gpu-node-pool-delete`. `examples/gpu-policy/runbooks.json` has GPU operations.

## Put it behind Istio and Envoy

`istio-demo.sh` builds a throwaway kind cluster, installs Istio with the gate as an external authorizer, and checks five requests through the real proxy:

```bash
export PATH=/path/to/istio/bin:$PATH      # istioctl
docker build -f deploy/gate-sidecar/Dockerfile -t joltrin-gate:dev .
bash examples/gate-sidecar/istio-demo.sh  # ends with: PASS
```

An `AuthorizationPolicy` with `action: CUSTOM` sends every request to `web` through the gate first. The caller names its session and step in two headers. `apply` before `plan` gets a 403 from the proxy and never reaches the app. After `plan`, it is a 200. A different session is still blocked, and a request with no headers is denied.

## What was run

- Go tests for every route, the token, bad input, concurrency and the loopback rule.
- The container with a mounted runbook and token: 401 without a token, 403 then 200 then 200 for apply, plan, apply.
- `istio-demo.sh` on kind with Istio 1.24.2: PASS.

## What was not

- **NVIDIA GPUs.** The gate does not care what hardware the agent container uses. For a GPU agent you add the usual `nvidia.com/gpu` limit to that container. I did not run it on a GPU.
- **Apple's `container` tool.** It was not installed here, so I did not try it. The image is a normal Linux image.
- **Several replicas.** The gate keeps each session's steps in files in its own pod, so run one replica, or give each caller sticky routing.

## Limits

- It checks order only. It cannot tell who approved a step. If a caller can send the approval step itself, it can approve itself, so keep approval steps behind something the agent cannot call.
- The gate records a step when it allows it, before the request runs. A request that is allowed and then fails still counts as done in that session.
- The token sits in the Istio mesh config in this example. Treat that config as a secret, and keep the gate's Service reachable only from the mesh.
- A retry of an allowed request records the step again, which the runbook accepts. Steps that must run once need a rule in the runbook.
