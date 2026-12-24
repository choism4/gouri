# What tauri-runtime-wry does with real windows

The same steps twice: `probe/` with the unmodified tauri-runtime-wry 2.12.5, and `run.go` with its translation
in `internal/port/tauriruntimewry`. Both open real windows and write what they
saw to a trace. `compare` then says whether each run of Gouri equals one whole run of Tauri.

| File | Content |
|---|---|
| `probe/` | the original, with its `Cargo.lock` |
| `run.go` | the translation. Nothing of Gouri's public API is used |
| `probe/src/macos.rs`, `run_macos.go` | the scenario `macos` on both sides |
| `probe-document/`, `run_document_macos.go` | the scenario `document`, with the whole of tauri 2.12.7 and of `internal/port/tauri` |
| `document/` | the pages and the steps of that scenario, one copy for both sides, and the application of the port |
| `trace.go` | the trace, and the comparison |
| `require.go`, `require_macos.go`, `require_document.go` | what a trace has to contain before it is compared |

On Windows and macOS the steps are one window with a page; setters and getters called from another thread; tasks for the main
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

The scenario `document`, also for macOS, asks who may call a command. Here both programs are applications, with
one page of the application's own scheme and three commands. The page gets a JSON text of 9000 characters and
2048 bytes over a channel, which it has to fetch, and then tries to read both a second time. A subframe that was
given the invoke key asks for the command `secret`, once with a message and once over the scheme `ipc`. The page
itself asks over the scheme without the private value of its document, with it, and, after a navigation, with the
value of the document before.

Four of these requests have another answer on purpose: Tauri answers whoever has the invoke key, and the port
refuses the subframe on both routes, a request without a value, and one with an old value
(`port/ARCHITECTURE.md`). `document/steps.json` has both answers. Each side must give exactly its own, and
whether the command ran is recorded as well; only then are the two left out of the comparison. No page can read
the private value, so `document/document.go` takes it from the requests, in front of the port. Neither it nor
the invoke key is written to the trace. The number of values is: one for each document. With every report both
programs also check that the address of the last commit is the one that the document had when it began, because
the port pairs a document with its commit by that address.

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

`.github/workflows/runtime-window-compare.yml` does that three times each on Windows, and
`runtime-window-compare-macos.yml` all three scenarios on macOS. A last argument names the scenario, `common`
(the default), `states`, `macos` or `document` (with the program of `probe-document/`), for a run and for
`compare`; each needs folders of its own for the traces.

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

Minimizing is an animation without a fixed length. Of 45 recordings of Tauri on hosted macOS runners 39 had asked
before it was over, so the two runs of a day did not agree with each other. Both programs now ask until the
window says that it is minimized, or no longer, and write down when that was. Each step also has the time of its
events. `compare` prints these times for the steps that waited and compares none of them. In the old recordings
Gouri lost the focus within the first two seconds more often than Tauri (28 of 33 against 8 of 45); the printed
times show whether that is so.

Some neighbouring events have no order, and `compare` puts them into one: `Focused` against what a page
does (its requests, load events, title and messages), and the result of a script against a message of a page.
They come from different processes of WebView2. Of 96 recordings of Tauri on Windows Server 2022 and 2025, 47 had
`Focused` before the first request and 49 after it, and 5 had the result of the first script before the message
of the second. How often each order occurs differs between Tauri and Gouri when the processor is busy; `compare`
does not show that.

`Focused` of two windows and `ThemeChanged` of two windows have no order either: three recordings of `states` with
Tauri on one runner had both orders of each. The order of the events of one window counts.

## What it does not show

* In the scenario `document`: a page that finds the private value of its document, a popup, a page of another
  origin, and a request that is on its way while the page changes. The old value is sent by the new document.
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

The Linux workflow runs each side three times under Xvfb with an isolated
session bus, first with bare windows and then with WebKitGTK. Use GitHub
Actions for these display tests. Both programs use the same GTK application
ID and check the default box, sensitivity and centering.

The default eight steps exercise launch, setters, main-thread tasks, another
window, close requests, close inside a callback, a hidden window and exit.
Setting `GOURI_PROBE_WEBKITGTK=1` for both programs and the comparison selects
`runtime-window-webkitgtk`. Its twelve steps include scripts, navigation,
a child web view and reparenting. A message from the page requests closure.
The validator requires the web view events and results in addition to the GTK
facts. The artifact includes all twelve recordings and their stderr logs.

The probes exercise the runtime directly. They do not load the application
plugin or the invoke-key script. These runs cannot establish the document
handshake, page-cache restoration, Wayland behaviour, desktop shell badges,
physical touch input or mixed DPI.
