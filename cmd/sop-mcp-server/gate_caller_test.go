package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

const (
	agentID    = "spiffe://cluster.local/ns/demo/sa/client"
	approverID = "spiffe://cluster.local/ns/demo/sa/approver"
	webID      = "spiffe://cluster.local/ns/demo/sa/web"
)

// xfcc is the element Istio's inbound proxy appends for a verified peer.
func xfcc(uri string) string {
	return "By=" + webID + ";Hash=aa11;Subject=\"\";URI=" + uri
}

func TestGateServeCallerRule(t *testing.T) {
	for _, tc := range []struct {
		name, xfcc string
		want       int
	}{
		{"approver", xfcc(approverID), 200},
		{"agent", xfcc(agentID), 403},
		{"no identity", "", 403},
		{"agent forges an approver element first", xfcc(approverID) + "," + xfcc(agentID), 403},
		{"agent forges an open quote to hide the real element", "URI=" + approverID + ";Subject=\"," + xfcc(agentID), 403},
		{"agent forges two open quotes", "URI=" + approverID + ";Subject=\"\"\"," + xfcc(agentID), 403},
		{"agent forges an escaped quote", "URI=" + approverID + ";Subject=\"\\\"," + xfcc(agentID), 403},
		{"two URIs in one element", "URI=" + approverID + ";URI=" + agentID, 403},
		{"identity that only starts like the approver", xfcc(approverID + "-2"), 403},
		{"forged agent element, real approver", xfcc(agentID) + "," + xfcc(approverID), 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, g := newServeTest(t, "")
			g.callers = map[string]map[string]bool{"plan": {approverID: true}}
			h := map[string]string{"x-joltrin-session": "s1", "x-joltrin-step": "plan"}
			if tc.xfcc != "" {
				h["x-forwarded-client-cert"] = tc.xfcc
			}
			if code, out := post(t, srv.URL+"/ext-authz/x", "", "", h); code != tc.want {
				t.Fatalf("plan: want %d, got %d %v", tc.want, code, out)
			}
			// A refused step must leave no record, or the next step would pass on it.
			h["x-joltrin-step"] = "apply"
			h["x-forwarded-client-cert"] = xfcc(agentID)
			if code, out := post(t, srv.URL+"/ext-authz/x", "", "", h); code != tc.want {
				t.Fatalf("apply after plan: want %d, got %d %v", tc.want, code, out)
			}
		})
	}
}

// Envoy sends one line. With two, nothing says which one the proxy wrote, so neither order may pass.
func TestGateServeCallerRuleTwoHeaderLines(t *testing.T) {
	for _, lines := range [][2]string{
		{xfcc(approverID), xfcc(agentID)},
		{xfcc(agentID), xfcc(approverID)},
		{xfcc(approverID), xfcc(approverID)},
	} {
		srv, g := newServeTest(t, "")
		g.callers = map[string]map[string]bool{"plan": {approverID: true}}
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/ext-authz/", nil)
		req.Header.Set("x-joltrin-session", "s1")
		req.Header.Set("x-joltrin-step", "plan")
		req.Header.Add("x-forwarded-client-cert", lines[0])
		req.Header.Add("x-forwarded-client-cert", lines[1])
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Errorf("%v: want 403, got %d", lines, res.StatusCode)
		}
	}
}

// /v1/check has no verified caller, so a step with a caller rule is refused there.
func TestGateServeCheckRouteRefusesAStepWithACallerRule(t *testing.T) {
	srv, g := newServeTest(t, "")
	g.callers = map[string]map[string]bool{"plan": {approverID: true}}
	h := map[string]string{"x-forwarded-client-cert": xfcc(approverID)}
	if code, out := post(t, srv.URL+"/v1/check", `{"session":"s1","step":"plan"}`, "", h); code != 403 {
		t.Fatalf("want 403, got %d %v", code, out)
	}
}

func TestGateServeRejectsBadCallerRules(t *testing.T) {
	_, g := newServeTest(t, "")
	for _, tc := range []struct{ rule, want string }{
		{"plan", "STEP=spiffe://"},
		{"plan=", "STEP=spiffe://"},
		{"plan=cluster.local/ns/demo/sa/approver", "STEP=spiffe://"},
		{"aprove=" + approverID, "no step"},
	} {
		var out, errb bytes.Buffer
		// A bad address makes the test end even if the rule is wrongly accepted.
		code := runGateServe([]string{"--addr", "127.0.0.1:-1", "--state-dir", t.TempDir(), "--step-caller", tc.rule, g.file, "infra"}, &out, &errb)
		if code != 2 || !strings.Contains(errb.String(), tc.want) {
			t.Errorf("%q: want exit 2 and %q, got %d %s", tc.rule, tc.want, code, errb.String())
		}
	}
}

func TestGateServeReadsFlagEqualsValue(t *testing.T) {
	_, g := newServeTest(t, "")
	var out, errb bytes.Buffer
	code := runGateServe([]string{"--addr=127.0.0.1:-1", "--state-dir=" + t.TempDir(), "--step-caller=nope=" + approverID, g.file, "infra"}, &out, &errb)
	if code != 2 || !strings.Contains(errb.String(), `no step "nope"`) {
		t.Fatalf("the rule was not read: exit %d %s", code, errb.String())
	}
}

// Whatever an agent sends first, Envoy adds the agent's own element at the end, and that one counts.
// This tries every header an agent could build from up to six of the pieces that could move it.
func TestNoForgedHeaderHidesTheRealCaller(t *testing.T) {
	pieces := []string{`"`, `,`, `;`, `\`, `Subject=`, `URI=` + approverID}
	tried := 0
	var try func(forged string, left int)
	try = func(forged string, left int) {
		for _, real := range []string{xfcc(agentID), `By=x;Hash=1;Subject="";URI=` + agentID, `Subject="a,b;c";URI="` + agentID + `"`} {
			tried++
			got := callerFromXFCC(http.Header{"X-Forwarded-Client-Cert": {forged + "," + real}})
			if got != "" && got != agentID {
				t.Fatalf("%q passed as %s", forged+","+real, got)
			}
		}
		if left == 0 {
			return
		}
		for _, p := range pieces {
			try(forged+p, left-1)
		}
	}
	try("", 6)
	t.Logf("%d headers tried", tried)
}
