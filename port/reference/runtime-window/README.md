# What tauri-runtime-wry does with real windows

The same steps twice: `probe/` with the unmodified tauri-runtime-wry 2.12.5, and `run.go` with its translation
in `internal/port/tauriruntimewry`. Both open real windows with pages of a custom scheme, and write what they
saw to a trace. `compare` then says whether each run of Gouri equals one whole run of Tauri.

| File | Content |
|---|---|
| `probe/` | the original, with its `Cargo.lock` |
| `run.go` | the translation. Nothing of Gouri's public API is used |
| `probe/src/macos.rs`, `run_macos.go` | the scenario `macos` on both sides |
| `trace.go` | the trace, and the comparison |
| `require.go`, `require_macos.go` | what a trace has to contain before it is compared |

The steps are: one window with a page; setters and getters called from another thread; tasks for the main
thread, one of them given from inside another; scripts with and without an answer; a forbidden and an allowed
navigation; a second window, made on the main thread; a child web view that follows the size of its window,
moves to the other window and is closed; a close that the application refuses, and one that it does not; a
close from inside the message handler of the page that is in the window; a window that is destroyed at once;
and an exit with the code 7.

The scenario `macos` has other steps, for what only macOS has. The window begins with an overlay title bar and
moved traffic lights. Then come the changes of the style, the title bar, both kinds of fullscreen, minimizing,
the level, the sheet of a disabled window, the badge, the theme, the activation policy, and hiding the
application. Eight more windows are made in different ways and destroyed, and the red button closes the first
one. After each step the program also asks AppKit: which view has the keyboard, the style mask, the level, and
the places of the content, the page and the three buttons.

## Running it

**It opens windows and takes the focus. Run it on a hosted runner, never on someone's own machine.** Both
programs refuse to start without `GOURI_GUI_TESTS=1`. In this folder:

```
cargo build --locked --manifest-path probe/Cargo.toml
go build -o runtime-window .
mkdir tauri gouri
for run in 1 2 3; do
  probe/target/debug/runtime-window-probe tauri/$run.json $run
  ./runtime-window gouri/$run.json $run
done
./runtime-window compare tauri gouri
```

`.github/workflows/runtime-window-compare.yml` does that three times each on Windows, and
`runtime-window-compare-macos.yml` both scenarios on macOS. A last argument names the scenario, `common` or
`macos`, for a run and for `compare`; each needs folders of its own for the traces.

## Reading the result

The traces have the format of the comparison harness (`e2e/parity`), version 2: per step the events that the
application got (`host`), and the answers of the getters after it (`facts`). A getter that fails is `(error)`;
the text of the error is not compared. `compare` prints the lines that only one side has, `tauri` or `gouri`,
with step and place.

Two traces can also be equal because both programs did nothing. So `compare` first looks at each trace on its
own, and ends with the code 2 and the reason unless there are three different runs for each side, all of the
scenario and of one system, with exactly its steps, `Ready` in the first one and `Exit` at the end. Each step
needs its events and values, every call has to be `ok`, and `(error)` is allowed only for a window or web view
that is gone. A wait that ran out is never accepted, also not when both sides have it. In the scenario `macos` each step
also needs all that AppKit was asked for, and the badge and the activation policy must follow the calls.

A step ends when nothing has happened for half a second. The events `MainEventsCleared` are left out, as their
number depends on the time.

## What it does not show

* Input: nobody clicks, types or drags, so neither the drag and drop events nor the focus listeners of the web
  views see a user.
* What a window looks like, and what is on the screen.
* Several monitors, a change of the scale or theme, sleep.
* Icons, transparent windows, the progress bar and the overlay icon, which are not translated for Windows.
* Linux and mobile systems.
