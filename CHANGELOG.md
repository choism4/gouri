# Changelog

All notable changes to Gouri are documented in this file.

## [Unreleased]

### Fixed
- **macOS: in-page drag crashed the app (`pkg/runtime/darwin`).** `GouriWKWebView` drag-and-drop overrides forwarded non-file drags (e.g. HTML5 drag of a kanban card) with `purego/objc.SendSuper`, which derives the superclass from the receiver's dynamic class. Cocoa isa-swizzles live web views into runtime subclasses, so the lookup re-entered the override and recursed until the stack overflowed (`SIGSEGV`). Overrides now call `objc_msgSendSuper` with the defining class's superclass (`WKWebView`) through the new `objc.SendSuperUintptrWithID` / `objc.SendSuperBoolWithID` helpers, covered by a dynamic-subclass regression test.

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
