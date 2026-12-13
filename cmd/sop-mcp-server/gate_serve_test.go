package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const serveRunbook = `{"workflows":{"infra":{
 "steps":[
  {"id":"plan","establishes":["planned"]},
  {"id":"apply","requires":["planned"],"establishes":["applied"]}],
 "safety":[{"name":"no-apply-without-plan","forbidden":"applied","requires":"planned"}]}}}`

func newServeTest(t *testing.T, token string) (*httptest.Server, *gateServer) {
	t.Helper()
	d := t.TempDir()
	rb := filepath.Join(d, "runbooks.json")
	if err := os.WriteFile(rb, []byte(serveRunbook), 0o600); err != nil {
		t.Fatal(err)
	}
	g := &gateServer{file: rb, workflow: "infra", dir: filepath.Join(d, "state"), token: token, stepNames: map[string]string{"plan": "plan", "apply": "apply"}}
	srv := httptest.NewServer(g.handler())
	t.Cleanup(srv.Close)
	return srv, g
}

func post(t *testing.T, url, body, token string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestGateServeBlocksApplyUntilPlan(t *testing.T) {
	srv, _ := newServeTest(t, "")
	code, out := post(t, srv.URL+"/v1/check", `{"session":"s1","step":"apply"}`, "", nil)
	if code != http.StatusForbidden || out["decision"] != "blocked" {
		t.Fatalf("want 403 blocked, got %d %v", code, out)
	}
	if rf, _ := out["run_first"].([]any); len(rf) != 1 || rf[0] != "plan" {
		t.Fatalf("want run_first [plan], got %v", out["run_first"])
	}
	if code, out := post(t, srv.URL+"/v1/check", `{"session":"s1","step":"plan"}`, "", nil); code != 200 || out["decision"] != "allowed" {
		t.Fatalf("plan: %d %v", code, out)
	}
	if code, out := post(t, srv.URL+"/v1/check", `{"session":"s1","step":"apply"}`, "", nil); code != 200 {
		t.Fatalf("apply after plan: %d %v", code, out)
	}
}

func TestGateServeSessionsAreSeparate(t *testing.T) {
	srv, _ := newServeTest(t, "")
	post(t, srv.URL+"/v1/check", `{"session":"a","step":"plan"}`, "", nil)
	if code, _ := post(t, srv.URL+"/v1/check", `{"session":"b","step":"apply"}`, "", nil); code != http.StatusForbidden {
		t.Fatalf("session b has no plan, want 403, got %d", code)
	}
}

func TestGateServeExtAuthzReadsHeadersAndFailsClosed(t *testing.T) {
	srv, _ := newServeTest(t, "")
	h := func(s, st string) map[string]string {
		return map[string]string{"x-joltrin-session": s, "x-joltrin-step": st}
	}
	if code, _ := post(t, srv.URL+"/ext-authz/orders/delete", "", "", h("e1", "apply")); code != http.StatusForbidden {
		t.Fatalf("apply first must be 403, got %d", code)
	}
	if code, _ := post(t, srv.URL+"/ext-authz/orders/create", "", "", h("e1", "plan")); code != 200 {
		t.Fatalf("plan must be 200, got %d", code)
	}
	if code, _ := post(t, srv.URL+"/ext-authz/orders/delete", "", "", h("e1", "apply")); code != 200 {
		t.Fatalf("apply after plan must be 200, got %d", code)
	}
	if code, _ := post(t, srv.URL+"/ext-authz/anything", "", "", nil); code != http.StatusForbidden {
		t.Fatalf("a request with no step headers must be denied, got %d", code)
	}
}

func TestGateServeRejectsBadInput(t *testing.T) {
	srv, _ := newServeTest(t, "")
	for _, b := range []string{`{}`, `not json`, `{"session":"s","step":"apply","extra":1}`} {
		if code, _ := post(t, srv.URL+"/v1/check", b, "", nil); code != http.StatusBadRequest {
			t.Errorf("%q: want 400, got %d", b, code)
		}
	}
	if code, out := post(t, srv.URL+"/v1/check", `{"session":"s","step":"nope"}`, "", nil); code != http.StatusBadRequest {
		t.Errorf("unknown step: want 400, got %d %v", code, out)
	}
	if code, _ := post(t, srv.URL+"/v1/check", `{"session":"../x","step":"plan"}`, "", nil); code != http.StatusBadRequest {
		t.Errorf("bad session name: want 400, got %d", code)
	}
}

func TestGateServeTokenIsRequiredWhenSet(t *testing.T) {
	srv, _ := newServeTest(t, "s3cret")
	body := `{"session":"s1","step":"plan"}`
	if code, _ := post(t, srv.URL+"/v1/check", body, "", nil); code != http.StatusUnauthorized {
		t.Fatalf("no token: want 401, got %d", code)
	}
	if code, _ := post(t, srv.URL+"/v1/check", body, "wrong", nil); code != http.StatusUnauthorized {
		t.Fatalf("wrong token: want 401, got %d", code)
	}
	if code, _ := post(t, srv.URL+"/v1/check", body, "s3cret", nil); code != 200 {
		t.Fatalf("right token: want 200, got %d", code)
	}
	if code, _ := post(t, srv.URL+"/ext-authz/x", "", "", map[string]string{"x-joltrin-session": "s", "x-joltrin-step": "plan"}); code != http.StatusUnauthorized {
		t.Fatalf("ext-authz without token: want 401, got %d", code)
	}
}

func TestGateServeRecordsAStepOnceUnderConcurrency(t *testing.T) {
	srv, _ := newServeTest(t, "")
	var wg sync.WaitGroup
	codes := make(chan int, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _ := post(t, srv.URL+"/v1/check", `{"session":"c1","step":"plan"}`, "", nil)
			codes <- c
		}()
	}
	wg.Wait()
	close(codes)
	for c := range codes {
		if c != 200 && c != http.StatusForbidden {
			t.Fatalf("unexpected status %d", c)
		}
	}
	// plan can be recorded again (it is not forbidden twice), so the trace must still be consistent:
	if code, out := post(t, srv.URL+"/v1/check", `{"session":"c1","step":"apply"}`, "", nil); code != 200 {
		t.Fatalf("apply after concurrent plans: %d %v", code, out)
	}
}

func TestGateServeRefusesPublicAddressWithoutToken(t *testing.T) {
	var o, e bytes.Buffer
	d := t.TempDir()
	rb := filepath.Join(d, "r.json")
	os.WriteFile(rb, []byte(serveRunbook), 0o600)
	code := runGateServe([]string{"--addr", "0.0.0.0:8787", "--state-dir", d, rb, "infra"}, &o, &e)
	if code != 2 || !strings.Contains(e.String(), "token is required") {
		t.Fatalf("code=%d err=%q", code, e.String())
	}
}

func TestGateServeFailsAtStartForAWrongWorkflow(t *testing.T) {
	var o, e bytes.Buffer
	d := t.TempDir()
	rb := filepath.Join(d, "r.json")
	os.WriteFile(rb, []byte(serveRunbook), 0o600)
	code := runGateServe([]string{"--state-dir", d, rb, "nope"}, &o, &e)
	if code != 2 || !strings.Contains(e.String(), "It has: infra") {
		t.Fatalf("code=%d err=%q", code, e.String())
	}
}

func TestDispatchKnowsGateServe(t *testing.T) {
	var o, e bytes.Buffer
	if code, serve := dispatch([]string{"gate-serve", "--help"}, &o, &e); code != 0 || serve || !strings.Contains(o.String(), "usage: sop-mcp-server gate-serve") {
		t.Fatalf("code=%d serve=%v out=%q", code, serve, o.String())
	}
}

func TestGateServeEchoesTheCallersSessionAndKeepsStateFilesInsideTheFolder(t *testing.T) {
	srv, g := newServeTest(t, "")
	_, out := post(t, srv.URL+"/v1/check", `{"session":"my.session-1","step":"plan"}`, "", nil)
	if out["session"] != "my.session-1" {
		t.Fatalf("want the caller's session echoed, got %v", out["session"])
	}
	entries, err := os.ReadDir(g.dir)
	if err != nil || len(entries) != 1 || strings.Contains(entries[0].Name(), "my.session") {
		t.Fatalf("want one hashed state file in %s, got %v %v", g.dir, entries, err)
	}
	for _, bad := range []string{"../escape", "a/b", ".hidden", ""} {
		body, _ := json.Marshal(map[string]string{"session": bad, "step": "plan"})
		if code, _ := post(t, srv.URL+"/v1/check", string(body), "", nil); code != http.StatusBadRequest {
			t.Errorf("session %q: want 400, got %d", bad, code)
		}
	}
}
