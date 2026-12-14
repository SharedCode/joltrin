# serde 1.0.230

Checked on 2026-12-14 against crates.io and a local build.

- serde_derive in this lockfile requires syn 3.0.10. syn 3.x exists: crates.io lists syn 3.0.10 as the latest version (3.0.9, 3.0.8 and 3.0.7 before it).
- cargo check --locked passes in bindings/rust with this lockfile.
