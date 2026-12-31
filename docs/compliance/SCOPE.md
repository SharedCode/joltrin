# Scope

| Part | What it is | In this assessment | Who runs it |
| --- | --- | --- | --- |
| Go module (library) | Embedded in your program | Yes, code and tests | You |
| MCP, A2A, HTTP and Kubernetes gate servers | Self-hosted binaries | Yes, code and tests | You |
| Public website joltrinhq.com | Static pages and in-browser demos | Build and headers only | Maintainer, on Cloudflare |
| Hosted app on Azure | The HTTP server, with billing | Infrastructure code only. Live configuration not assessed | Maintainer |
| Your infrastructure, people, buildings | | No | You |

| Data | Where it lives | Encrypted by Joltrin |
| --- | --- | --- |
| B-tree stores and transaction logs | Your disk or volume | No |
| Audit log file | Your disk | Only when opened with a keyring |
| Agent memory | Your stores | No |
| Sealed messages (`pgpkit`) | Wherever you put them | Yes, OpenPGP |
| Terraform state | Your backend | Your backend's setting |

No Controlled Unclassified Information is known to be processed by the project. CMMC applies to an organization's system, so an adopter who handles CUI assesses their own.

| Trust boundary | Crossing |
| --- | --- |
| Agent to Joltrin | MCP or A2A calls. The agent's reports are claims, not proof |
| Client to server | Bearer tokens over HTTP. TLS is the proxy's job except on the Kubernetes gate |
| Server to outside | Model providers, Stripe, vault actions |
| CI to cloud | Azure login by OIDC; some long-lived tokens remain for other services |
