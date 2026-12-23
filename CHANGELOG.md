# Changelog

All notable changes to Gouri are documented in this file.

## [Unreleased]

### Changed
- **The JavaScript API answers like Tauri 2.12.7.** Entries marked **Breaking** can change what an existing application sees.
  - **Breaking:** `listen` and `once` of the compat package and of `window.__TAURI__` go through `plugin:event|listen`. With capabilities a page needs `core:event:allow-listen` (part of `core:default`) and is refused without it; before, any page could listen. The `gouri://<event>` DOM events that already existed are still sent, with the payloads they had.
  - **Breaking:** listeners get `null` for `tauri://focus`, `tauri://blur` and `tauri://destroyed` instead of `true`, `false` and `{"label": ...}`. Which window it was is the target of the listener: `new Window(label).listen(...)`. Payloads an application sends under these names arrive unchanged.
  - **Breaking:** events with a target reach the listeners Tauri reaches: a listener without a target gets every event, and `emitTo(label)` reaches listeners of a window, web view or both with that label. Names with characters other than letters, digits, `-`, `/`, `:` and `_` are refused.
  - `tauri://webview-created` and `tauri://window-created` are sent, with `{"label": ...}`, to pages that may listen and do. They are not DOM events.
  - **Breaking:** `tauri://created` and `tauri://error` of a `WebviewWindow` are only seen by the object that was created, not by other listeners.
  - **Breaking:** creating a window from a page needs `core:webview:allow-create-webview-window`, also through the older command `plugin:window|create`, for which `core:window:allow-create` alone was enough. The new command `plugin:webview|create_webview_window` takes `{options}` and answers `null`.
  - **Breaking:** the options of a new window apply before it is shown, and `x`, `y`, `fullscreen`, `maximized`, `acceptFirstMouse`, `backgroundColor`, `backgroundThrottling`, `closable`, `focusable`, `focus`, `alwaysOnBottom`, `visibleOnAllWorkspaces` and `contentProtected` are no longer ignored. A window with `focus: false` stays in the background; `x` without `y`, or either with `center`, is not a position.
  - **Breaking:** a window with `contentProtected` is not created when the system cannot keep it out of screen captures, which is always so on Linux.
  - **Breaking:** a window with the URL `index.html` loads `/`, so `location.pathname` is `/` instead of `/index.html`. This includes windows made in Go and in the configuration.
  - **Breaking:** inline menu items are made by the command that adds them (`Menu.new`, `Submenu.new`, `append`, `prepend`, `insert`), which is the only permission they need. All kinds work, nested ones too. `action` gets the id and nothing else. An inline item with an `icon` is an icon item even if it has `items`, and `prepend` with several items puts the last one first, as Tauri does.
  - **Breaking:** `join`, `normalize`, `dirname`, `extname` and `basename` are commands with permissions (part of `core:path:default`) and follow the rules of the system: a backslash separates on Windows only, `extname` has no leading dot, `dirname("file")` is empty, and a path without parent, extension or name is an error.
  - **Breaking:** `getTauriVersion` asks `plugin:app|tauri_version` and needs its permission (part of `core:app:default`).
  - **Breaking:** `resolveResource` maps `..` and absolute paths to `_up_` and `_root_`, where the bundler puts such resources.
  - Commands without a result resolve to `null` instead of `undefined`. `emit` and `emitTo` resolve to `undefined`, as in `@tauri-apps/api`.
  - New: `window.theme()`, `getIdentifier`, `getBundleType` (`null` for bundles on Windows and Linux so far), `supportsMultipleWindows` and `menu.removeAt()` with its own command.
- **`core.WindowOptions`** has the new fields `X`, `Y`, `Maximized`, `AlwaysOnBottom`, `VisibleOnAllWorkspaces`, `ContentProtected`, `Closable`, `Focusable` and `Focus`. **Breaking:** the same keys in the `windows` list of the configuration take effect; they were ignored.

### Fixed
- **macOS: clicking a tray or app menu item after the menu changed could crash (`pkg/plugin/menu`).** Every `append`/`insert`/`remove`/`popup`/`NativeHandle` rebuilt a new `NSMenu` and released the old one together with its click target, while `NSStatusItem`, `NSApp.mainMenu` and open popups kept the old menu whose items' weak target now pointed at freed memory. Menus are now rebuilt in place on one stable `NSMenu`/target, and `Destroy` detaches items before releasing the target.
- **macOS: menu item updates raced with menu rebuilds (`pkg/plugin/menu`).** `setText`/`setEnabled`/`setChecked` read the native item maps off the main thread while a rebuild replaced them, which crashed under concurrent use; the lookup now runs on the main thread.
- **Menu: popping up a `Submenu` detached its items from the installed menu (`pkg/plugin/menu`).** Later `setText`/`setEnabled`/`setChecked` calls on those items silently stopped updating the native menu.
- **macOS: `menu.popup(at)` used screen coordinates (`pkg/plugin/menu`).** The position is now relative to the window content area like Tauri/muda, accepts `Logical`/`Physical` positions, and converts physical pixels with the window scale factor.
- **macOS: tray icons with a menu never emitted `Click` events and ignored `showMenuOnLeftClick: false` (`pkg/plugin/tray`).** The menu was installed permanently on the `NSStatusItem`, so AppKit consumed every click. The menu is now attached only for the click that opens it (as tray-icon does), right click and Control-click always open it, and left click honours `showMenuOnLeftClick` (option and the new `plugin:tray|set_show_menu_on_left_click` command).
- **Tray `Click` events now carry `position` and `rect`** (physical pixels, top-left origin) like Tauri's `TrayIconEvent`, and macOS tray icons keep their aspect ratio (max height 22pt) instead of being squashed to 18x18.
- **macOS: global shortcuts already owned by another app registered "successfully" but never fired (`pkg/plugin/global_shortcut`).** `RegisterEventHotKey` is now called with `kEventHotKeyExclusive` like global-hotkey, and the conflict surfaces as an error wrapping `ErrShortcutAlreadyRegistered`.
- **macOS: global shortcut `Pressed`/`Released` events could arrive out of order or duplicated (`pkg/plugin/global_shortcut`).** Each Carbon event started its own goroutine; events are now delivered in order on one goroutine, repeated presses without a release are dropped, and events that are not Gouri's are passed on with `eventNotHandledErr`.

## [v0.4.1] - 2026-12-08

### Fixed
- **macOS: in-page drag crashed the app (`pkg/runtime/darwin`).** `GouriWKWebView` drag-and-drop overrides forwarded non-file drags (e.g. HTML5 drag of a kanban card) with `purego/objc.SendSuper`, which derives the superclass from the receiver's dynamic class. Cocoa isa-swizzles live web views into runtime subclasses, so the lookup re-entered the override and recursed until the stack overflowed (`SIGSEGV`). Overrides now call `objc_msgSendSuper` with the defining class's superclass (`WKWebView`) through the new `objc.SendSuperUintptrWithID` / `objc.SendSuperBoolWithID` helpers, covered by a dynamic-subclass regression test.
- `gouri version` now reports the current release; the CLI version constant had stayed at `v0.2.0` since v0.2.0.

## [v0.4.0] - 2026-12-08

### Added
- **Per-window and per-origin IPC capabilities (`DisableIPC` + `IPCPolicy`):** IPC isolation enforced at both bridge injection and the native message handlers on all 3 OSes, with window-label, origin/URL pattern, and command allow/deny rules.
- **3-OS WebView hooks:** `OnNavigation` (main-frame and new-window policy), per-window `UserAgent`, `OnPageLoad` (`Started`/`Finished`/`Failed`), and `OnDownload` (`DownloadRequested` with destination override or cancel, `DownloadFinished`).
- **Automatic CSP header delivery** on HTML asset responses from `cfg.App.Security.CSP`, including custom asset providers.
- **`plugin:opener`** (`open_url`, `open_path`, `reveal_item_in_dir`) on all 3 OSes, with JS/TS compat and `gouri migrate` aliasing.
- **Cross-window `event.emit()` / `emitTo()`** routed through Go `plugin:event` IPC, synchronous `onCloseRequested` `preventDefault()`, and the `tauri://destroyed` lifecycle event.
- **Declarative `WindowOptions` and native controls:** `decorations`, `alwaysOnTop`, `skipTaskbar`, `shadow`, `maximizable`, `minimizable`, `center`, `theme`, `trafficLightPosition`, `vibrancy`, `MenuItem.Checked`, `OnWebContentProcessTerminate`, `SetOnWindowFocusChanged`, `RaiseFileDescriptorLimit`, and `single_instance.RegisterAndAcquire`.
- Public `updater.Plugin.AddPending` / `RegisterPending`.
- Built-in `plugin:log`, native macOS `webview.setZoom`, and `Router.SetFallback`.
- Raw binary IPC bodies and request headers, a `dpi` compat subpath, and extended `fs`/`path`/`clipboard`/`dialog`/`notification` parity.

### Changed
- `plugin:shell|open` and `plugin:opener` restrict URLs to `http://`, `https://`, and `mailto:` by default.
- The production entry URL defaults to `gouri://localhost/` with SPA route fallback.
- Real `CGO_ENABLED=0` `clipboard`, `shell`, and `notification` implementations on Windows and Linux replace the remaining `ERR_UNSUPPORTED` stubs.

### Fixed
- `plugin-updater.js` no longer swallows errors silently.
- `gouri migrate` no longer flags `tauri-build` as a native-engine dependency.
- macOS: binary IPC decoding, raw body encoding, and headers are wired in the default internals script.

## [v0.3.0] - 2026-12-08

### Added
- **3-OS runtime parity:** `WithOnWindowCloseRequested`, `WithOnExitRequested`, `WithOnReopen`, `WithOnOpenURLs`, a multi-window registry (`NewWindow`/`Windows`/`GetWindow`), native file drag-and-drop (`tauri://drag-*`), extended `plugin:window|*` methods, and `tauri://focus`/`blur`/`resize`/`move` events on macOS, Windows, and Linux.
- **Built-in Zero-Cgo plugins:** `tray`, `menu`, `global_shortcut`, `autostart`, `window_state`, `deep_link`, `os`, `notification`, `single_instance`, `sql` (`database/sql` bridge), `fs` (`copyFile` and scoped `watch`/`watchImmediate`/`unwatch`), and `pkg/ipc.Channel` streaming.
- **`pkg/plugin/updater`:** Pure Go BLAKE2b-512 + Minisign Ed25519 signature verification with atomic macOS `.app` bundle swap, rollback, and relaunch.
- **`gouri build` release packaging:** `bundle.resources`, `bundle.macOS.infoPlist`, `bundle.macOS.frameworks` (versioned `.dylib` symlinks preserved), Hardened Runtime signing (`--sign-identity`, `--entitlements`, `--hardened-runtime`), `--dmg`, and `--notarize`.
- `gouri migrate` imports `resources`, `frameworks`, `signingIdentity`, `entitlements`, `CFBundleURLTypes`, and updater `pubkey`/`endpoints` from `tauri.conf.json`.
- macOS `SetActivationPolicy`, `SetTrafficLightPosition`, and `plugin:window|set_theme`.
- GitHub Pages landing site and social preview.

### Fixed
- macOS: the main OS thread is locked in package `init()` to prevent a dispatch deadlock before `Run()`.

## [v0.2.0] - 2026-12-07

### Added
- **Zero-Cgo Windows `WebView2` backend (`pkg/runtime/windows`):** Pure-Go Win32 + `WebView2` COM runtime using `syscall.SyscallN` vtable bindings (`ICoreWebView2Environment`, `ICoreWebView2EnvironmentOptions4`, `ICoreWebView2CustomSchemeRegistration`, `ICoreWebView2Controller`, `ICoreWebView2`, `WebResourceRequested`, `WebMessageReceived`, `NavigationCompleted`) with both `WebView2Loader.dll` and direct Evergreen `EmbeddedBrowserWebView.dll` discovery, native Win32 file/message dialogs (`pkg/plugin/dialog_windows.go`), and `gouri://` custom scheme + HTTP `206 Partial Content` Range streaming. Real-hardware verified on Windows `amd64` with Microsoft Edge WebView2 `158.0.4370.61` (`smoke-app.exe --smoke-test` and `gouri.exe dev --smoke-test` in `0.80 s`).
- **Zero-Cgo Linux `WebKitGTK` backend (`pkg/runtime/linux`):** Pure-Go `GTK3` + `WebKitGTK` (`4.1` with `4.0` fallback) runtime loaded dynamically via `ebitengine/purego` (no gcc, no Cgo, no `pkg-config` at build time), native GTK3 file/alert dialogs (`pkg/plugin/dialog_linux.go`), and `gouri://` URI scheme + HTTP `206` Range streaming. Real-hardware verified on Ubuntu `arm64` with WebKitGTK `4.1` and `xvfb-run`.
- **Cross-platform runtime factory & CLI scaffolds:** Platform-neutral `pkg/runtime.NewApp(...)` factory across macOS, Windows, and Linux; unified `gouri init`, `gouri build` (`.app` on macOS, `.exe` + DLL bundling on Windows, ELF + `.desktop` + `.so` bundling on Linux), `gouri dev --smoke-test`, and `gouri migrate` scaffolds.
- **Reproducible benchmarks, 3-OS CI & distribution:** Self-contained `<10 s` benchmark script (`benchmarks/repro/bench.sh`), 3-OS GitHub Actions CI (`macos-latest`, `ubuntu-latest`, `windows-latest`), Homebrew tap (`brew install choism4/tap/gouri`), and POSIX `scripts/install.sh` supporting prebuilt `darwin/arm64`, `linux/amd64`, and `linux/arm64` binaries.

## [0.1.1] - 2026-12-07

### Added
- MIT `LICENSE` and `CHANGELOG.md`.
- Built-in `gouri skill install` and `gouri skill print` commands embedding the `tauri-to-gouri` migration skill directly in the CLI binary.
- Real `WKWebView` end-to-end regression suite (`pkg/runtime/darwin/e2etest`) covering 100-way IPC concurrency, `NaN`/Unicode/`null` edge cases, 4 MiB `gouri://` binary streaming, HTTP `206` Range media playback, path traversal blocking, multi-window `EmitTo`, and built-in plugins.
- Built-in `plugin:fs` (`mkdir`, `remove`, `readDir`), `plugin:path`, and `plugin:window` commands.

### Changed
- `gouri migrate ./your-tauri-app` now defaults to `package main` in `gouri-backend/` with a bootable `main.go` and clear skill guidance.
- Refined `README.md` around Gouri's standalone Pure Go desktop runtime identity.

### Fixed
- `gouri init` now wires local file roots, window controller, default macOS menu bar, and repo paths cleanly outside the repo tree.
- `gouri build` now handles clean freshly initialized modules without an existing `go.sum`.
- Fixed callback ID collisions in `@gouri-apps/tauri-compat/core.js` and `undefined`-vs-`null` IPC normalization.

## [0.1.0] - 2026-12-07

### Added
- Initial public release of Gouri: Pure Go (`CGO_ENABLED=0`, `ebitengine/purego`) macOS `AppKit` + `WKWebView` desktop runtime.
- `gouri://` custom scheme protocol with RFC 7233 HTTP `206 Partial Content` Range streaming, `HEAD`, CORS, and `ArrayBuffer` binary fast-path.
- `gouri init`, `gouri dev --smoke-test`, `gouri build` (`.app` bundling with `.icns` and symlink-preserving `Contents/Frameworks/*.dylib`), and `gouri migrate`.
- `@gouri-apps/api` and `@gouri-apps/tauri-compat` zero-rewrite frontend shims.
