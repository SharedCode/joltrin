# Evidence index

| Evidence | Produced by | Where | Kept |
| --- | --- | --- | --- |
| Control matrix with file and line references | `report` | This folder | In git |
| Evidence manifest: commit, time, tests, file hashes | `report` | `compliance-out/`, CI artifact | 90 days in CI |
| Test results | Go tests | CI logs | GitHub's log retention |
| Code, dependency and secret scans | CodeQL, Semgrep, gosec, govulncheck, OSV, Trivy, Gitleaks | GitHub Security tab and CI logs | GitHub's retention |
| Web scans | OWASP ZAP | CI logs | GitHub's retention |
| Terraform security tests | `terraform test` | CI logs | GitHub's retention |
| SBOM and provenance | Release workflow | Release assets | With the release |

| Recurring record you have to create | Suggested frequency |
| --- | --- |
| Access review | Quarterly |
| Change approvals | Each change |
| Incident records | Each incident |
| Credential rotations | Each rotation |
| Recovery exercise | Yearly |

Keep assessment artifacts that name people, hosts or findings out of the public repository.
