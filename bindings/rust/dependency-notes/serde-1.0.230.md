# serde 1.0.230

Checked on 2026-12-14 against crates.io and a local build.

- serde_derive in this lockfile requires syn 3.0.10. syn 3.x exists: crates.io lists syn 3.0.10 as the latest version (3.0.9, 3.0.8 and 3.0.7 before it).
- cargo check --locked passes in bindings/rust with this lockfile.

## Why Cargo.lock says "syn 3.0.10"

Cargo.lock has two syn packages, 2.0.111 and 3.0.10. When a crate name appears in more than one version, Cargo writes the dependency as "syn 2.0.111" or "syn 3.0.10" so the reference is unambiguous. When only one version exists it writes plain "syn". That is the normal lockfile format and cargo writes it itself. cargo check --locked reads this file without changes.
