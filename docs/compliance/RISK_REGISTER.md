# Risk register

Ratings are the maintainer's judgment, not the output of a formal risk assessment. Report anything exploitable privately, see [SECURITY.md](../../SECURITY.md).

| Risk | Likelihood | Impact | Treatment |
| --- | --- | --- | --- |
| Storage layer keeps data unencrypted | High if you skip volume encryption | High | Encrypt volumes and backups |
| Cryptography not FIPS validated | Certain for regulated use | High | Do not use where FIPS 140-3 is required until a module is chosen and recorded |
| Plain HTTP on self-hosted servers | Medium | High | Put a TLS proxy in front |
| No runtime monitoring | High | Medium | Ship logs to a SIEM |
| Single maintainer approves changes | Medium | Medium | Add a second reviewer |
| Evidence assertions treated as facts | Medium | High | Give verifier keys only to jobs that test the thing |
