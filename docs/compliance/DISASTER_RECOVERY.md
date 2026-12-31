# Disaster recovery

| Item | Back up | Test by |
| --- | --- | --- |
| B-tree stores and transaction logs | Volume or filesystem snapshot | Restoring to a new host and reading known keys |
| Audit log | Off-host copy, with `LastHash` stored separately | Opening it with the anchor |
| Audit keys | Secret manager with its own backup | Decrypting a restored log |
| Infrastructure | This repository | Planning into an empty account |

You set recovery time and recovery point targets. None is promised here. The `backup-verification` runbook records that a restore was taken and compared; it does not perform the restore. No recovery exercise is on record for the hosted app.
