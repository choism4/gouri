# What the window builder of tauri-runtime-wry makes of its arguments

`src/main.rs` calls the unmodified tauri-runtime-wry 2.12.5: each method of the window builder once, the
builder for the 25 window configurations in `configs.txt`, and the conversions of icons, cursors, progress,
attention, device events, themes and rectangles. It prints the `Debug` text of the results. It makes no event
loop and no window. `recording-macos.txt` is its output on macOS, which
[lib_builder_test.go](../../lib_builder_test.go) compares with the Go code.

## Making the recording again

On macOS with Rust, from this directory. Everything is written below `target/`:

```sh
export CARGO_TARGET_DIR="$PWD/target"
cargo build --locked
target/debug/record-builder > target/recording-macos.txt
diff target/recording-macos.txt recording-macos.txt
rm -r "$PWD/target"
```

`Cargo.lock` holds the checksums of the crates. They are those in `port/upstream.json`.

## What it does not show

`Debug` leaves out the attributes that only one system has: owner and parent window, shadow, taskbar, window
class, title bar, and those of the mobile systems. `TestPlatformAttributes` checks them against the source.
Other systems have no recording. What a real window does with the attributes is compared by
`port/reference/runtime-window`.
