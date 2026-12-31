# AWS audit archive

A template for keeping Joltrin audit logs: a rotating KMS key, a private versioned bucket with Object Lock, an empty secret for the audit key, and separate write and read IAM policies. Applying it creates billable resources. It has been tested with a mocked provider only and never applied.

Needs Terraform 1.7 or later.

```bash
cd deploy/terraform-aws
terraform init -backend=false
terraform test          # offline, mocked provider, creates nothing
```

For real use, configure an encrypted remote state backend first, then `terraform plan -var bucket_name=<unique-name>` and review it. After apply, put 32 random bytes in the secret yourself.
