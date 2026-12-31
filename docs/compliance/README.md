# Compliance readiness

Where Joltrin stands against SOC 2, CMMC Level 2 and NIST, with the evidence for each claim. This is readiness work on open source software. It is not a certification, an attestation or an audit opinion, and no assessor has reviewed it.

## Features and the requirements they help with

<!-- compliance-features:start -->
| Feature | What it does | SOC 2 | CMMC L2 (800-171 r2) | NIST 800-53 r5 | Limit |
| --- | --- | --- | --- | --- | --- |
| Runbook evidence gate (`compliance`) | Blocks an action until signed evidence and a separate approver are on record | CC6.3, CC8.1 | AC.L2-3.1.4, CM.L2-3.4.3 | AC-5, CM-3 | Shows who asserted a step, not that it happened |
| Audit log (`governance`) | Hash-chained events, optional Ed25519 signatures and truncation anchor | CC7.2 | AU.L2-3.3.1, AU.L2-3.3.8 | AU-2, AU-9, AU-10 | You set retention, keys and review |
| Encrypted audit log | AES-256-GCM with key IDs for rotation | CC6.1 | AU.L2-3.3.8, SC.L2-3.13.16 | SC-28, AU-9 | Audit log only. FIPS needs the module build |
| Credential lifecycle check | Rotation dates with a reminder window, no key material read | CC6.1 | none directly | IA-5 | Reports only, does not rotate |
| Taint barrier (`taint`) | Blocks labeled secrets and PII in tool calls | CC6.7 | AC.L2-3.1.3 | AC-4 | Only calls you route through it |
| Outbound guard (`netguard`) | Refuses internal and cloud metadata addresses | CC6.6 | SC.L2-3.13.1 | SC-7 | Does not limit public hosts |
| TLS on servers | TLS 1.2+ with certificate reload for the MCP, A2A, data manager and Kubernetes gate servers, with optional client certificates | CC6.7 | SC.L2-3.13.8 | SC-8 | Off until you set a certificate, except on the gate |
| CI security scans | CodeQL, Semgrep, gosec, govulncheck, OSV, Trivy, Gitleaks, ZAP | CC7.1 | RA.L2-3.11.2, SI.L2-3.14.1 | RA-5, SI-2 | Covers this repository, not yours |
| SBOM and build provenance | Release SBOM and signed attestations | CC8.1 | none directly | SR-4, SI-7 | You verify them at install |
| AWS audit archive (Terraform) | KMS rotation, private Object Lock bucket, separate write and read policies | CC6.1 | SC.L2-3.13.10, SC.L2-3.13.16 | SC-12, SC-28 | Template tested with a mocked provider, never applied |
| Security alerts (`governance`) | Flags violations, repeated denials and failed audit writes | CC7.2 | SI.L2-3.14.6 | SI-4, AU-5 | You wire it in and deliver the alert |
| FIPS 140-3 module build | Builds with the Go Cryptographic Module, CMVP certificate 5247 | CC6.1 | SC.L2-3.13.11 | SC-13 | Opt in. Check your operating environment |
<!-- compliance-features:end -->

## Frameworks

| Framework | What is here | Where |
| --- | --- | --- |
| CMMC Level 2 workbook | All 320 NIST SP 800-171A objectives, with columns for your evidence | [CMMC_L2_ASSESSMENT.md](CMMC_L2_ASSESSMENT.md) |
| CMMC Level 2 | 110 practices with status | [CMMC_LEVEL_2.md](CMMC_LEVEL_2.md) |
| NIST SP 800-171 r2 (110) | Status for every requirement | [NIST_800_171_REV2.md](NIST_800_171_REV2.md) |
| NIST SP 800-171 r3 (97) | Status for every requirement, kept apart from r2 | [NIST_800_171_REV3.md](NIST_800_171_REV3.md) |
| NIST CSF 2.0 (106) | Status for every subcategory | [NIST_CSF_2.md](NIST_CSF_2.md) |
| NIST SP 800-53 r5 Moderate (287) | Status for every control in the baseline | [NIST_800_53_MODERATE.md](NIST_800_53_MODERATE.md) |
| NIST SSDF 1.1 (42) | Status for every task | [NIST_SSDF.md](NIST_SSDF.md) |
| SOC 2 (61 criteria) | Status for every criterion, and what to collect | [SOC2_CRITERIA.md](SOC2_CRITERIA.md), [SOC2_READINESS.md](SOC2_READINESS.md) |
| OWASP Top 10 for LLM Applications | Taint Barrier mapping | [Security controls](../SECURITY_CONTROLS.md#threat-model-note) |
| [OWASP ASVS 5.0.0](OWASP_ASVS.md) | Assessed. Level 3 and some items are not judged in this revision | 345 |
| [SLSA 1.2 build track](SLSA_BUILD.md) | Assessed. Level 3 is not met | 8 |
| [CIS Kubernetes section 5](CIS_KUBERNETES.md) | Assessed from the manifests, not a cluster | 34 |
| OWASP Top 10, FIPS 140-3 validation of Joltrin | Not assessed | |

## Documents

| Topic | Document |
| --- | --- |
| What is in and out | [SCOPE.md](SCOPE.md) |
| Matrix and plan of action | [CONTROL_MATRIX.md](CONTROL_MATRIX.md), [POAM.md](POAM.md) |
| Plan, threats, risks | [SYSTEM_SECURITY_PLAN.md](SYSTEM_SECURITY_PLAN.md), [THREAT_MODEL.md](THREAT_MODEL.md), [RISK_REGISTER.md](RISK_REGISTER.md) |
| Who does what | [SHARED_RESPONSIBILITY.md](SHARED_RESPONSIBILITY.md) |
| Operations | [ACCESS_CONTROL.md](ACCESS_CONTROL.md), [KEY_MANAGEMENT.md](KEY_MANAGEMENT.md), [INCIDENT_RESPONSE.md](INCIDENT_RESPONSE.md), [DISASTER_RECOVERY.md](DISASTER_RECOVERY.md) |
| Evidence and summary | [EVIDENCE_INDEX.md](EVIDENCE_INDEX.md), [AUDIT_READINESS_REPORT.md](AUDIT_READINESS_REPORT.md) |

## Run the checks

Needs Go and a clone. From the repository root:

| Command | What it does |
| --- | --- |
| `go run ./compliance/cmd/joltrin-compliance demo` | Shows the evidence gate blocking and then allowing a credential rotation |
| `go run ./compliance/cmd/joltrin-compliance report` | Runs the cited tests and rewrites the matrix |
| `go run ./compliance/cmd/joltrin-compliance report -check` | Fails if the committed matrix is out of date |
| `go run ./compliance/cmd/joltrin-compliance credentials compliance/testdata/inventory.example.json` | Lists rotation dates. The example dates are fixed, so it reports them as overdue once they pass |

To record a gap you accept for a limited time, add it to `exceptions` in `compliance/assessment.json` with a control, reason, owner and `expires` date. The check fails after that date.
