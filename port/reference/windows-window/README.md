# What Tauri does with a window on Windows

The port matches the behaviour of a Tauri app, so somebody has to look at one. `probe/` is a small
Tauri app at the versions pinned in [upstream.json](../../upstream.json). It takes one window through
each line of `scenarios.txt` and prints, after every step, what Windows and Tauri say about it.

| File | Content |
|---|---|
| `scenarios.txt` | one scenario per line: `name [options]: step | step | …` |
| `tauri.txt` | what the probe printed; compared, never edited by hand |
| `probe/` | the Tauri app, with its `Cargo.lock` |
| `taskbar.ps1` | names of the buttons on the taskbar, used by the probe and the Go test |

`TestE2EMatchesTauri` in `pkg/runtime/windows` takes a Gouri window through the same scenarios and fails
on every line that differs from `tauri.txt`. CI runs it with `GOURI_TAURI_REFERENCE=1` in a step of its
own, since it needs the desktop for itself. `GOURI_RESTART_EXPLORER=1` adds the steps after
`restart-explorer`, which would disturb other programs.

## Reading a line

`visible`, `zoomed`, `iconic` and `enabled` are the answers of Windows, `foreground` whether the window is
the foreground window, `style` and `ex` the style bits in hexadecimal. `rect` is `monitor` if the window
covers its monitor, `zoomed` or `iconic`, `first` if it is where it started, and else the client size.
After `api:` come the answers of the Tauri methods. `taskbar` and `pixel` (what the page has drawn, and
whether it was told that it is hidden) replace the state for those steps.

The Go test leaves out one bit, `WS_CLIPCHILDREN`, which Gouri sets on purpose, and the
`placement-length-0` lines: those are not about a window but show that `GetWindowPlacement` works with
the length 0 that tao passes, and `SetWindowPlacement` does not.

## Recording it again

After a change of `scenarios.txt`, the probe or the pinned versions, on a Windows machine whose desktop
nothing else uses (a hosted runner, never someone's own machine; the last scenario restarts Explorer):

```
cd port/reference/windows-window
cargo build --locked --manifest-path probe/Cargo.toml
probe/target/debug/tauri-window-probe.exe scenarios.txt > tauri.txt
```

Record twice and compare. Always run the whole file in one go: which window is in front when a
scenario starts, and so whether Windows lets a new window take the foreground, depends on the scenario
before it. The current file was recorded on GitHub's `windows-latest`, Windows Server 2025 (10.0.26100),
in [run 51250519628](https://github.com/choism4/gouri/actions/runs/51250519628); two machines gave the
same output. The probe waits 500 ms after each step. It shows one Windows version, one
monitor and 100% scaling, and nobody at the keyboard. It says nothing about other versions, several
monitors, other scale factors or the look of an animation.
