# Shared responsibility

| Area | Maintainer | You (adopter) | Cloud provider |
| --- | --- | --- | --- |
| Code, tests, dependency updates | Yes | Review before upgrade | |
| Release provenance | Publishes | Verifies | |
| Identity, MFA, account lifecycle | | Yes | Identity service |
| Roles and approver keys | | Yes | |
| TLS certificates | Server support and reload | Issue and renew | Hosted ingress |
| Encryption at rest | Audit log option | Volumes, backups, keys | KMS and disks |
| Audit retention and review | Record format | Yes | Storage durability |
| Backups and recovery tests | | Yes | |
| Incidents | Product vulnerabilities | Your deployment | Provider platform |
| Physical security, training, screening | | Yes | Data centers |
