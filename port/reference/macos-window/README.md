# What Tauri does with a window on macOS

The same as [windows-window](../windows-window/README.md), for macOS: `probe/` is a small Tauri app at the
versions pinned in [upstream.json](../../upstream.json). It takes one window through each line of
`scenarios.txt` and prints, after every step, what AppKit and Tauri say about it.

| File | Content |
|---|---|
| `scenarios.txt` | one scenario per line: `name [options]: step | step | …` |
| `tauri.txt` | what the probe printed; compared, never edited by hand. Not recorded yet, see below |
| `probe/` | the Tauri app, with its `Cargo.lock` |

`TestE2EMatchesTauri` in `internal/port/tao/platform_impl/macos` takes a window of the translation through
the same scenarios, without a web view, and fails on every line that differs. Only the three lines of
`close-queued-maximize` and `close-queued-fullscreen` that show the
[departure](../../ARCHITECTURE.md#departures-from-upstream) have to differ, each exactly as
`departure_test.go` says. It needs
`GOURI_GUI_TESTS=1` and `GOURI_TAURI_REFERENCE=1`, and the same macOS version and screen as the recording.
`GOURI_TAURI_RECORDING` names another recording, for one made just before on the same machine. The runtime
does not use the translation yet, so this says nothing about a Gouri app.

## Reading a line

First the answers of AppKit: `visible`, `key`, `zoomed`, `miniaturized`, `movable`, `shadow`,
`transparent-title-bar`, `zoom-button` if it is enabled, the style mask, the level, sharing type, collection
behaviour and title visibility of the window, and the presentation options of the application. `rect` is
`screen`, `visible-frame` (the screen without menu bar and Dock), `first` if the window is where it started,
and else the frame. After `api:` come the answers of the Tauri methods, or `closed`. A closed window is still
looked at through AppKit.

`at-once` makes several calls in one turn of the main loop, before anything the first call queued can run.

## Recording it again

On a hosted runner, never on someone's own machine:

```
cd port/reference/macos-window
cargo build --locked --manifest-path probe/Cargo.toml
probe/target/debug/tauri-window-probe-macos scenarios.txt > tauri.txt
```

Record on two machines of the same kind and compare. The probe waits 700 ms after each step, and 2.5 s after a
change of fullscreen and in the scenarios that minimize.

Other macOS versions and screens give other lines: macOS 15 says that a fullscreen window is zoomed, macOS 26
says that it is not, and the coordinates follow the height of the screen.

**`tauri.txt` is not here yet.** It is added when two hosted machines have recorded the same with the probe as
it is now. Until then the test needs `GOURI_TAURI_RECORDING`.

A recording shows one macOS version and one screen at one scale. Tauri has no exclusive fullscreen, so that is not in
here; nor are several monitors, a user who drags or clicks, or the look of an animation.
