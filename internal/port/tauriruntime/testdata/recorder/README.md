# Recorder for tauri-runtime 2.12.4

Writes down what the published crates answer, for `recording_test.go`. It uses types and functions
only: it makes no event loop, no window and no web view, and it needs no display.

Run it on macOS with Rust 1.98.1, in this directory:

```sh
export CARGO_HOME="$PWD/out/cargo-home" CARGO_TARGET_DIR="$PWD/out/target"
cargo run --locked
```

It writes below `out` only, the downloaded crates and the build included:

- `out/recording.json`, which is `../recording.json`
- `out/alphanumeric_table.go`, which is `alphanumeric_table.go` of the package

Copy the two files to update them, and delete `out` afterwards.

`cases.json` holds the inputs: labels, window configurations and JSON texts. The Go test takes them
from the recording. The table depends on the Unicode version of the Rust standard library, which the
recording names.
