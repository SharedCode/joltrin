# Audit archive for a self-hosted Joltrin deployment on AWS: a rotating KMS key,
# a private versioned bucket with Object Lock, a secret to hold the audit key and
# two separate IAM policies (write only, read only). Nothing here is applied by CI.
terraform {
  required_version = ">= 1.7"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

variable "bucket_name" {
  type        = string
  description = "Globally unique name for the audit archive bucket."
}

variable "retention_days" {
  type        = number
  default     = 365
  description = "Object Lock retention. Pick what your own policy requires."
  validation {
    condition     = var.retention_days >= 1
    error_message = "retention_days must be at least 1."
  }
}

resource "aws_kms_key" "audit" {
  description             = "Joltrin audit archive and audit key secret"
  enable_key_rotation     = true
  deletion_window_in_days = 30
}

resource "aws_s3_bucket" "audit" {
  bucket              = var.bucket_name
  object_lock_enabled = true
}

resource "aws_s3_bucket_public_access_block" "audit" {
  bucket                  = aws_s3_bucket.audit.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_versioning" "audit" {
  bucket = aws_s3_bucket.audit.id
  versioning_configuration {
    status = "Enabled"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "audit" {
  bucket = aws_s3_bucket.audit.id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm     = "aws:kms"
      kms_master_key_id = aws_kms_key.audit.arn
    }
    bucket_key_enabled = true
  }
}

# Governance mode: a principal with s3:BypassGovernanceRetention can still remove
# objects. Use COMPLIANCE only if nobody, including root, may do so.
resource "aws_s3_bucket_object_lock_configuration" "audit" {
  bucket = aws_s3_bucket.audit.id
  rule {
    default_retention {
      mode = "GOVERNANCE"
      days = var.retention_days
    }
  }
  depends_on = [aws_s3_bucket_versioning.audit]
}

resource "aws_s3_bucket_policy" "tls_only" {
  bucket = aws_s3_bucket.audit.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "DenyInsecureTransport"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:*"
      Resource  = [aws_s3_bucket.audit.arn, "${aws_s3_bucket.audit.arn}/*"]
      Condition = { Bool = { "aws:SecureTransport" = "false" } }
    }]
  })
}

# The secret is created empty so that no key material reaches Terraform state.
resource "aws_secretsmanager_secret" "audit_key" {
  name_prefix = "joltrin/audit-key-"
  kms_key_id  = aws_kms_key.audit.arn
}

resource "aws_iam_policy" "writer" {
  name_prefix = "joltrin-audit-writer-"
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      { Effect = "Allow", Action = ["s3:PutObject"], Resource = "${aws_s3_bucket.audit.arn}/*" },
      { Effect = "Allow", Action = ["kms:GenerateDataKey", "kms:Decrypt"], Resource = aws_kms_key.audit.arn },
      { Effect = "Allow", Action = ["secretsmanager:GetSecretValue"], Resource = aws_secretsmanager_secret.audit_key.arn },
    ]
  })
}

resource "aws_iam_policy" "auditor" {
  name_prefix = "joltrin-audit-reader-"
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      { Effect = "Allow", Action = ["s3:GetObject", "s3:GetObjectVersion"], Resource = "${aws_s3_bucket.audit.arn}/*" },
      { Effect = "Allow", Action = ["s3:ListBucket"], Resource = aws_s3_bucket.audit.arn },
      { Effect = "Allow", Action = ["kms:Decrypt"], Resource = aws_kms_key.audit.arn },
    ]
  })
}

output "bucket" {
  value = aws_s3_bucket.audit.bucket
}

output "kms_key_arn" {
  value = aws_kms_key.audit.arn
}

output "writer_policy_arn" {
  value = aws_iam_policy.writer.arn
}

output "auditor_policy_arn" {
  value = aws_iam_policy.auditor.arn
}
