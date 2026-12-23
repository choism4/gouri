# Mobile bridge reference recording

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

The program links the published tauri 2.12.7 with its mock runtime. It creates
no native windows. It records desktop multiple-window support, channel ID
serialization and two sends through shared channel handles. The Go comparison
checks the recorded ID against the wire value because process-wide counters
depend on test order.

The crate excludes plugin::mobile, path::android and ios on desktop. The Go
tests exercise these interfaces with fake hosts. Device builds still need to
verify JVM thread attachment, class loading, Swift object lifetimes, the UI
queue and JavaScript delivery through a running webview.
