# runtime-small comparison oracle

This zero-dependency Rust harness compiles unmodified enum definitions from
`window-vibrancy 0.8.1` (`src/macos/mod.rs`) and extracts the unmodified
`remove_hyperlink` function from `tauri-runtime-wry 2.12.5`
(`src/dialog/windows.rs`) to produce:

- `internal/port/tauriruntimewry/testdata/runtime_small.jsonl`

## Usage

Unpack `window-vibrancy-0.8.1` (SHA-256
`111e51caca442cafd9bab396628ac4d814880eaea4e63dfd76a12e9f342b5580`) and
`tauri-runtime-wry-2.12.5` (SHA-256
`b8c14a025255cc9816d401635035075b09b6cc9973b7b8fd7b8fcb8753f30f92`) from
crates.io, then run from either the repository root or this directory:

```sh
WV_SRC_DIR=/path/to/window-vibrancy-0.8.1 \
TRW_SRC_DIR=/path/to/tauri-runtime-wry-2.12.5 \
  cargo run --release --offline --manifest-path internal/port/tauriruntimewry/testdata/cmp/Cargo.toml
```

All outputs are written strictly inside
`internal/port/tauriruntimewry/testdata/cmp/generated/fixtures/`. Nothing is
written or deleted outside this directory.

## What this comparison does not cover

- Live Win32 (`DwmSetWindowAttribute`, `SetWindowCompositionAttribute`,
  `MessageBoxW`, `TaskDialogIndirect`, `GetDpiForWindow`, `GetMonitorInfoW`)
  and live AppKit (`NSVisualEffectView`, `NSGlassEffectView`, `NSWindow` sheets,
  `NSScreen`) calls; those are verified via call-order/ownership fakes in Go
  unit tests.
- `tauri::process::restart` spawning real `.app` bundles via LaunchServices;
  verified via fake `ProcessSys` plus a harmless child-process helper test.
- `calculate_window_center_position` is recorded in `main.rs` using the exact
  upstream integer expression because `tao` is not a dependency of this
  zero-dependency oracle.
