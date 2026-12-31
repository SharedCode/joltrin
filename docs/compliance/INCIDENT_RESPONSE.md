# Incident response

| Step | Product vulnerability (maintainer) | Your deployment (you) |
| --- | --- | --- |
| Report | Private GitHub security advisory, acknowledged within 48 hours | Your on-call channel |
| Contain | Advise a workaround | Revoke tokens and keys, cut network access |
| Preserve | Keep the report and timeline | Export the audit log and its `LastHash` before any change |
| Fix | Patch and release | Upgrade, rotate, verify |
| Notify | Publish the advisory after the fix | Your legal and contract duties. DoD contractors have their own reporting deadlines |
| Review | Add a regression test | Record the lesson and owner |

This is an outline. It has not been exercised, and no exercise record exists.
