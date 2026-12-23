# Linux event loop comparison

From a clean archive, change into this directory. The headless recording
needs Python 3, curl and rustc. It opens no display.

```sh
set -eu
mkdir -p work
curl -fsSL https://static.crates.io/crates/tao/tao-0.37.3.crate -o work/tao.crate
python3 record.py work/tao.crate > work/headless
diff -u answers.txt work/headless
```

The recorder checks the archive SHA-256 and compiles the original cursor,
edge, hit-test and run_return code verbatim. headless.rs supplies the queue,
clock, GTK iteration and event stand-ins. The package test replays 35 cursor
names, 390 resize points and one iteration trace, including two queued draws,
a user event before activation and an exit code changed during destruction.
It cannot validate GTK, real timeouts, the window manager or native signals.

## Native comparison on GitHub Actions only

The linux-window-compare workflow runs this second program on Linux under
Xvfb with GTK 3 and D-Bus development packages, xauth and Xvfb installed.
It uses the full published crate locked in Cargo.lock. In this directory
after the headless steps, the job runs

```sh
test "$GITHUB_ACTIONS" = true
export CARGO_TARGET_DIR="$PWD/work/target" CARGO_HOME="$PWD/work/cargo" TMPDIR="$PWD/work"
export GDK_BACKEND=x11
echo "$CARGO_TARGET_DIR"
cargo build -j 2 --locked
timeout 30 xvfb-run -a work/target/debug/linux-window-comparison > work/actual
export TAO_XVFB_RECORDING="$PWD/work/actual"
```

The next job step runs TestXvfbRustWindow from the repository root in a
separate Xvfb session. It compares the hidden window and the same window
after queued changes to title, decorations, closability and visibility,
then checks the run_return result. It does not generate real input or
exercise Wayland, an IME, multiple displays, desktop portals or a compositor.
