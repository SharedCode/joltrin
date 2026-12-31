# Key management

| What | Rotate by | Joltrin does | You do |
| --- | --- | --- | --- |
| Service account credential | Replacing it | Reminds, gates revocation | Create, test, revoke |
| Application secret | Replacing it | Reminds | Store in a secret manager |
| TLS certificate | Renewal | Gate reloads a renewed file | Issue and renew |
| KMS backing key | Provider rotation | Terraform turns it on | Keep old versions |
| Audit encryption key | New key ID, keep the old ones | Reads old records with old keys | Generate 32 random bytes, store, retire |
| Audit signing key (Ed25519) | New key, keep old public keys | Signs and verifies | Record which key covered which period |

The rotation period (90 days) and reminder window (3 days) in the credential check are example defaults. CMMC and SOC 2 do not fix either number.

The credential check reads an inventory with no field for key material, and rejects unknown fields. Run it daily from your scheduler; it exits 1 when something needs action. It does not send messages itself.

AES-256 is not the same as FIPS 140-3 validation.

## FIPS 140-3 build

| Step | Command or check |
| --- | --- |
| Build the image | `docker build --build-arg GOFIPS140=v1.0.0 --target runtime .` |
| Or a binary | `GOFIPS140=v1.0.0 go build ./tools/httpserver` |
| Confirm | `go version -m <binary>` shows `GOFIPS140=v1.0.0` |
| Module | [CMVP certificate 5247](https://csrc.nist.gov/projects/cryptographic-module-validation-program/certificate/5247), overall level 1 |

Check that your operating system and hardware are among the certificate's tested environments. Code outside the Go standard library, such as the OpenPGP package in `pgpkit`, is outside the module. Joltrin itself holds no FIPS certificate.
