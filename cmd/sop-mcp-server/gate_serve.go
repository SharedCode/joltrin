package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"

	"strings"
	"sync"
	"time"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

const gateServeUsage = `usage: sop-mcp-server gate-serve [--addr HOST:PORT] [--state-dir DIR] [--token-file FILE] <runbooks.json> <workflow>

Runs the gate as a small HTTP service, for a sidecar container or a local
agent. It answers the same question as "gate", and keeps the steps it allowed
for each session.

  POST /v1/check      {"session":"s1","step":"apply"}  200 allowed, 403 blocked
  ANY  /ext-authz/... Envoy and Istio external authorization (HTTP). Reads the
                      x-joltrin-session and x-joltrin-step request headers.
                      200 allowed, 403 blocked or missing headers.
  GET  /healthz       200 ok

The default address is 127.0.0.1:8787. Any other address needs --token-file, and
callers send "Authorization: Bearer TOKEN". Requests are handled one at a time,
so two callers cannot record the same step twice.
`

type gateServer struct {
	file, workflow, dir, token string
	stepNames                  map[string]string
	mu                         sync.Mutex
}

// check asks the same code path as the gate command. It returns the HTTP status and the JSON body.
func (g *gateServer) check(session, step string) (int, []byte) {
	if !gateSessionRE.MatchString(session) {
		return http.StatusBadRequest, jsonError("session must be 1 to 128 letters, digits, dots, dashes or underscores, and start with a letter or digit")
	}
	// The caller's text never reaches a file path or the argument list. The step is replaced by the
	// runbook's own spelling of it, and the session by a hash, which is the name its state file gets.
	known, ok := g.stepNames[step]
	if !ok {
		return http.StatusBadRequest, jsonError(fmt.Sprintf("unknown step %q in %q", step, g.workflow))
	}
	sum := sha256.Sum256([]byte(session))
	key := "s" + hex.EncodeToString(sum[:16])

	g.mu.Lock()
	defer g.mu.Unlock()
	var out, errb bytes.Buffer
	code := runGate([]string{"--json", "--state-dir", g.dir, g.file, g.workflow, key, known}, &out, &errb)
	switch {
	case code == 0:
		return http.StatusOK, withSession(out.Bytes(), session)
	case code == 1 && out.Len() > 0:
		return http.StatusForbidden, withSession(out.Bytes(), session)
	case code == 2:
		return http.StatusBadRequest, jsonError(strings.TrimSpace(errb.String()))
	}
	return http.StatusInternalServerError, jsonError(strings.TrimSpace(errb.String()))
}

// withSession puts the caller's own session name back in the answer.
func withSession(body []byte, session string) []byte {
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return body
	}
	m["session"] = session
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return body
	}
	return b
}

func jsonError(msg string) []byte {
	b, _ := json.Marshal(map[string]string{"error": msg})
	return b
}

func (g *gateServer) authorized(r *http.Request) bool {
	if g.token == "" {
		return true
	}
	want := "Bearer " + g.token
	return subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(want)) == 1
}

func (g *gateServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("/v1/check", func(w http.ResponseWriter, r *http.Request) {
		if !g.authorized(r) {
			writeGateJSON(w, http.StatusUnauthorized, jsonError("missing or wrong bearer token"))
			return
		}
		if r.Method != http.MethodPost {
			writeGateJSON(w, http.StatusMethodNotAllowed, jsonError("use POST"))
			return
		}
		var req struct{ Session, Step string }
		dec := json.NewDecoder(io.LimitReader(r.Body, 1<<16))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil || req.Session == "" || req.Step == "" {
			writeGateJSON(w, http.StatusBadRequest, jsonError(`body must be {"session":"...","step":"..."}`))
			return
		}
		status, body := g.check(req.Session, req.Step)
		writeGateJSON(w, status, body)
	})
	mux.HandleFunc("/ext-authz/", func(w http.ResponseWriter, r *http.Request) {
		if !g.authorized(r) {
			writeGateJSON(w, http.StatusUnauthorized, jsonError("missing or wrong bearer token"))
			return
		}
		session, step := r.Header.Get("x-joltrin-session"), r.Header.Get("x-joltrin-step")
		if session == "" || step == "" {
			// Fail closed: a request that names no step is not allowed through.
			writeGateJSON(w, http.StatusForbidden, jsonError("x-joltrin-session and x-joltrin-step headers are required"))
			return
		}
		status, body := g.check(session, step)
		writeGateJSON(w, status, body)
	})
	return mux
}

func writeGateJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(json.RawMessage(body))
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// runGateServe implements "sop-mcp-server gate-serve".
func runGateServe(args []string, out, errw io.Writer) int {
	if isHelp(args) {
		fmt.Fprint(out, gateServeUsage)
		return 0
	}
	addr, dir, tokenFile := "127.0.0.1:8787", "", ""
	var rest []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--addr", "--state-dir", "--token-file":
			if i+1 >= len(args) {
				fmt.Fprint(errw, gateServeUsage)
				return 2
			}
			switch args[i] {
			case "--addr":
				addr = args[i+1]
			case "--state-dir":
				dir = args[i+1]
			default:
				tokenFile = args[i+1]
			}
			i++
		default:
			rest = append(rest, args[i])
		}
	}
	if len(rest) != 2 {
		fmt.Fprint(errw, gateServeUsage)
		return 2
	}
	g := &gateServer{file: rest[0], workflow: rest[1], dir: dir}
	if tokenFile != "" {
		b, err := pathsafety.ReadFile(tokenFile)
		if err != nil || strings.TrimSpace(string(b)) == "" {
			fmt.Fprintln(errw, "gate-serve: --token-file must be a readable file with a token in it")
			return 1
		}
		g.token = strings.TrimSpace(string(b))
	}
	if g.token == "" && !isLoopback(addr) {
		fmt.Fprintf(errw, "gate-serve: %s is not a loopback address, so a token is required. Pass --token-file, or use 127.0.0.1\n", addr)
		return 2
	}
	if g.dir == "" {
		d, err := gateDefaultDir()
		if err != nil {
			fmt.Fprintln(errw, "gate-serve: no default state folder, pass --state-dir:", err)
			return 1
		}
		g.dir = d
	}
	// Fail now if the runbook or workflow is wrong, not on the first request.
	store, names, err := loadRunbooks(g.file)
	if err != nil {
		fmt.Fprintln(errw, "gate-serve:", err)
		return 1
	}
	wf, ok := store.Workflow(g.workflow)
	if !ok {
		fmt.Fprintf(errw, "gate-serve: no workflow %q in %s. It has: %s\n", g.workflow, g.file, strings.Join(names, ", "))
		return 2
	}
	g.stepNames = make(map[string]string, len(wf.Steps))
	for id := range wf.Steps {
		g.stepNames[string(id)] = string(id)
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           g.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
	}
	fmt.Fprintf(out, "gate-serve: workflow %q from %s on http://%s\n", g.workflow, g.file, addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(errw, "gate-serve:", err)
		return 1
	}
	return 0
}
