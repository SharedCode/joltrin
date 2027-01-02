package main

import (
	"fmt"
	"net/http"
	"strings"
)

// callerFromXFCC returns the SPIFFE ID of the peer the nearest proxy verified, or "" if there is none.
//
// Envoy appends one element per hop to x-forwarded-client-cert, so only the last one comes from the
// proxy in front of the gate. Everything before it can be text the caller sent. Anything that could
// move where the last element starts (an escape, an open quote) is refused instead of guessed at. So is
// a second header line: Envoy merges them into one, so two lines mean the order cannot be trusted.
func callerFromXFCC(h http.Header) string {
	lines := h.Values("X-Forwarded-Client-Cert")
	if len(lines) != 1 {
		return ""
	}
	v := lines[0]
	if strings.Contains(v, `\`) || strings.Count(v, `"`)%2 != 0 {
		return ""
	}
	last := splitUnquoted(v, ',')
	id := ""
	for _, kv := range splitUnquoted(last[len(last)-1], ';') {
		key, val, _ := strings.Cut(strings.TrimSpace(kv), "=")
		if !strings.EqualFold(key, "URI") {
			continue
		}
		if id != "" {
			return ""
		}
		id = strings.Trim(val, `"`)
	}
	if !strings.HasPrefix(id, "spiffe://") {
		return ""
	}
	return id
}

func splitUnquoted(s string, sep rune) []string {
	quoted := false
	var parts []string
	start := 0
	for i, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case r == sep && !quoted:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}

// parseStepCallers reads STEP=SPIFFE_ID rules. Repeating a step allows more than one caller.
func parseStepCallers(rules []string, steps map[string]string) (map[string]map[string]bool, error) {
	callers := map[string]map[string]bool{}
	for _, rule := range rules {
		step, id, _ := strings.Cut(rule, "=")
		if step == "" || !strings.HasPrefix(id, "spiffe://") {
			return nil, fmt.Errorf("--step-caller %q must look like STEP=spiffe://cluster.local/ns/NAMESPACE/sa/ACCOUNT", rule)
		}
		if _, ok := steps[step]; !ok {
			return nil, fmt.Errorf("--step-caller: no step %q in this workflow", step)
		}
		if callers[step] == nil {
			callers[step] = map[string]bool{}
		}
		callers[step][id] = true
	}
	return callers, nil
}

// callerAllowed says whether this caller may record the step. Steps with no rule are open to everyone.
func (g *gateServer) callerAllowed(step, caller string) bool {
	allowed, ruled := g.callers[step]
	return !ruled || allowed[caller]
}
