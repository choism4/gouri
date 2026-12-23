# What tauri-runtime-wry does with real windows

The same steps twice: `probe/` with the unmodified tauri-runtime-wry 2.12.5, and `run.go` with its translation
in `internal/port/tauriruntimewry`. Both open real windows and write what they
saw to a trace. `compare` then says whether each run of Gouri equals one whole run of Tauri.

| File | Content |
|---|---|
| `probe/` | the original, with its `Cargo.lock` |
| `run.go` | the translation. Nothing of Gouri's public API is used |
| `trace.go` | the trace, and the comparison |

On Windows and macOS the steps are one window with a page; setters and getters called from another thread; tasks for the main
thread, one of them given from inside another; scripts with and without an answer; a forbidden and an allowed
navigation; a second window, made on the main thread; a child web view that follows the size of its window,
moves to the other window and is closed; a close that the application refuses, and one that it does not; a
close from inside the message handler of the page that is in the window; a window that is destroyed at once;
and an exit with the code 7.

## Running it

**It opens windows and takes the focus. Run it on a hosted runner, never on someone's own machine.** Both
programs refuse to start without `GOURI_GUI_TESTS=1`. In this folder:

```
export CARGO_TARGET_DIR="$PWD/probe/target"
echo "$CARGO_TARGET_DIR"
cargo build --locked --manifest-path probe/Cargo.toml
go build -o runtime-window .
mkdir tauri gouri
probe/target/debug/runtime-window-probe tauri/1.json 1
./runtime-window gouri/1.json 1
./runtime-window compare tauri gouri
```

`.github/workflows/runtime-window-compare.yml` does that three times each on Windows.

## Reading the result

The traces have the format of the comparison harness (`e2e/parity`), version 2: per step the events that the
application got (`host`), and the answers of the getters after it (`facts`). A getter that fails is `(error)`;
the text of the error is not compared. `compare` prints the lines that only one side has, `tauri` or `gouri`,
with step and place.

A step ends when nothing has happened for half a second. The events `MainEventsCleared` are left out, as their
number depends on the time.

## What it does not show

* Input: nobody clicks, types or drags, so neither the drag and drop events nor the focus listeners of the web
  views see a user.
* What a window looks like, and what is on the screen.
* Several monitors, a change of the scale or theme, sleep.
* Icons, transparent windows, the progress bar and the overlay icon, which are not translated for Windows.
* Mobile systems.

## GTK windows on Linux

The Linux workflow builds the same probe against the locked crates and runs
each side three times under Xvfb with an isolated session bus. Use the
workflow on GitHub Actions. The display tests are opt-in and open windows.

Both sides use the same GTK application ID and start without a webview on Linux. They check the default box, sensitivity and centering. They run the shared launch,
setters, main-thread tasks, second window, refused and accepted close,
close from a main-thread callback, late hidden window and exit steps.
The runtime turns the initial event into Ready. All six recordings must
reach Exit with code 7 without a timeout. The comparison retains the
ordering of the host events and uses the nearest of the three upstream
recordings for each Go run. The artifact includes all six traces and stderr.

This checks X11 without a window manager. It cannot establish Wayland
behaviour, desktop shell badge display, physical touch input, mixed DPI
or WebKitGTK parity. The webview steps await the WebKitGTK backend.
