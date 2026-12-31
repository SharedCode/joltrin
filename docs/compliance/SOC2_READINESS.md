# SOC 2 readiness

SOC 2 is an opinion a CPA firm gives about an organization. Software cannot hold one. Type I looks at whether controls are designed; Type II at whether they operated over a period. This page lists what Joltrin can feed into that work. No operating history is claimed.

| Criteria | Topic | What helps | Evidence to collect | How often | Status |
| --- | --- | --- | --- | --- | --- |
| CC1 to CC5 | Control environment, communication, risk, monitoring | Nothing in software | Policies, risk review, management review | Yearly | Organizational |
| CC6.1 | Logical access | Encrypted audit log, rotation check | Credential check output | Daily | Partial |
| CC6.3 | Role-based access | Runbook evidence gate | Access review record, gate audit log | Quarterly | Partial |
| CC6.6, CC6.7 | Boundaries and transmission | Outbound guard, taint barrier, gate TLS | Test results, network config | Each release | Partial |
| CC7.1 | Vulnerability detection | CI scanners | Scan results | Each pull request | Implemented in this repository |
| CC7.2 | Monitoring | Audit log | Log exports, alert records | Continuous | Partial, no alerting |
| CC7.3 to CC7.5 | Incidents and recovery | None | Incident records, recovery exercise | Per event, yearly | Organizational |
| CC8.1 | Change management | Pull requests, required checks, evidence gate | Pull request history, gate receipts | Each change | Partial |
| CC9 | Risk mitigation and vendors | None | Vendor reviews | Yearly | Organizational |

The compliance workflow keeps its evidence manifest for 90 days. A Type II period needs you to store it longer, somewhere private.
