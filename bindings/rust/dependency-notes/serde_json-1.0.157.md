# serde_json 1.0.157

Checked on 2026-12-14 against crates.io and a local build.

- Why: OSV reports RUSTSEC-2026-0649, RUSTSEC-2026-0650 and RUSTSEC-2026-0659 for 1.0.145. They are fixed in 1.0.156 and 1.0.157.
- New dependency zmij 1.0.23 replaces ryu as the float formatter. It is a normal dependency declared by serde_json 1.0.157 itself (crates.io dependency list).
- zmij is published by the same account that owns serde_json (dtolnay on crates.io), its repository is https://github.com/dtolnay/zmij, and it has hundreds of millions of downloads.
- cargo check --locked passes in bindings/rust with this lockfile.
