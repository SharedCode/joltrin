# Runs offline with a mocked provider: no AWS account, nothing created.
mock_provider "aws" {
  mock_resource "aws_s3_bucket" {
    defaults = { arn = "arn:aws:s3:::example", id = "example" }
  }
  mock_resource "aws_kms_key" {
    defaults = { arn = "arn:aws:kms:us-east-1:111111111111:key/example" }
  }
  mock_resource "aws_secretsmanager_secret" {
    defaults = { arn = "arn:aws:secretsmanager:us-east-1:111111111111:secret:example" }
  }
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::111111111111:policy/example" }
  }
}

variables {
  bucket_name = "example-joltrin-audit"
}

run "secure_defaults" {
  command = apply

  assert {
    condition     = aws_kms_key.audit.enable_key_rotation
    error_message = "KMS rotation must be on."
  }
  assert {
    condition     = alltrue([aws_s3_bucket_public_access_block.audit.block_public_acls, aws_s3_bucket_public_access_block.audit.block_public_policy, aws_s3_bucket_public_access_block.audit.ignore_public_acls, aws_s3_bucket_public_access_block.audit.restrict_public_buckets])
    error_message = "All public access must be blocked."
  }
  assert {
    condition     = strcontains(aws_s3_bucket_policy.tls_only.policy, "aws:SecureTransport")
    error_message = "Plain HTTP must be denied."
  }
  assert {
    condition     = !strcontains(aws_iam_policy.writer.policy, "s3:GetObject") && !strcontains(aws_iam_policy.writer.policy, "s3:DeleteObject")
    error_message = "The writer may not read or delete the archive."
  }
  assert {
    condition     = !strcontains(aws_iam_policy.auditor.policy, "s3:PutObject") && !strcontains(aws_iam_policy.auditor.policy, "s3:DeleteObject")
    error_message = "The auditor may not change the archive."
  }
}

run "rejects_zero_retention" {
  command = plan
  variables {
    retention_days = 0
  }
  expect_failures = [var.retention_days]
}
