# Risk register

Ratings are the maintainer's judgment, not the output of a formal risk assessment. Report anything exploitable privately, see [SECURITY.md](../../SECURITY.md).

| Risk | Likelihood | Impact | Treatment |
| --- | --- | --- | --- |
| Storage layer keeps data unencrypted | High if you skip volume encryption | High | Encrypt volumes and backups |
| Default build does not use the validated crypto module | Certain unless you opt in | High | Build with `GOFIPS140=v1.0.0` and check the tested environments |
| Self-hosted server started without a certificate | Medium | High | Set `JOLTRIN_TLS_CERT` and `JOLTRIN_TLS_KEY`, or use a TLS proxy |
| Alerts not delivered to anyone | High | Medium | Wire `AlertSink` to on call and ship logs to a SIEM |
| Single maintainer approves changes | Medium | Medium | Add a second reviewer |
| Evidence assertions treated as facts | Medium | High | Give verifier keys only to jobs that test the thing |
