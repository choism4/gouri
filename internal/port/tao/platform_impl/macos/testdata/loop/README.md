# macOS loop recording

On a macOS GitHub Actions runner with Go 1.26 and stable Rust, from a fresh
archive of this commit, run

```sh
cd internal/port/tao/platform_impl/macos/testdata/loop
bash compare.sh
```

Each scenario runs a real AppKit loop in a process of its own. Build caches and
traces are under this directory's target. The Rust program uses the published,
unmodified tao 0.37.3.

These run on both sides, and the traces have to be the same:

| Scenario | What it shows |
|---|---|
| basic | a hidden window: launch, wait, user event, deadline, redraw, close, exit code |
| visible | AppKit draws a window, by itself and while the handler runs. On macOS 15, where this runs, the first drawing comes before Init; other versions have not been recorded |
| twice | exit in Init, then a second run with the first exit code |
| delegate | reopen, opened addresses and an activity, before and after the launch |
| policy | the activation policy, read back |
| terminate | `terminate:` delivers LoopDestroyed and ends the process with 0 |

For these only the trace of the Go side is checked. tao hangs in dialog and
terminate-inside, since it locks its handler twice. For terminate-panic its trace
is recorded as well, to see what comes of a panic that goes through AppKit:

| Scenario | What it shows |
|---|---|
| panic | a panic of the handler comes out of the run and is logged with its place; the next run works |
| dialog | a reopen during an alert that the handler has opened, which stays open for a moment longer, comes soon after it |
| terminate-panic | a panic in LoopDestroyed is logged and ends the process with 2 |
| terminate-inside | `terminate:` called by the handler ends the process |
| command-key | the key window gets a key release once, with and without Command |

The calls to the delegate are made by the program, not by the Dock or by
LaunchServices, and the key events are not real input. Not covered: Dock
rendering, changes of the screen, and exact timing.
