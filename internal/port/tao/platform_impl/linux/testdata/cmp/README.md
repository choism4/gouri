# tao linux-small comparison oracle

This zero-dependency Rust harness extracts unmodified functions and D-Bus /
`libunity` string literals from `tao 0.37.3`:

- `src/platform_impl/linux/portal.rs` (`color_scheme_to_theme` and D-Bus names)
- `src/platform_impl/linux/taskbar.rs` (`libunity.so.{4,6,9}` library names)
- `src/platform_impl/linux/x11/xdisplay.rs` (`XNotSupported::description`)

to produce `internal/port/tao/platform_impl/linux/testdata/linux_small.jsonl`.

## Usage

Unpack `tao-0.37.3` (SHA-256
`02ca9c0ce2a2fd70dc4ef4449ca5e8d30e6fa0db111cd8008594602a06a68371`) from
crates.io, then run from either the repository root or this directory:

```sh
TAO_SRC_DIR=/path/to/tao-0.37.3 \
  cargo run --release --offline --manifest-path internal/port/tao/platform_impl/linux/testdata/cmp/Cargo.toml
```

All outputs are written strictly inside
`internal/port/tao/platform_impl/linux/testdata/cmp/generated/fixtures/`.
Nothing is written or deleted outside this directory.

## What this comparison does not cover

- Live X11 `XInput2` event delivery (`device.rs`), live `libunity` calls
  (`taskbar.rs`), and live session D-Bus daemon calls (`portal.rs`); those are
  verified with call-order/ownership fakes in `small_test.go` and
  `x11/xdisplay_test.go`.
- Real GDK display/monitor enumeration and X11 `XConnection` open/close run
  under `xvfb-run` in `.github/workflows/linux-keyboard-compare.yml`
  (`TestLinuxRealSmallUnderXvfb`).
