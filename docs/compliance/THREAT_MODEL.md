# Threat model

| Threat | Control in Joltrin | What is left |
| --- | --- | --- |
| Agent runs a destructive step too early | Verification barrier | It judges recorded state, not what a tool really did |
| Agent reports a step it did not do | Signed evidence from a separate verifier | A dishonest verifier key defeats it |
| Agent approves its own change | Agent role refused, requester cannot approve | Whoever holds the keys must keep them apart |
| Old or copied evidence reused | Run binding, expiry, nonce | The built-in nonce store is lost on restart |
| Secret leaves in a tool call | Taint barrier | Paraphrase and unlisted encodings get through |
| Server tricked into calling internal hosts | Outbound guard | Public hosts are not limited |
| Audit history edited or cut | Hash chain, signatures, anchor | Without an outside anchor and signing key, a full rewrite is possible |
| Audit log read from disk | Optional AES-256-GCM | Key custody is yours |
| Tampered release | Build provenance | Only if you verify it |
| Vulnerable dependency | CI scanners, Dependabot | New advisories take time to reach a release |
