# tauri-codegen 2.7.6 Rust Oracle

Generates `../recordings.json` using the unmodified `tauri-codegen 2.7.6`,
`tauri-utils 2.10.4`, `ico 0.6.0`, `png 0.18.1`, and `brotli 9.0.0` crates.

It writes only below its own directory (`./target`, `./work`, and
`../recordings.json`).

## Steps (from a fresh checkout or `git archive`)

```sh
cd internal/port/tauricodegen/testdata/oracle
cargo run --release --target-dir ./target
```

To build offline after populating your Cargo cache, add `--offline`.
Remove `./target` afterwards to avoid committing build artifacts.
