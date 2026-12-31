package compliance

import "github.com/sharedcode/joltrin/v5/verify"

// StepSpec is one step of a runbook and the role that may attest it.
type StepSpec struct {
	ID   string
	Role Role
}

// Runbook is an ordered list of steps that must all have evidence before
// Action may run. Every step needs the one before it.
type Runbook struct {
	Name   string
	Action string
	Steps  []StepSpec
}

func (b Runbook) step(id string) (StepSpec, bool) {
	for _, s := range b.Steps {
		if s.ID == id {
			return s, true
		}
	}
	return StepSpec{}, false
}

func (b Runbook) workflow() (*verify.Workflow, error) {
	steps := make([]verify.Step, len(b.Steps))
	for i, s := range b.Steps {
		steps[i] = verify.Step{ID: verify.StepID(s.ID), Establishes: []verify.State{verify.State(s.ID)}}
		if i > 0 {
			steps[i].Requires = []verify.State{verify.State(b.Steps[i-1].ID)}
		}
	}
	return verify.NewWorkflow(steps, nil, nil)
}

// Runbooks returns the built-in runbooks by name.
func Runbooks() map[string]Runbook {
	books := []Runbook{
		{"credential-rotation", "revoke_old_credential", []StepSpec{
			{"identify_credential", RoleOperator},
			{"verify_operator", RoleVerifier},
			{"replacement_created", RoleOperator},
			{"replacement_verified", RoleVerifier},
			{"evidence_recorded", RoleVerifier},
			{"approval", RoleApprover},
		}},
		{"production-deploy", "deploy_production", []StepSpec{
			{"tests_passed", RoleVerifier},
			{"artifact_attested", RoleVerifier},
			{"rollback_ready", RoleOperator},
			{"approval", RoleApprover},
		}},
		{"encryption-key-rotation", "retire_old_key", []StepSpec{
			{"new_key_created", RoleOperator},
			{"writes_use_new_key", RoleVerifier},
			{"old_data_readable", RoleVerifier},
			{"approval", RoleApprover},
		}},
		{"backup-verification", "mark_backup_good", []StepSpec{
			{"backup_taken", RoleOperator},
			{"backup_restored", RoleVerifier},
			{"restore_compared", RoleVerifier},
			{"approval", RoleApprover},
		}},
		{"rbac-change", "apply_rbac_change", []StepSpec{
			{"change_described", RoleOperator},
			{"diff_reviewed", RoleVerifier},
			{"approval", RoleApprover},
		}},
		{"vulnerability-remediation", "close_finding", []StepSpec{
			{"finding_triaged", RoleOperator},
			{"fix_merged", RoleVerifier},
			{"rescan_clean", RoleVerifier},
			{"approval", RoleApprover},
		}},
	}
	out := make(map[string]Runbook, len(books))
	for _, b := range books {
		out[b.Name] = b
	}
	return out
}
