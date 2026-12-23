# c5_oracle

Records ground-truth answers from the unmodified `sublime_fuzzy = "0.7.0"` crate
used by `tauri-cli 2.12.6` (`src/mobile/ios/mod.rs`) for device and simulator
fuzzy matching, including `.rev().max_by_key(...)` tie-breaking.

## Reproduce from a fresh `git archive`

Run from the root of `internal/port/tauricli/mobile/ios/testdata/c5_oracle`,
setting `CARGO_TARGET_DIR` to a directory of your own (never run `cargo clean`):

```sh
export CARGO_TARGET_DIR="$PWD/.target"
echo "$CARGO_TARGET_DIR"
cargo run --locked --release -- "$PWD"
rm -rf "$CARGO_TARGET_DIR"
```

This writes only `recordings.json` in this directory and builds only under
`$CARGO_TARGET_DIR`.

## What this comparison cannot cover

- `cargo-mobile2` live `devicectl`, `simctl`, `ios-deploy`, and `xcodebuild`
  execution (covered in Go via `util.Runner` fakes and in the existing
  `internal/port/cargomobile2/apple/device` recordings).
- Real Xcode launching, simulator booting, USB cable tunnel addresses, and
  physical iOS device deployment.
- Full `tauri-cli` crate linking (`clap` runtime help text formatting and OS
  signals).
