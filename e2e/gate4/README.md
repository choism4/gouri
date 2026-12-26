# Gate 4: real-OS-input E2E harness

Gate 4 launches a real Gouri app window and drives it with **genuine operating
system input**, then asserts from both sides:

* **process side**: the app process is still alive after every gesture (a crash
  shows up as `harness app process terminated (...)` plus the Go/AppKit crash
  report), and runtime hooks (menu, navigation, download, custom scheme) report
  what they saw;
* **page side**: the page reports each DOM event it observed over IPC, including
  `isTrusted`, so a passing scenario proves the event came from the OS rather
  than from `dispatchEvent`.

It exists because static audits, synthetic DOM events and IPC smoke tests never
exercised the native input paths. The v0.4.1 drag-and-drop crash (an
`objc.SendSuper` recursion in the WKWebView drag-destination overrides) only
happens when the window server delivers a real drag. Gate 4 reproduces it: CI
job `gate4-meaningful` swaps in the v0.4.0 runtime sources and requires
`TestDragBetweenLists` to crash the app, then requires it to pass on the
current revision.

```
bash scripts/gate4.sh                          # blocking run (skips known failures)
GATE4_RUN='^TestDragBetweenLists$' bash scripts/gate4.sh
GATE4_MODE=known bash scripts/gate4.sh         # only the known failures; fails if one passes
GATE4_MODE=all bash scripts/gate4.sh           # everything
```

## Opt-in: `GOURI_GUI_TESTS=1`

Gate 4 moves the real pointer and types on the real keyboard, so it does
nothing unless `GOURI_GUI_TESTS=1` is set: `scripts/gate4.sh` and
`ci/expect-crash-on-tag.sh` print `SKIP` and exit, and every scenario skips
through `guitest.Require` (package `internal/guitest`). Only the CI workflow
sets the variable. Do not set it on a machine someone is using; run macOS and
Windows scenarios by pushing to CI. The one local option is Linux under Xvfb in
a disposable container (`docker run -e GOURI_GUI_TESTS=1 ...`), where
`scripts/gate4.sh` starts its own display.

Keystrokes are only sent after the runtime reports the harness window focused,
but anything else using the same display will still interfere.

## Layout

| Path | What it is |
| --- | --- |
| `app/` | The app under test: a plain Gouri app (`gouri.conf.json`, `dist/`) wired like a migrated app (built-in plugins, default menu plus a custom accelerator item, navigation/download hooks, a local file root served over the custom scheme). It speaks a JSON-lines control protocol on stdin/stdout. |
| `app/dist/` | The page. Every element a scenario touches lives here; every observation goes through `obs(event, data)`. |
| `osinput/` | Input injection via purego only: `CGEventPost` (CoreGraphics) on macOS, `SendInput` (user32) on Windows, XTest (`libXtst`) on X11. |
| `dragsource/` | A second native process that starts a real OS file drag (`NSDraggingSession`, GTK drag source, `SHDoDragDrop`) when pressed. |
| `harness_test.go` | Driver: builds the app and helper, launches one app process per scenario, locates elements on screen, waits for observations. |
| `scenarios_test.go` | The scenarios. |
| `contract_test.go` | Window-metrics contract (tao semantics), no input needed. |
| `known_failures.txt` | Scenarios currently failing because of a runtime defect with an open GitHub PR or issue. |
| `ci/` | CI helpers: macOS input permission grant, the v0.4.0 crash mutation check. |

All files carry the `gate4` build tag (except the app, helper and `osinput`,
which build everywhere), so `go test ./...` never moves your pointer.

## Scenarios

| Test | Real input | Asserts |
| --- | --- | --- |
| `TestDragBetweenLists` | press, drag, hover, release | trusted `dragstart`/`drop`/`dragend`, DOM moved, process alive (crashed on v0.4.0) |
| `TestFileDropFromOS` | drag from another process's native drag source | `tauri://drag-drop` with the file path |
| `TestFileDropDragDropDisabled` | drag from another process onto a `dragDropEnabled: false` window | the page's own trusted `drop` gets the file (on Linux the dragged `text/uri-list`: WebKitGTK never exposes dropped files to pages); no `tauri://drag-*` events |
| `TestMouseClicks` | click, double-click, right-click | trusted `click` (detail 1), `dblclick` (detail 2), `contextmenu` (button 2) |
| `TestKeyboardTypingAndShortcuts` | typing with Shift, Cmd/Ctrl+A/C/V/Z | `Shift`+`h` keydown, selection, `copy`, `paste` with clipboard text, `historyUndo` |
| `TestShortcutKeyUp` | `Cmd`/`Ctrl`+`A` | trusted `keyup` of the letter (AppKit drops Command-shortcut keyUp unless forwarded) |
| `TestUnicodeTextInput` | non-ASCII text through the platform text-input path | committed `input` value, trusted |
| `TestWheelScroll` | wheel over an overflow box | trusted `wheel`, `scrollTop` > 0 |
| `TestResizeByEdgeDrag` | drag the window's right edge | page `resize` and native content width shrink |
| `TestMinimizeRestore` | click a button calling `plugin:window\|minimize` | minimized, restored, still clickable |
| `TestFullscreenToggle` | click a button calling `set_fullscreen` twice | fullscreen on/off, viewport grows and returns |
| `TestSecondWindowEventsAndClose` | clicks in both windows | second window ready, `emitTo` ping/pong across windows, real click closes it, main survives |
| `TestMenuAccelerator` | `CmdOrCtrl+Shift+K` | native menu handler fires, page receives the event |
| `TestFileInputDialogCancel` | click `<input type=file>`, `Escape` | native chooser takes focus, `cancel` fires, no selection |
| `TestScriptDialogs` | click, `Return`, typing | Windows/Linux: modal `alert`/`confirm`/`prompt` block and return `true`/typed text; macOS: Tauri/wry parity (no JS panel delegate, defaults returned at once) |
| `TestTargetBlankLink` | click `target=_blank` link | navigation hook sees `isNewWindow`, denied like Tauri's default, page stays |
| `TestBlobDownload` | click a button creating `<a download href=blob:>` | download hook requested + finished, file content on disk |
| `TestRangeServedPlayer` | click a button loading `<video src="asset/sample.wav">` | metadata (60 s), seek, at least one `206` with `Content-Range` from the scheme |
| `TestDragRegionMovesAndMaximizes` | press and drag on `data-tauri-drag-region`, double-click it | window follows the pointer (native drag started from the page), double-click maximizes |
| `TestTypingAfterActivationWithoutClick` | activate the window through the runtime, then type (no click into the page) | trusted `input` with the typed text reaches the focused `<input>` |
| `TestDragRegionMovesWindow` | press on an element whose `mousedown` calls `start_dragging`, drag, release | the window's content area moves with the pointer |
| `TestCloseButtonRequestsClose` | title-bar close button (macOS, Windows) or the window manager's `Alt+F4` (Linux) on the second window | `tauri://close-requested` reaches the listening page, the window stays until the page destroys it, main survives |
| `TestCrossOriginIframeCannotInvoke` | none | a `data:` (opaque-origin) frame posting an app-command call straight to the native message handler does not run it |
| `TestTrayClickEmitsClickAndOpensMenu` (macOS) | left click on the menu bar tray icon, Down/Return | tray `Click` with position and rect, and the menu opens (its item is chosen) |
| `TestTrayLeftClickWithoutMenuThenRightClickMenu` (macOS) | left then right click on the tray icon | `showMenuOnLeftClick=false`: left click emits `Click` only; right click emits `Click` and opens the menu |
| `TestTrayMenuWorksAfterRebuild` (macOS) | open the tray menu after it was rebuilt, choose items | menu events delivered, process alive (crashed before #8) |
| `TestTrayCheckItemToggles` (macOS) | choose the tray menu's check item twice | checked state toggles on, then off |
| `TestTrayHoverEnterMoveLeave` (macOS) | pointer onto, across and off the tray icon | tray `Enter`, `Move`, `Leave` |
| `TestGlobalShortcutPressReleaseOrder` (macOS) | Ctrl+Alt+Shift+Cmd+F12 ten times | `Pressed`/`Released` strictly alternating, no duplicates |
| `TestGlobalShortcutExtendedKeys` (macOS) | Ctrl+Alt+Shift+Cmd+F13 and +Numpad7 | each registers and fires `Pressed`, `Released` |
| `TestWindowTitleReadsNativeTitle` | none | `title()` returns a title the runtime set natively and one set with `set_title {label, value}` |
| `TestCursorPositionFollowsPointer` | pointer moves over two elements | `cursorPosition()` equals the pointer in physical pixels, top-left origin |
| `TestSetClosableBlocksNativeClose` | close button click (macOS, Windows) or Alt+F4 (Linux) on a second window | with `setClosable(false)` no close is requested (macOS, Windows) or `_MOTIF_WM_HINTS` removes close, maximize and minimize (Linux: a window-manager hint, and tao emits every close request); after `setClosable(true)` the same input requests one; `is*()` getters match the `set*()` calls |
| `TestIgnoreCursorEventsAndSetEnabledBlockClicks` | real clicks on the page | no click reaches the page with `setIgnoreCursorEvents(true)` or `setEnabled(false)`; the same click arrives once each is undone |
| `TestContractWindowMetrics` | none | `inner_position`/`inner_size` are physical pixels, top-left origin; get->set round trips are stable |

## Focus and retries

Keyboard input goes only to a window that both the OS and its page
(`document.hasFocus()`) report focused: `Foreground` waits for both, and
`RequireFocused` restores focus once if another window took it on the runner.

A scenario retries once, and only when the harness shows the input never
reached the target:

- `Drag`: the target never saw the drag enter (`osinput.ErrDragNotEntered`),
  checked once more after the button is released; a drop always counts as
  reached. When the page saw the gesture start (`page.pointerdown` or
  `dnd.dragstart` in `TestDragBetweenLists`) but never a dragover, the input
  arrived and the drag fails without a retry.
- `ClickFor`: no press reached the page at all (no document-level
  `page.pointerdown`). A press without the element's click event fails.
- `RequireFocused`: focus was lost before keyboard input.

Each attempt takes its own mark, so an observation the first attempt caused
cannot make the second count as reached. Before a retry the harness waits
until the window has sent nothing for a second (at most five) and looks at
the first attempt again, so a late enter or press is counted for the attempt
that caused it instead of landing after the retry's mark; `Drag` returns the mark of the
attempt that entered, and the caller checks the drop from it. The retry rules
have unit tests with fake targets (`retry_test.go`, `osinput_test.go`) that
`scripts/gate4.sh` runs before the scenarios.

A wrong payload, path list or position, or a missing drop after the drag
entered, is never retried: those are runtime defects. Every retry prints a
`gate4 retry:` line with its reason, the native focus and geometry, and the
page's `hasFocus` and visibility, so a rising retry rate shows in the log.

## Coordinates

Element positions come from the page (`getBoundingClientRect`) and are mapped
to OS input coordinates without trusting the runtime's window-metric getters
(they are under test themselves, see `TestContractWindowMetrics`):

* **macOS**: the app measures the WKWebView's window content rect through AppKit
  and converts to Quartz global points (top-left of the primary display), the
  space `CGEventPost` uses.
* **Windows / X11**: the driver moves the real pointer into the window and reads
  the trusted `mousemove`'s `clientX/clientY` back from the page, which yields
  the viewport origin even with a GTK menu bar above the web view. The
  calibration is redone whenever the window's content rect changes.

## Adding a scenario

1. **Page**: add the element to `app/dist/index.html` (keep everything inside a
   900x600 viewport so no scrolling is needed) and report what you need from
   `app/dist/app.js` with `obs("area.event", {..., trusted: e.isTrusted})`.
   For window-level helpers the driver can call, add a function to `handlers`
   (reachable with `a.Page("main", "name", args, &out)`).
2. **Runtime hooks**: if the behaviour is only visible natively (a menu, a hook,
   a scheme request), report it from `app/main.go` with `h.native("name", data)`
   and wait for it with `a.WaitNative(since, "name", pred, timeout)`.
3. **Scenario**: add `func TestXxx(t *testing.T)` to `scenarios_test.go`:

   ```go
   func TestXxx(t *testing.T) {
       a := Launch(t)                         // skips unless GOURI_GUI_TESTS=1; fresh app process, focused
       since := a.Mark()                      // only consider newer messages
       a.Click("main", "#my-button", osinput.Left, 1)
       m := a.WaitObsSince(since, "main", "area.event", nil, 5*time.Second)
       if !boolField(m, "trusted") { t.Fatalf("not OS input: %s", m) }
       a.StayAlive(500 * time.Millisecond)    // catch deferred crashes
   }
   ```

   `Launch`, `LaunchWithoutInput` and `StartDragSource` call
   `guitest.Require(t)`; a new helper that starts a process or creates an
   injector must call it too (`TestGUITestsAreGuarded` in Gate 1 enforces this
   for `osinput.New`).

   Use `a.In` (an `osinput.Injector`) for raw gestures: `Move`, `Down`, `Up`,
   `Drag`, `Click`, `Scroll`, `Press(key, mods)`, `Chord('k', osinput.Primary()|osinput.Shift)`,
   `Type(text)`, and `osinput.DragAndDrop`. Call `a.RequireFocused("main")`
   before keyboard input.
4. **Assert both sides**: the page observation and `StayAlive`. Prefer
   observable outcomes (DOM state via `a.State()`, files on disk, native hooks)
   over timing.
5. **Known failures**: if the scenario exposes a runtime defect that another
   change will fix, add a line to `known_failures.txt` naming the OS, the test
   and the GitHub PR or issue that tracks the fix. Name `GOOS/GOARCH` (for
   example `darwin/arm64`) instead of the OS when the defect reproduces on one
   architecture only. The blocking CI step skips it on that OS. The known-failures step runs exactly the listed scenarios and
   fails when one of them passes, so the fixing PR must remove its line.
6. **Prove it bites**: when the scenario targets a fixed regression, show it
   failing on the broken revision (`ci/expect-crash-on-tag.sh <tag>` does this
   for crashes: it builds a temporary git worktree of HEAD with `pkg/` from the
   tag, so your working tree is never touched).

## CI

`.github/workflows/ci.yml` sets `GOURI_GUI_TESTS=1` and runs Gate 4 on macOS,
`windows-latest` and `ubuntu-latest`. The macOS runners are named once, in the
workflow's `runners` job. `MACOS` (currently `macos-15-intel`, because hosted
arm64 capacity is short) runs every macOS job that gates pull requests. Pushes
to main, the daily schedule and manual runs also run verify and Gate 4 on
`MACOS_ARM64` (`macos-latest`). Those runs gate no PR, and a failure there turns
them red, so `darwin/arm64` known failures are still checked:

* **macOS**: `ci/macos-grant-input.sh` adds Accessibility and PostEvent rows for
  the harness binary to the TCC databases (GitHub runners have SIP disabled).
  It refuses to run unless `CI=true`, `GITHUB_ACTIONS=true` and
  `RUNNER_ENVIRONMENT=github-hosted`, so it never touches a developer Mac.
  The driver logs `CGPreflightPostEventAccess` / `AXIsProcessTrusted`. If a
  runner truly forbids input, `GATE4_ALLOW_SKIP=1` turns the hard failure into
  a skip with that reason; CI does not set it.
* **Windows**: the interactive runner session accepts `SendInput`; the driver is
  per-monitor DPI aware so coordinates are physical pixels.
* **Linux**: `scripts/gate4.sh` starts Xvfb (1600x1000) and openbox (needed for
  edge resize, minimize and fullscreen) under `dbus-run-session`.

## Limits

* **IME composition**: scenarios commit Unicode text through the platform text
  input path (`insertText:` via the event's Unicode string on macOS,
  `KEYEVENTF_UNICODE` on Windows, keysym remapping on X11). They do not drive a
  real input-method composition session (`compositionstart`/`update`/`end`):
  that needs an IME enabled and selected on the runner (TIS input source on
  macOS, IBus/Fcitx on Linux, an IME on Windows), which Gate 4 does not do. The
  `ime-` scenarios of the parity suite do it for Korean on macOS and Windows, see
  "Typing Korean" in `../parity/README.md`.
* **macOS script dialogs**: WKWebView shows no `alert`/`confirm`/`prompt` without
  WKUIDelegate panel methods, which wry/Tauri do not implement either; the
  scenario asserts that parity.
