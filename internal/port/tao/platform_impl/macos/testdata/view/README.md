# Headless TaoView text scripts

On macOS with Rust stable, start in this directory in a fresh git archive.
The build, Cargo home and temporary files stay under a new scratch directory.
The keyboard probe also has its original layout mode. This uses its `--view` mode.

```sh
set -eu
work=$(mktemp -d "$PWD/run.XXXXXXXX")
export CARGO_HOME="$work/cargo" CARGO_TARGET_DIR="$work/target" TMPDIR="$work"
export CARGO_BUILD_JOBS=2 TAO_CRATE_DIR="$work/tao-0.37.3"
curl -fsSL https://static.crates.io/crates/tao/tao-0.37.3.crate -o "$work/tao.crate"
echo "02ca9c0ce2a2fd70dc4ef4449ca5e8d30e6fa0db111cd8008594602a06a68371  $work/tao.crate" | shasum -a 256 -c -
tar -xzf "$work/tao.crate" -C "$work"
echo "$CARGO_TARGET_DIR"
cargo run --locked --quiet --manifest-path ../../../../../../../port/reference/macos-keyboard/probe/Cargo.toml -- --view > "$work/view.tsv"
cmp answers.tsv "$work/view.tsv"
```

The Go package test reads the saved answers on every OS. CI repeats the
comparison with a new recording in M5_COMPARE_DIR. Each input row supplies
an action, decimal Mac scancode, characters and the callbacks delivered
during interpretation. A heading starts a fresh view. The output adds the
ordered calls and events, then hasMarkedText, marked range and preedit state.
Key fields are state, repeat, whether dead, and text (a dash means absent).

The probe builds the pinned keyboard, keycode and event modules as before.
Its build script copies twelve complete functions verbatim from the verified
view.rs into a test receiver. This preserves the actual key and text logic,
including the flags macro. The receiver supplies the state fields used by those
methods, a dummy window identity, a queue that prints events, and a scripted
input context. Foundation strings, attributed strings and NSEvents are real.
The event fields printed here do not depend on the active layout.

The Korean two-set, Japanese and dead-key examples supply plausible callbacks.
They test what tao does given those callbacks. They do not record typing,
switch input sources, show a candidate panel or test the installed IME,
responder routing, candidate placement, a live window or WebKit. In particular,
the dead-key case checks the event kind and commit, not a layout-specific accent.
