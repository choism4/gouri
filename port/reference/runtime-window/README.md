# What tauri-runtime-wry does with real windows

The same steps twice: `probe/` with the unmodified tauri-runtime-wry 2.12.5, and `run.go` with its translation
in `internal/port/tauriruntimewry`. Both open real windows and write what they
saw to a trace. `compare` then says whether each run of Gouri equals one whole run of Tauri.

| File | Content |
|---|---|
| `probe/` | the original, with its `Cargo.lock` |
| `run.go` | the translation. Nothing of Gouri's public API is used |
| `trace.go` | the trace, and the comparison |
| `require.go` | what a trace has to contain before it is compared |

On Windows and macOS the steps are one window with a page; setters and getters called from another thread; tasks for the main
thread, one of them given from inside another; scripts with and without an answer; a forbidden and an allowed
navigation; a second window, made on the main thread; a child web view that follows the size of its window,
moves to the other window and is closed; a close that the application refuses, and one that it does not; a
close from inside the message handler of the page that is in the window; a window that is destroyed at once;
and an exit with the code 7.

The scenario `states` (`states.go`, `probe/src/states.rs`) has two windows with pages and what an application
does with them first: limits of the size; minimizing, maximizing and fullscreen, also out of each other; a
window without decorations; the focus; the theme of a window and of the application; and a child web view that
is moved, resized and given to the other window and back. After each step both windows are asked for everything.
On Windows, Win32 is asked too (styles, placement, limits for dragging, foreground), and the steps end with
what a user or the system does: the buttons of the title bar, a change of the scale to 150 % and back, and
closing, which the application refuses once. These come as the messages that Windows sends then.
Linux does not have this scenario yet, as its windows have no web view.

## Running it

**It opens windows and takes the focus. Run it on a hosted runner, never on someone's own machine.** Both
programs refuse to start without `GOURI_GUI_TESTS=1`. In this folder:

```
export CARGO_TARGET_DIR="$PWD/probe/target"
echo "$CARGO_TARGET_DIR"
cargo build --locked --manifest-path probe/Cargo.toml
go build -o runtime-window .
mkdir tauri gouri
for run in 1 2 3; do
  probe/target/debug/runtime-window-probe tauri/$run.json $run
  ./runtime-window gouri/$run.json $run
done
./runtime-window compare tauri gouri
```

A third argument of both programs, and of `compare` after the folders, names the scenario: `common`, which is the
default, or `states`. Each needs folders of its own.

`.github/workflows/runtime-window-compare.yml` does that three times each on Windows.

## Reading the result

The traces have the format of the comparison harness (`e2e/parity`), version 2: per step the events that the
application got (`host`), and the answers of the getters after it (`facts`). A getter that fails is `(error)`;
the text of the error is not compared. `compare` prints the lines that only one side has, `tauri` or `gouri`,
with step and place.

Two traces can also be equal because both programs did nothing. So `compare` first looks at each trace on its
own, and ends with the code 2 and the reason unless there are three different runs for each side, all of the
scenario and of one system, with exactly its steps, `Ready` in the first one and `Exit` at the end. Each step
needs its events and values, every call has to be `ok`, and `(error)` is allowed only for a window or web view
that is gone. A wait that ran out is never accepted, also not when both sides have it.

A step ends when nothing has happened for half a second. The events `MainEventsCleared` are left out, as their
number depends on the time.

Some neighbouring events have no order, and `compare` puts them into one: `Focused` against what a page
does (its requests, load events, title and messages), and the result of a script against a message of a page.
They come from different processes of WebView2. Of 96 recordings of Tauri on Windows Server 2022 and 2025, 47 had
`Focused` before the first request and 49 after it, and 5 had the result of the first script before the message
of the second. How often each order occurs differs between Tauri and Gouri when the processor is busy; `compare`
does not show that.

`Focused` of two windows and `ThemeChanged` of two windows have no order either: three recordings of `states` with
Tauri on one runner had both orders of each. The order of the events of one window counts.

## What it does not show

* Input: nobody clicks, types or drags, so neither the drag and drop events nor the focus listeners of the web
  views see a user.
* What a window looks like, and what is on the screen.
* Several monitors, a real change of the scale (`states` sends the message for it), a change of the theme of the
  system, sleep.
* Explorer's rendering of progress and overlays. The Windows step compares the results of dispatch.
  ITaskbarList4 has no getter for the displayed state. The step also queries both WM_GETICON slots,
  replaces the small icon and reads a client pixel after resizing a transparent window without a web view.
  The probe pins softbuffer 0.4.6 from the tauri-runtime-wry 2.12.5 lock file.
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
