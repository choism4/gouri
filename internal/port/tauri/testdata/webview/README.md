# Webview reference recording

From this directory on macOS with stable Rust, the pinned dependencies
already in the Cargo cache and a working Apple SDK, run

```sh
export CARGO_TARGET_DIR="$PWD/target"
export TMPDIR="$PWD/target/tmp"
mkdir -p "$TMPDIR"
export CARGO_PROFILE_DEV_DEBUG=0 CARGO_INCREMENTAL=0
cargo run --locked --offline -j 2 > target/observed.json
cmp record.json target/observed.json
```

The program links the published tauri 2.12.7 with its test runtime and
tauri-runtime 2.12.4. It creates no native window. The window label,
file URL and plugin callback order come from a WebviewWindow built on
MockRuntime. The mock discards incoming private builder attributes and
does not render a page. The script sequence, frame flags, focus, resize
and default permission callback are recorded separately on the public
runtime pending value. This does not measure platform handles, browser
events, native thread scheduling or a JavaScript engine.
