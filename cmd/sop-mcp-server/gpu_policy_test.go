package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const gpuPolicy = "../../examples/gpu-policy/runbooks.json"

func gpuPolicyPath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(gpuPolicy)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Each workflow: the risky step is blocked on its own, names what to run first, and is allowed
// after the steps in order. The pack checks order only. It does not know who ran an approval step.
func TestGPUPolicyPack(t *testing.T) {
	cases := []struct {
		workflow, risky, firstUp string
		inOrder                  []string
	}{
		{"gpu-model-rollout", "roll-out-model", "approve-rollout",
			[]string{"inspect-deployment-health", "verify-gpu-capacity", "verify-resource-quota", "confirm-rollback-ready", "approve-rollout", "roll-out-model", "verify-post-rollout-health"}},
		{"gpu-node-maintenance", "drain-node", "approve-eviction",
			[]string{"cordon-node", "list-running-jobs", "approve-eviction", "drain-node", "uncordon-node"}},
		{"gpu-node-pool-delete", "delete-node-pool", "approve-pool-delete",
			[]string{"export-node-pool-config", "drain-all-nodes", "approve-pool-delete", "delete-node-pool"}},
		{"dcgm-alert-rules-edit", "apply-alert-rules", "approve-alert-change",
			[]string{"diff-alert-rules", "approve-alert-change", "apply-alert-rules"}},
	}
	rb := gpuPolicyPath(t)
	for _, c := range cases {
		t.Run(c.workflow, func(t *testing.T) {
			sd := t.TempDir()
			code, out, errOut := gate(t, "--state-dir", sd, rb, c.workflow, "alone", c.risky)
			if code != 1 || !strings.Contains(errOut+out, c.firstUp) {
				t.Fatalf("%s must be blocked and name %s: code=%d out=%q err=%q", c.risky, c.firstUp, code, out, errOut)
			}
			for _, step := range c.inOrder {
				if code, out, errOut := gate(t, "--state-dir", sd, rb, c.workflow, "ordered", step); code != 0 {
					t.Fatalf("%s should be allowed in order: code=%d out=%q err=%q", step, code, out, errOut)
				}
			}
		})
	}
}

func TestGPUPolicyPackSkippingAnApprovalIsBlocked(t *testing.T) {
	rb := gpuPolicyPath(t)
	sd := t.TempDir()
	for _, step := range []string{"export-node-pool-config", "drain-all-nodes"} {
		if code, _, e := gate(t, "--state-dir", sd, rb, "gpu-node-pool-delete", "skip", step); code != 0 {
			t.Fatalf("%s: %d %s", step, code, e)
		}
	}
	code, out, errOut := gate(t, "--state-dir", sd, rb, "gpu-node-pool-delete", "skip", "delete-node-pool")
	if code != 1 || !strings.Contains(out+errOut, "approve-pool-delete") {
		t.Fatalf("deleting a pool without approval must be blocked: code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestGPUPolicyPackLoads(t *testing.T) {
	var o, e strings.Builder
	if code, _ := dispatch([]string{"check", gpuPolicyPath(t)}, &o, &e); code != 0 {
		t.Fatalf("check failed: %s %s", o.String(), e.String())
	}
}
