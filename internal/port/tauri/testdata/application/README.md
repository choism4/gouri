# Application lifecycle recording

Run from this directory in a fresh git archive on macOS with Rust and the
platform SDK available. Cargo fetches the locked dependencies. The unmodified
tauri 2.12.7 crate uses its test runtime, with default features disabled.
No WebKit window or native menu is created. All build and recording outputs
belong to this directory.

```sh
mkdir -p tmp
export TMPDIR="$PWD/tmp" CARGO_HOME="$PWD/.cargo-home" CARGO_TARGET_DIR="$PWD/target"
echo "$CARGO_TARGET_DIR"
cargo run --locked -j 2 >tmp/result.json
cmp trace.json tmp/result.json
```

The five cases record plugin initialization, creation callbacks, setup,
replacement, removal, failure, close requests, one close veto, exit and
the return code. Two cases also record the URL from the created webview.
MainEventsCleared is excluded because it depends on how long the queue
takes to drain. The test runtime does not expose injected scripts, implement
native menus, or generate a Destroyed callback during close. The Go tests
exercise preparation and destruction separately. They substitute factories
for the command plugins and the window constructors owned by other slices.
