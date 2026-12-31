# Access control

Roles for the runbook evidence gate. They are separate from the HTTP server's user roles.

| Role | May attest | May not |
| --- | --- | --- |
| operator | That a change was prepared or made | Sign in another role in the same run |
| verifier | That a test or check passed | Sign in another role in the same run |
| approver | The final approval | Be the requester, or sign another step in the same run |
| auditor | Nothing | Sign any step in the built-in runbooks |
| agent | Nothing | Sign any step |

| Runbook | Protected action |
| --- | --- |
| `credential-rotation` | `revoke_old_credential` |
| `production-deploy` | `deploy_production` |
| `encryption-key-rotation` | `retire_old_key` |
| `backup-verification` | `mark_backup_good` |
| `rbac-change` | `apply_rbac_change` |
| `vulnerability-remediation` | `close_finding` |

Evidence is bound to the resource and action strings, so put what is changing in the resource, for example an image digest. The receipt of a decision is the audit event; give the audit recorder a signer to sign it.

The gate is a Go library. Your program loads the trusted public keys, calls `Submit` for each piece of evidence and runs the action only if `Authorize` returns no error. Nothing stops code that skips the call, so put it where the action is executed.

Kubernetes admission control is described in [the gate guide](../KUBERNETES_GATE.md). Review role bindings and approver keys on a schedule you set, for example quarterly.
