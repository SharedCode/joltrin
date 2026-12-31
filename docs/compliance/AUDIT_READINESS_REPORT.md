# Audit readiness report

Assessed 2026-12-31 by the maintainer. Not independent. Not ready for a certification assessment: most requirements need an organization, a system boundary and operating records that a source repository cannot show.

## Change from this work

| Area | Before | After |
| --- | --- | --- |
| Requirement matrix | A security controls list | Six frameworks with a status for every item and an 800-171A workbook, checked in CI |
| Audit log at rest | Plaintext | Optional AES-256-GCM with key IDs |
| Runbook approvals | Step order and person confirmation | Signed, expiring evidence with separation of duties |
| Credential rotation | No check | Inventory check with reminder window |
| TLS | Kubernetes gate only | Also the MCP, A2A and data manager servers |
| Mutual TLS, alerts, FIPS module build | None | Opt in |
| AWS audit storage | None | Terraform template with offline tests |

Counts by status are in [CONTROL_MATRIX.md](CONTROL_MATRIX.md). No percentage is given: the statuses are not equal in weight and a number would mislead.

## Largest gaps

| Gap | Why it matters |
| --- | --- |
| No encryption of the storage layer | 3.13.16 |
| FIPS module and alerting are opt in | 3.13.11, 3.14.6 |
| No organizational policies or operating records | Most of 800-171 and all of SOC 2 Type II |

## Next steps

| Order | Step |
| --- | --- |
| 1 | Decide whether a real system needs CMMC or SOC 2, and define its boundary |
| 2 | Turn TLS on everywhere and encrypt volumes and backups |
| 3 | Add alerting and audit retention |
| 4 | Start the recurring records in [EVIDENCE_INDEX.md](EVIDENCE_INDEX.md) |
| 5 | Get an outside assessor |
