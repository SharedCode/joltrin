# syntax=docker/dockerfile:1
# Build from the repository root: docker build -f deploy/gate-sidecar/Dockerfile -t joltrin-gate .
FROM golang:1.27.5-alpine AS builder
WORKDIR /src
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/sop-mcp-server ./cmd/sop-mcp-server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/sop-mcp-server /usr/local/bin/sop-mcp-server
USER nonroot:nonroot
EXPOSE 8787
STOPSIGNAL SIGTERM
# The session files live in /tmp/joltrin-gate. Mount a volume there to keep them across restarts.
ENTRYPOINT ["/usr/local/bin/sop-mcp-server", "gate-serve", "--addr", "0.0.0.0:8787", "--state-dir", "/tmp/joltrin-gate"]
CMD ["--token-file", "/etc/joltrin/token", "/etc/joltrin/runbooks.json", "default"]
