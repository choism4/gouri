# <img src="docs/assets/logo.png" alt="Gouri Logo" width="56" height="56" align="middle" />&nbsp; Gouri

**English** · [한국어](README.ko.md) · [日本語](README.ja.md) · [简体中文](README.zh-CN.md) · [Website](https://choism4.github.io/gouri/)

[![Release](https://img.shields.io/github/v/release/choism4/gouri?style=flat-square&color=10b981)](https://github.com/choism4/gouri/releases) [![v0.13.2](https://img.shields.io/badge/version-v0.13.2-0284C7?style=flat-square)](https://github.com/choism4/gouri/releases) [![Go Reference](https://pkg.go.dev/badge/github.com/choism4/gouri.svg)](https://pkg.go.dev/github.com/choism4/gouri) [![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square)](LICENSE) [![CGO_ENABLED=0](https://img.shields.io/badge/CGO__ENABLED-0-10b981?style=flat-square)](CONTRIBUTING.md) [![Platforms](https://img.shields.io/badge/OS-macOS%20%7C%20Windows%20%7C%20Linux-zinc?style=flat-square)](#architecture) [![GitHub Stars](https://img.shields.io/github/stars/choism4/gouri?style=flat-square)](https://github.com/choism4/gouri/stargazers) [![Live Site](https://img.shields.io/badge/Site-choism4.github.io%2Fgouri-10b981?style=flat-square)](https://choism4.github.io/gouri/)

> Zero cgo applies to desktop. The [mobile experiment](mobile/README.md) uses a mobile-only cgo bridge.

**Standalone Pure Go desktop runtime — 100× lighter builds than Rust Tauri.** Ship native desktop apps in pure Go, not `target/`: instant compile loops, one shared `GOCACHE` across parallel worktrees, zero Cgo, raw `gouri://` binary streaming, and agent-native `--smoke-test` verification. Try the interactive [Worktree Cache & Build Calculator](https://choism4.github.io/gouri/).

![Gouri — Ship desktop apps, not target/.](docs/assets/hero.png)

Gouri calls native OS WebViews directly from Go with `CGO_ENABLED=0`: macOS `AppKit`/`WKWebView` via [`ebitengine/purego`](https://github.com/ebitengine/purego), Windows `Win32`/`WebView2` via pure-Go `syscall` COM vtables, and Linux `GTK3`/`WebKitGTK` (`4.1`) via `purego`. It pulls in two external core Go modules and needs no Rust, Xcode, MSVC, MinGW, or gcc compiler at build time. On GitHub Actions `macos-15` (Apple M1 VM, 3 cores, 7 GiB RAM, run `52966929181`, starter pair `examples/smoke-app` vs `tauri-starter`, clean `CARGO_HOME`, `2026-12-31`), warm 1-line incremental rebuilds take `1.31 s` on Gouri vs `37.52 s` on Tauri (release).

> **Status (`v0.13.2` — 3-OS Capability Isolation, WebView Hooks & Tauri v2 compatibility):** The window code is new in `v0.6.0`. It is verified with real windows on GitHub-hosted **macOS** (`arm64` and `amd64`, `WKWebView`), **Windows** (`amd64`, `WebView2`) and **Linux** (`amd64`, `WebKitGTK 4.1`) machines and on an Ubuntu `arm64` machine. The earlier runs on our own Mac and Windows PC were made with the window code before it. All `CGO_ENABLED=0` pure Go powered by `Go stdlib + ebitengine/purego + golang.org/x/net` (2 external dependencies), with per-window/per-origin IPC capabilities (`DisableIPC` + `IPCPolicy`), 3-OS WebView navigation/download/lifecycle hooks, auto-CSP delivery, and built-in Zero-Cgo Tauri v2 plugins.

---

## Why Gouri?

![Gouri](docs/assets/swarm-replay.gif)

1. **One `GOCACHE`, zero Rust or C toolchain.** Gouri binds macOS `AppKit`/`WKWebView` (`purego`), Windows `Win32`/`WebView2` (pure-Go `syscall` COM vtables), and Linux `GTK3`/`WebKitGTK` (`purego`) with `CGO_ENABLED=0` — no Xcode, MSVC, MinGW, or gcc required at build time. On the two public example apps updated to `v0.13.0` and measured on GitHub Actions `macos-15` (clean `CARGO_HOME`, no wrapper/jobs limit), fourteen real worktrees on OpenPencil use `402.2 MiB` shared `GOCACHE` (`1,019.4 MiB` with all kept binaries) vs `89.66 GiB` (`228.2×` / `90.1×`, run `53041032571`), and twenty real worktrees on NeoHtop use `415.0 MiB` shared `GOCACHE` (`1,280.7 MiB` with all kept binaries) vs `63.77 GiB` (`157.4×` / `51.0×`, run `53011479245`). On the reproducible starter pair, twenty worktrees share one `290.95 MiB` `GOCACHE` vs `16.26 GiB` (`57×`, `0.813 GiB × 20` calculated). On an older, larger private 756-command app, twenty worktrees shared one `185 MB` `GOCACHE` instead of `74 GB` (`400×`, `~3.7 GB × 20` calculated).
2. **Verify a real WebView in under a second.** `gouri dev --smoke-test` compiles the app, boots a real native WebView (`WKWebView`, `WebView2`, or `WebKitGTK`), runs JSON IPC, `gouri://` binary + HTTP 206 Range, and plugin checks, emits structured JSON (`"smoke.pass"`), and exits `0` (older `v0.1.0-bootstrap`, `2026-12-06`: **0.631 s** on macOS, pending CI re-measurement; **0.80 s** on Windows).
3. **Raw binary streaming over `gouri://`.** `pkg/ipc.BinaryRegistry` streams `[]byte` payloads through native custom scheme handlers (`WKURLSchemeHandler`, `WebView2` `WebResourceRequested`, `WebKitGTK` URI scheme) straight into an `ArrayBuffer` with RFC 7233 HTTP 206 Range support and no JSON or base64 overhead. A 1 MiB WebView fetch hits the **1.00 ms** `performance.now()` timer floor on macOS; in-process `pkg/protocol` routing handles 4 MiB in **6.917 µs**.
4. **Migrating from Tauri?** `gouri migrate` reads the existing configuration, capabilities and Rust command signatures. It generates `gouri.conf.json`, Go bindings and a `package main` backend. Keep the original frontend and port the command bodies to Go.

![Gouri Build and Agent Verification Speed](docs/benchmarks/build_speed.svg)

![Gouri Artifact Footprint, Memory, and Binary Protocol](docs/benchmarks/binary_size_and_loop.svg)

---

## Public verifiable migrations (clone & verify)

> **Public MIT showcases:** [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri) (`10.4k★`) and [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri) (`9.6k★`) now use Gouri **`v0.13.0`** and were re-measured on GitHub Actions **`macos-15`** (Apple M1 VM, 3 cores, 7 GiB RAM, clean `CARGO_HOME`, no wrapper/jobs limit; OpenPencil: `14` real worktrees, run `53041032571`; NeoHtop: `20` real worktrees, run `53011479245`). [`choism4/cc-switch-gouri`](https://github.com/choism4/cc-switch-gouri) (`160k★`) and [`choism4/apiark-gouri`](https://github.com/choism4/apiark-gouri) (`1.3k★`) keep their **`v0.4.0`** figures from Apple M4 Pro (12-core; those two repositories still use `v0.5.0`, and their 20-worktree Rust figure is one measured `target/` times 20, calculated). Cache and build figures are specific to each app and are not expected to match the 756-command app or each other.

### CC Switch (`farion1231/cc-switch`, 160k★ MIT — Claude Code / Codex / OpenCode Desktop App)

> **Architecture note, up front:** CC Switch is the one showcase that is not 100% Pure Go end-to-end. The desktop shell (WebView, window, tray, menu, autostart, deep-link, updater, log) is Pure Go with `CGO_ENABLED=0`; the domain logic runs as a zero-Tauri C-ABI `cdylib` loaded via `purego.Dlopen`, built once (81.0 s). The other three showcases are 100% Pure Go. We keep this hybrid visible because it is exactly the migration path real apps with deep native domain code will take — and the dev-loop numbers below are for the Go shell you iterate on every day.

We migrated [`farion1231/cc-switch`](https://github.com/farion1231/cc-switch) (`433k` LOC Rust, `373` Tauri commands) onto Gouri in [`choism4/cc-switch-gouri`](https://github.com/choism4/cc-switch-gouri) (upgraded to `v0.4.0`) using Gouri's **Rung 2 hybrid architecture** (100% Pure Go `CGO_ENABLED=0` desktop shell for `WKWebView`/`window`/`webview.setZoom`/`tray`/`menu`/`autostart`/`deep-link`/`updater`/`log` + a Zero-Tauri/Zero-WRY/Zero-TAO/Zero-WebKit C-ABI domain `cdylib` loaded via `purego.Dlopen`) with **0 lines changed in `src/` or `src-tauri/`** and **373/373 commands ported** (3-OS `CGO_ENABLED=0` compilation and per-window capability boundaries verified on `v0.4.0`):

![CC Switch running live on macOS WKWebView with Gouri](docs/assets/cc-switch-gouri-live.png)

| Metric (Apple M4 Pro, unthrottled 12-core) | Rust Tauri v2 (`src-tauri/`) | Gouri Go Shell (`CGO_ENABLED=0`) | Delta |
| --- | ---: | ---: | --- |
| Clean release build (Go shell; one-time Zero-Tauri `cdylib`: `81.0 s`) | `175.97 s` | **`3.55 s`** | **`49.6×` faster** |
| Clean debug build | `96.53 s` | **`3.74 s`** | **`25.8×` faster** |
| 1-line incremental rebuild (median of 3) | `20.59 s` | **`0.445 s`** | **`46.3×` faster** |
| 20-worktree cache (`20 × target/` vs shared `GOCACHE`) | `95.1 GiB` | **`137.5 MiB`** | **`708×` less disk** |
| Combined release artifact (`49 MB` vs `17 MB` Go + `27 MB` `cdylib`) | `49 MB` | **`44 MB`** | `-5 MB` combined |
| Command & UI parity | `373` commands | **`373/373` ported · `0` `src/` edits** | Zero UI rewrite |

*Note: the Rust times above come from a computer with a Cargo limit of two jobs that may have applied, and are not confirmed.*

### OpenPencil (`open-pencil/open-pencil`, 10.4k★ MIT open-source Figma alternative)

We migrated [`open-pencil/open-pencil`](https://github.com/open-pencil/open-pencil) (57 macOS Tauri commands, Vue + CanvasKit WebGL/WASM design editor) to 100% Pure Go (`CGO_ENABLED=0`) in [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri) (now using `v0.13.0`) with **0 lines changed in `src/`** and **57/57 commands ported** (including native menus via `pkg/plugin/menu`, Minisign updater via `pkg/plugin/updater`, 522 macOS system fonts, `.fig` zstd compression, and binary IPC channels):

![OpenPencil running live on macOS WKWebView with Pure Go Gouri](docs/assets/open-pencil-gouri-live.png)

| Metric (`macos-15` CI, Gouri `v0.13.0`, run `53041032571`) | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | Delta |
| --- | ---: | ---: | --- |
| Clean release build (stripped, `macos-15` CI) | `525.77 s` | **`34.12 s`** | **`15.4×` faster** |
| Clean debug build (`macos-15` CI) | `232.23 s` | **`34.98 s`** | **`6.6×` faster** |
| 1-line incremental rebuild (median of 3, `macos-15` CI) | `7.71 s` | **`2.62 s`** | **`2.9×` faster** |
| 14-worktree cache, debug + release (measured on `macos-15` CI) | `89.66 GiB` | **`402.2 MiB`** (`1,019.4 MiB` w/ bins) | **`228.2×` / `90.1×` less disk** |
| Stripped release binary (`macos-15` CI) | `12.66 MiB` | `18.12 MiB` | **`1.43×` larger** |
| Command & UI parity | `57` commands | **`57/57` ported · `0` `src/` edits** | Zero UI rewrite |

*Measured on GitHub Actions `macos-15` ([run `53041032571`](https://github.com/choism4/gouri/actions/runs/53041032571), Apple M1 VM, 3 cores, 7 GiB RAM, clean `CARGO_HOME`, `rustc 1.98.1`, `go1.26.12`, no wrapper/jobs limit). Setup `b` reached `14` real worktrees within the 350-minute job timeout (`113.57 GiB` still free); `a` (`446.1 MiB` cache / `1,327.8 MiB` w/ bins) and shared `CARGO_TARGET_DIR` (`9.68 GiB`) completed `20`. Stripped release binary grew past Rust's `12.66 MiB` after the `v0.6.0` window-runtime rewrite.*

### NeoHtop (`Abdenasser/neohtop`, 9.6k★ MIT Tauri v2 app)

We migrated [`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop) (18 Tauri commands, SvelteKit + real-time CPU/Memory/GPU/Process telemetry) to 100% Pure Go (`CGO_ENABLED=0`) in [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri) (now using `v0.13.0`) with **0 lines changed in `src/`** and **18/18 commands ported** (including Mach/libproc telemetry, IOKit Apple Silicon GPU stats, `NSWorkspace` native app icons, and `NSStatusBar` tray companion):

![NeoHtop running live on macOS WKWebView with Pure Go Gouri](docs/assets/neohtop-gouri-live.png)

| Metric (`macos-15` CI, Gouri `v0.13.0`, run `53011479245`) | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | Delta |
| --- | ---: | ---: | --- |
| Clean release build (stripped, `macos-15` CI) | `255.71 s` | **`24.79 s`** | **`10.3×` faster** |
| Clean debug build (`macos-15` CI) | `152.88 s` | **`24.35 s`** | **`6.3×` faster** |
| 1-line incremental rebuild (median of 3, `macos-15` CI) | `13.59 s` | **`1.79 s`** | **`7.6×` faster** |
| 20-worktree cache, debug + release (measured on `macos-15` CI) | `63.77 GiB` | **`415.0 MiB`** (`1,280.7 MiB` w/ bins) | **`157.4×` / `51.0×` less disk** |
| Stripped release binary (w/ embedded frontend, `macos-15` CI) | `5.69 MiB` | `18.03 MiB` | **`3.17×` larger** |
| Command & UI parity | `18` commands | **`18/18` ported · `0` `src/` edits** | Zero UI rewrite |

*Measured on GitHub Actions `macos-15` ([run `53011479245`](https://github.com/choism4/gouri/actions/runs/53011479245), Apple M1 VM, 3 cores, 7 GiB RAM, clean `CARGO_HOME`, `rustc 1.101.0`, `go1.26.12`, no wrapper/jobs limit); all 20 worktrees completed on `a`, `b`, and shared `CARGO_TARGET_DIR` (`3.20 GiB`, `7.9×` `a1` / `2.6×` `a2`). Stripped release binary is larger than Rust's `5.69 MiB` (`lto=fat`) after the `v0.6.0` window-runtime rewrite.*

### ApiArk (`berbicanes/apiark`, 1.3k★ MIT Tauri v2 app)

We also migrated [`berbicanes/apiark`](https://github.com/berbicanes/apiark) (117 Tauri commands, 16,745 LOC Rust, React 19 + Monaco Editor) to 100% Pure Go (`CGO_ENABLED=0`) in [`choism4/apiark-gouri`](https://github.com/choism4/apiark-gouri) (upgraded to `v0.4.0`, 3-OS `CGO_ENABLED=0` compilation and per-window capability boundaries verified) with **0 lines changed in `apps/desktop/src/`** and **117/117 commands ported**:

![ApiArk running on Pure Go Gouri WKWebView](docs/assets/apiark-gouri-live.png)

| Metric (Apple M4 Pro, unthrottled 12-core) | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | Delta |
| --- | ---: | ---: | --- |
| Clean release build (stripped) | `173.88 s` | **`10.07 s`** | **`17.3×` faster** |
| Clean debug build | `48.02 s` | **`9.79 s`** | **`4.9×` faster** |
| 1-line incremental rebuild | `4.57 s` | **`1.30 s`** | **`3.5×` faster** |
| 20-worktree cache (`20 × target/` vs shared `GOCACHE`) | `96–148 GiB` | **`218 MiB`** | **`451–695×` less disk** |
| Command & UI parity | `117` commands | **`117/117` ported · `0` `apps/desktop/src/` edits** | Zero UI rewrite |

*Note: the Rust times above come from a computer with a Cargo limit of two jobs that may have applied, and are not confirmed.*

> **Showcase versions:** OpenPencil (`10.4k★`) and NeoHtop (`9.6k★`) now use Gouri `v0.13.0` (measured on GitHub Actions `macos-15`, Apple M1 VM, 3 cores, 7 GiB RAM). CC Switch (`160k★`) and ApiArk (`1.3k★`) keep their `v0.4.0` figures from Apple M4 Pro (12-core; repositories use `v0.5.0`).

---

## How Gouri compares to Wails v2, Rust Tauri v2, and Electron

| Dimension | Gouri (Pure Go) | Wails v2 (Go + Cgo) | Rust Tauri v2 | Electron |
| --- | --- | --- | --- | --- |
| **Cgo / native compiler required** | **No** (`CGO_ENABLED=0` — no Xcode/MSVC/MinGW/gcc) | Yes (Cgo + Xcode / gcc / MinGW) | Yes (Rust + Cargo + C linker) | No (Node + Chromium) |
| **Build cache (20 worktrees, starter pair, `2026-12-31`)** | **`290.95 MiB`** shared `GOCACHE` | Shared Go + Cgo cache (reference) | `16.26 GiB` (`0.813 GiB × 20`, calculated) | Per-worktree `node_modules` |
| **Clean build (starter pair, release, `macos-15` CI)** | **`27.20 s`** | `5–15 s` (reference) | **`154.26 s`** | `10–45 s` (reference) |
| **One-line rebuild (release, `macos-15` CI)** | **`1.31 s`** | `1–4 s` (reference) | **`37.52 s`** (`incremental=false`) | `0.5–3 s` (reference) |
| **Runtime core** | **`Go stdlib + ebitengine/purego + golang.org/x/net`** (`2` external deps, 3-OS Zero-Cgo) | Go + Cgo native OS bindings | Rust `wry` / `tao` runtime | Chromium + Node.js runtime |
| **Starter bundle / binary size (macOS)** | `20.57 MiB` stripped `.app` | `8–15 MiB` (reference) | **`11.06 MiB`** stripped binary (smaller) | `120–200+ MiB` (reference) |
| **Built-in agent `--smoke-test`** | **Yes** (`0.63 s` macOS `v0.1.0-bootstrap`, `2026-12-06` · `0.80 s` Win · `xvfb-run` Linux) | No (external WebDriver) | No (`tauri-driver` / WebDriver) | No (Playwright / external) |
| **Tauri v2 frontend compatibility** | **Yes** (`@tauri-apps/api` + official plugin shim, 0 `src/` edits) | No (Wails JS runtime) | Native (`@tauri-apps/api`) | No (Electron preload/IPC) |
| **Desktop & plugin parity (since `v0.4.0`; current `v0.13.2`)** | **Desktop features** (per-window/origin `IPCPolicy` + `DisableIPC`, auto-CSP, 3-OS `OnNavigation`/`UserAgent`/`OnPageLoad`/`OnDownload`, cross-window `event.emit()`, `opener`, `tray`, `menu` checkmarks, `vibrancy`, `shortcuts`, `autostart`, `window-state`, `deep-link`, `updater`, `fs` watch, `sql`, `os`, real 3-OS `clipboard`/`shell`/`notification`, `single-instance`, `ipc.Channel`, Hardened Runtime/notarize/DMG) | Core desktop + menus/dialogs | Full official + community plugins | Full desktop + Node ecosystem |
| **Cross-platform runtime (since `v0.4.0`; current `v0.13.2`)** | **macOS, Windows, Linux** (all 3 verified with real windows in CI, `CGO_ENABLED=0`) | Mature (macOS, Windows, Linux) | Mature (macOS, Windows, Linux, iOS, Android) | Mature (macOS, Windows, Linux) |

> **Honest tradeoff:** Rust Tauri v2 and Wails v2 have years of production battle-testing, larger third-party plugin ecosystems, and (for Tauri v2) iOS/Android mobile support. Gouri `v0.13.2` (desktop parity since `v0.4.0`) ships CI-verified `CGO_ENABLED=0` backends on macOS (`WKWebView`), Windows (`WebView2`), and Linux (`WebKitGTK 4.1`) with per-window/per-origin IPC capabilities, 3-OS WebView hooks, built-in Tauri v2 desktop plugins, and zero C/C++ build toolchains. Choose Gouri when you want zero-Cgo builds, sub-second compile/verify loops, one shared `GOCACHE` across parallel agent worktrees, or a drop-in Pure Go migration path from Tauri v2.

### What's new & Tauri v2 compatibility (since `v0.4.0`; current release `v0.13.2`, all `CGO_ENABLED=0`)

Every built-in desktop primitive compiles with `CGO_ENABLED=0` and ships matching `@gouri-apps/tauri-compat` JS/TS bindings (`0` lines changed in migrated `src/`):

- **Tauri migration in `v0.13.2`** keeps the original frontend and links to the source settings by default. It preserves supported startup, window, tray and plugin behavior when you port command bodies to Go. See the [compatibility guide](docs/tauri-compatibility.md) for limits.
- **Installers in `v0.8.0`** — `gouri build` supports RPM, uses Tauri’s NSIS and WiX templates, and bundles GTK 3 and WebKitGTK in AppImage.
- **27 official Tauri plugins in the development branch, translated from their Rust code:** autostart, biometric, cli, clipboard-manager, deep-link, dialog, fs, geolocation, global-shortcut, haptics, http, localhost, log, notification, opener, os, persisted-scope, positioner, process, shell, single-instance, sql, store, updater, upload, websocket, window-state. Pages keep the original `@tauri-apps/plugin-*` packages; the application adds each plugin with `gourirt.WithTauriPlugins`, and `gouri migrate` writes that line. Biometric authentication uses LocalAuthentication on macOS. Geolocation and haptics reproduce Tauri’s desktop defaults without accessing sensors or vibrating. Stronghold remains unsupported. The development branch adds optional MySQL and PostgreSQL drivers alongside SQLite. See [`docs/tauri-compatibility.md`](docs/tauri-compatibility.md).
- **Per-Window & Per-Origin IPC Capabilities (`DisableIPC` + `IPCPolicy`) & Auto-CSP:** Isolate external or untrusted windows via `WindowOptions.DisableIPC` and fail-closed `IPCPolicy` (`DisableIPCWindows`, `CapabilityRule` matching `Windows`, `AllowedOrigins`, `AllowedCommands`, `DeniedCommands`, `DefaultDeny`) enforced at both WebView bridge injection and `Router` dispatch, plus automatic `Content-Security-Policy` header delivery from `app.security.csp` on `gouri://` assets.
- **3-OS WebView Hooks & Synchronous Close Guard:** Uniform `OnNavigation`, `UserAgent` (per-app & per-window), `OnPageLoad` (`started`/`finished`/`failed`), and `OnDownload` (interception + custom `DestinationPath` + completion callbacks) across `WKWebView`, `WebView2`, and `WebKitGTK`; synchronous `onCloseRequested` `preventDefault()` wired to `OnWindowCloseRequested`; and cross-window `event.emit()` / `emitTo()` broadcast over `plugin:event|*`.
- **Declarative `WindowOptions`, Vibrancy & Menu Checkmarks:** Full declarative `WindowOptions` (`Vibrancy`, `TrafficLightPosition`, `Decorations`, `Shadow`, `Maximizable`, `Minimizable`, `Center`, `Theme`, `AlwaysOnTop`, `SkipTaskbar`, `TitleBarStyle`, `HiddenTitle`, `Transparent`, `UserAgent`, `DisableIPC`), `MenuItem.Checked` / `Enabled` state, `OnExitRequested` / `OnOpenURLs` / `OnReopen`, native `tauri://drag-drop`, and `plugin:window|*` controls.
- **Real 3-OS Desktop Plugins (`@tauri-apps/plugin-opener`, Clipboard, Shell, Notification):** Built-in Zero-Cgo `@tauri-apps/plugin-opener` (`openUrl`, `openPath`, `revealItemInDir` with scheme validation), real 3-OS `clipboard` (`NSPasteboard`, Win32 `user32.dll` Unicode clipboard, Linux Wayland `wl-copy`/`wl-paste` & X11 `xclip`/`xsel`), `shell` (`open`, `ShellExecuteW`, `xdg-open`), and `notification` (macOS native, Windows PowerShell Toast, Linux `notify-send` / `org.freedesktop.Notifications` via `gdbus`), alongside `tray`, `menu`, `global-shortcut`, `autostart`, `window-state`, `deep-link`, `os`, `log`, and `single-instance`.
- **Storage, Watching, Streaming & Auto-Update:** Typed `ipc.Channel<T>` streaming, raw `gouri://` binary + RFC 7233 HTTP 206 Range streaming, scoped `plugin:fs` with recursive/debounced/immediate file watching (`watch`, `watchImmediate`, `unwatch`), Zero-Cgo `plugin:sql` over `database/sql`, Minisign Ed25519 `plugin:updater`, `gouri build` installers from `bundle.targets` (`.dmg`, pure-Go `.deb` and `.rpm`, `.AppImage`, NSIS `-setup.exe`, WiX `.msi`, each installed and removed in CI on its OS), updater artifacts (`bundle.createUpdaterArtifacts`: the signed `.app.tar.gz` or installer, `.sig` and `latest.json`, verified in CI against tauri-plugin-updater's own code) with `gouri signer` keys interchangeable with `tauri signer`, and macOS Hardened Runtime signing, notarization, and DMG packaging.
  - **Updater signatures are mandatory.** Like `tauri-plugin-updater`, `pkg/plugin/updater` refuses to download an update unless a Minisign public key is configured (`plugins.updater.pubkey` or `updater.WithPublicKey`). `updater.WithoutSignatureVerification()` is an explicitly **unsafe** opt-in for embedders whose installer verifies authenticity itself; anyone controlling the update endpoint can otherwise ship arbitrary code, and the updater logs a warning at startup when it is set.

---

## 30-second quickstart

Requires Go 1.25+ on macOS, Windows, or Linux. No Xcode, MSVC, MinGW, or gcc compiler required at build time (Linux runtime loads system `libgtk-3` and `libwebkit2gtk-4.1` dynamically at run time; Windows loads Microsoft Edge WebView2 dynamically).

### 1. Install `gouri`

```sh
# Homebrew (macOS)
brew install choism4/tap/gouri

# One-line installer (macOS arm64, Linux amd64/arm64 prebuilt binaries + go install fallback)
curl -fsSL https://raw.githubusercontent.com/choism4/gouri/main/scripts/install.sh | sh

# Or install directly with Go on macOS, Windows, or Linux (Zero-Cgo)
CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@v0.13.2
```

Or run directly from a local clone:

```sh
git clone https://github.com/choism4/gouri
cd gouri
```

### 2. Create, verify, and package an app

```sh
# Scaffold a standalone pure-Go desktop app
gouri init my-app

# Build + boot a real native WebView + run IPC smoke checks (< 1 s warm)
gouri dev --dir ./my-app --smoke-test

# Launch a live window with watch-mode rebuilds
gouri dev --dir ./my-app

# Package a stripped native bundle (macOS .app, Windows GUI .exe with icon/version/manifest, Linux ELF + .desktop)
gouri build --dir ./my-app
```

On Linux containers and CI runners without a desktop session, run `--smoke-test` under `dbus-run-session -- xvfb-run -a`.

### 3. Coming from Rust Tauri?

```sh
# Generate gouri-backend/ (main.go, go.mod, gouri.conf.json, backend_migrated.go) and optional .gouri/tauri-compat/
gouri migrate ./your-tauri-app

# Install the built-in coding-agent skill for full autonomous migration
gouri skill install
# Then run in your coding agent: /tauri-to-gouri ./your-tauri-app
```

`gouri migrate` reads `tauri.conf.json`, `tauri.conf.json5` or `Tauri.toml` together with desktop, iOS and Android overlays. It reports unrecognized configuration keys. `gouri dev` and `gouri build` run the migrated `beforeDevCommand`/`beforeBuildCommand` (waiting for `devUrl` like `tauri dev`) and accept `--config <json|file>` merge patches.

When the generated Tauri 2 backend lives in the original project, `gouri dev` and `gouri build` read the original settings and permissions on each build. Keep `gouri-backend/gouri.tauri.json` with the backend. You can edit the original config without regenerating any Go files. A plain `go build` uses the copies from migration. [How changes and conflicts are handled](docs/tauri-compatibility.md#linked-projects).

`build.runner` accepts a command name or an object with `cmd`, `cwd` and `args`. `--runner` (`-r`) replaces the configured runner for one invocation. For a migrated application, relative runner paths resolve from the original Tauri project and its chosen working directory. Review runner commands and build hooks before building a project.

Gouri builds with Go by default. For a custom desktop runner, Gouri passes Tauri's `build` or `run` arguments and provides a temporary `cargo` command through `CARGO` and `PATH` in the runner process. Delegated `cargo build` compiles the Go backend. Delegated `cargo run` launches the compiled development binary with the wrapper's environment and arguments after `--`. The adapter handles these two actions only. Wrappers that call Cargo by absolute path, require Cargo metadata or change Rust compiler flags need a Go-specific implementation.

With an HTTP(S) URL in `build.frontendDist`, the release loads the page from that URL. As in Tauri, its origin is an application origin for local capabilities. Use an origin you control. The development server is selected independently by `build.devUrl`.

`gouri dev` watches paths from `build.additionalWatchFolders`, including changes to data files. To replace that list, repeat `--additional-watch-folders <path>`. Relative paths resolve from the backend directory. Use `--no-watch` to run once.

Keep `@tauri-apps/api` imports and the original npm packages for translated plugins. The generated `main.go` registers those plugins on the native bridge. `--no-compat` skips extraction of the optional JavaScript shim. Port command bodies in `gouri-backend/backend_migrated.go`. On `v0.13.2`, run `npm run build` before `gouri dev --dir ./gouri-backend --smoke-test` (plain HTML apps with `withGlobalTauri` skip this). On Windows, `v0.13.2` needs NSIS 3 (and WiX 3 for `.msi`) when `bundle.targets` includes installers, or pass `--no-bundle` to `gouri build --dir ./gouri-backend` for the `.exe` alone.

### 4. Verification gates (repo checkout)

```sh
# Gate 1: Zero-Cgo check + interfaces.sha256 lock + go vet + go test ./...
bash scripts/gate1.sh

# Gate 2: Build ./examples/smoke-app + headless WKWebView --smoke-test
bash scripts/gate2.sh

# Gate 3: Live window --hold 3s + System Events + screencapture verification
bash scripts/gate3.sh
```

---

## Benchmarks and honest tradeoffs

### 1. Real 756-command desktop app (private, older measurement)

Measured earlier on Apple M4 Pro comparing the same 756-command desktop app on Rust Tauri v2 vs Pure Go Gouri (Go 1.26, `CGO_ENABLED=0`). Not publicly reproducible and not re-measured on `46f8d8838`.

| Metric | Rust Tauri v2 | Gouri (Pure Go) | Difference |
| --- | --- | --- | --- |
| Build cache (20 worktrees) | `74 GB` (`~3.7 GB × 20`, calculated) | **`185 MB`** shared `GOCACHE` | **`400×` smaller** |
| Clean build | `147–572 s` (`opt-level 0/1`) | **`4.60 s`** (3-run median) | **`32–124×` faster** |
| Dev reload (1-line edit) | `44–53 s` (incremental) | **`1.44 s`** (3-run median) | **`31–37×` faster** |

### 2. Starter pair (`examples/smoke-app` vs `benchmarks/repro/tauri-starter`)

Measured side by side on Apple M4 Pro (12 cores, 24 GiB RAM, macOS 27.0.1 `arm64`, `go1.26.0`, `rustc 1.98.1`, `cargo 1.98.1`) on `2026-12-31` at Gouri commit **`46f8d8838`** (`v0.13.0-14-g46f8d8838`) vs Tauri **`2.12.7`** (`tauri-plugin-fs =2.7.1`, `release`: `opt-level=3`, `strip=true`, `debug=false`, `incremental=false`, `lto=false`, `codegen-units=16`). Raw runs: [`docs/benchmarks/results.json`](docs/benchmarks/results.json); protocol & load notes: [`docs/benchmarks/methodology.md`](docs/benchmarks/methodology.md).

| Metric | Gouri | Tauri | Notes |
| --- | ---: | ---: | --- |
| Clean build (`macos-15` CI, run `52966929181`) | **27.20 s** | **154.26 s** | `5.7×` faster (5 alternating runs, clean `CARGO_HOME`) |
| 1-line incremental rebuild (warm, `macos-15` CI) | **1.31 s** | **37.52 s** | `28.7×` faster (5 alternating runs) |
| Stripped binary | 20.69 MiB (`21,691,954 B`) | **11.06 MiB** (`11,595,984 B`) | **Gouri is 1.87× larger** |
| `.app` bundle (`gouri build`) | 20.57 MiB (`21,568,964 B`) | — (+~18 KiB plist/icon) | **Gouri is 1.86× larger (+9.51 MiB)** |
| Host + WebKit memory & start-up | See below (`benchmarks/repro/gouri-starter`) | See below (`benchmarks/repro/tauri-starter`) | Measured in CI (`2026-12-31`, run `52911817012`) |

#### Memory & start-up (`benchmarks/repro/gouri-starter` vs `benchmarks/repro/tauri-starter`, CI run `52911817012`)

Measured on `2026-12-31` in [GitHub Actions `macos-15`](https://github.com/choism4/gouri/actions/runs/52911817012) (Apple M1 virtual machine, 3 cores, 7 GiB RAM, 10 valid runs per side in alternating order, same page, ready when the first ping reaches the backend, memory read 3 s later) at Gouri **`14bc389`** (`v0.13.0` plus 26 later commits) vs Tauri **`2.12.7`**. **Memory footprint** is what Activity Monitor shows and is used as the main number. **Tauri uses less memory.**

| Metric — median (min to max) | Gouri (`gouri-starter`) | Tauri (`tauri-starter`) | Difference |
| --- | ---: | ---: | --- |
| Memory footprint, app + WebKit | 65.98 MiB (65.02 to 67.06) | **55.0 MiB** (54.09 to 55.06) | **Gouri 1.20× more** |
| Memory footprint, app process only | 26.5 MiB (26 to 27) | **17.0 MiB** (17 to 17) | **Gouri 1.56× more** |
| RSS, app + WebKit | 158.58 MiB (149.05 to 159.36) | **136.75 MiB** (131.75 to 141.78) | **Gouri 1.16× more** |
| Start-up to first ping | 1.39 s (1.27 to 1.48) | **1.29 s** (1.23 to 1.37) | Position medians below |

Start-up has two groups on both sides (starting right after itself is ~0.12 s faster than starting after the other app, so medians fall between groups). Compared in the same position (`order_in_round`), Gouri is `1.28 s` vs `1.23 s` (`+0.045 s`) in position 1 and `1.40 s` vs `1.35 s` (`+0.046 s`) in position 2: **about the same, Gouri slightly slower on this machine**. These absolute times belong to a small virtual machine; do not compare them with times from another computer. (The build and `20.57 MiB` size table above used `examples/smoke-app`.)

#### Worktree build cache (starter pair, release)

| Worktrees | Gouri shared `GOCACHE` (measured) | Tauri per-worktree `target/` | Ratio | Tauri shared `CARGO_TARGET_DIR` |
| ---: | ---: | ---: | ---: | ---: |
| 1 | **282.35 MiB** | `0.813 GiB` (`832.40 MiB`) | `2.9×` | `0.813 GiB` (`832.36 MiB`) |
| 3 | — | `2.439 GiB` (measured) | — | **`0.813 GiB`** (`65.05 s` wall) |
| 5 | **284.16 MiB** | `4.06 GiB` *(calculated `5×`)* | `14.6×` | — |
| 20 | **290.95 MiB** | `16.26 GiB` *(calculated `20×`)* | **`57×`** | — (`2.9×` if shared) |

Gouri really built all 20 git worktrees (`+8.61 MiB` total growth from wt-2..20; concurrent `parallel=20` wall `127.83 s`). Tauri really built 3 git worktrees; 5 and 20 are calculated. Sharing `CARGO_TARGET_DIR` saves `~15.4 GiB` at 20 worktrees, but Cargo's lock serializes concurrent builds (`65.05 s` wall for 3 concurrent worktrees vs `37.86 s` for 1 cold build).

### 3. Older starter measurements (`v0.1.0-bootstrap`, `2026-12-06`, not re-measured)

`--smoke-test` `0.631 s` (macOS), `gate1` `0.329 s`, 1 MiB `gouri://` fetch `1.00 ms`, 4 MiB router `6.917 µs`, cross-compile `linux/amd64` `93.8 ms` / `windows/amd64` `96.8 ms`, stripped binary `7.50 MiB`. (Older single-process RSS is kept only in `docs/benchmarks/results.json` history.)

### Reproduce locally

```sh
git clone https://github.com/choism4/gouri && cd gouri
bash benchmarks/repro/bench.sh

# Side-by-side starter pair and worktree cache
python3 benchmarks/repro/compare-pair.py --name starter --work-dir /path/to/scratch \
  --out-json results/starter.json --runs 3 --gouri-dir . --gouri-pkg ./examples/smoke-app \
  --gouri-edit examples/smoke-app/main.go --tauri-dir benchmarks/repro/tauri-starter \
  --tauri-edit src/main.rs --tauri-bin tauri-starter
WORKTREES=20 TARGET=./examples/smoke-app bash benchmarks/repro/worktree-cache.sh
APP_DIR=. MANIFEST_REL=benchmarks/repro/tauri-starter/Cargo.toml WORKTREES=3 \
  CARGO_PROFILE=release bash benchmarks/repro/tauri-worktree-cache.sh
```

### Where Rust Tauri v2 and Wails v2 win today

1. **Mobile targets & ecosystem maturity (Tauri v2 / Wails v2).** Tauri v2 supports iOS and Android alongside desktop, and both Tauri v2 and Wails v2 have years of production mileage and broader community plugin ecosystems.
2. **Smaller starter binaries (Tauri).** Tauri's stripped starter binary is **11.06 MiB** vs Gouri's **20.57 MiB** `.app` (**1.86× smaller**). Gouri embeds its runtime, GC, reflection metadata, and the translated window code from `v0.6.0`.
3. **Lower memory usage (Tauri).** Tauri uses less memory in `macos-15` CI ([run `52911817012`](https://github.com/choism4/gouri/actions/runs/52911817012), `2026-12-31`, `v0.13.0` plus 26 later commits, `gouri-starter` vs `tauri-starter`): Activity Monitor memory footprint is **65.98 MiB** vs **55.0 MiB** app + WebKit (**1.20× more**) and **26.5 MiB** vs **17.0 MiB** app process only (**1.56× more**); RSS is **158.58 MiB** vs **136.75 MiB** (**1.16× more**). Start-up is about the same, Gouri slightly slower on this machine.
4. **1-worktree and shared-target disk cache (Tauri).** For 1 worktree — or when Tauri shares `CARGO_TARGET_DIR` — disk is `2.9×`, not `57×` or `100×`.
5. **Zero-GC CPU-bound Rust plugins & tight P99 loops (Tauri).** LLVM without GC pauses typically leads by **2–5×** on heavy numerical, DSP, or codec loops.

---

## Architecture

```text
gouri/
├── cmd/gouri/                    # CLI: init, dev (--smoke-test / watch), build, migrate, skill
├── pkg/
│   ├── core/                     # Locked contracts (interfaces.go + interfaces.sha256) & config
│   ├── runtime/                  # Platform-neutral App factory & main-thread dispatcher
│   │   ├── darwin/               # Pure-Go macOS AppKit & WKWebView runtime (purego)
│   │   ├── windows/              # Pure-Go Windows Win32 & WebView2 runtime (syscall COM vtables)
│   │   └── linux/                # Pure-Go Linux GTK3 & WebKitGTK 4.1 runtime (purego)
│   ├── ipc/                      # Router, IPCPolicy capabilities, BindStruct reflection, Channel<T>, BinaryRegistry, bridge.js, .d.ts gen
│   ├── protocol/                 # gouri:// custom scheme router, auto-CSP delivery, FSAssetProvider, DevProxyProvider
│   ├── plugin/                   # Zero-Cgo plugins: window, event, opener, fs (+watch), sql, dialog, clipboard, shell, path, app, process, os, tray, menu, global-shortcut, autostart, window-state, deep-link, notification, single-instance, updater
│   └── migrate/                  # Tauri v2 config, capability, and Rust command scanner/codegen
├── js/
│   ├── @gouri-apps/api/          # Native Gouri JS/TS IPC, event & binary SDK
│   └── @gouri-apps/tauri-compat/ # Drop-in @tauri-apps/* compatibility shim
├── examples/smoke-app/           # End-to-end pure-Go reference app (macOS, Windows, Linux)
├── skills/                       # Built-in tauri-to-gouri and gouri-maintainer agent skills
└── scripts/                      # gate1.sh, gate2.sh, gate3.sh, install.sh, benchmark/run.sh
```

| Target | Compile (`CGO_ENABLED=0`) | Native runtime (since `v0.4.0`; current `v0.13.2`) |
| --- | --- | --- |
| macOS (`arm64` Apple Silicon) | Verified (`27.20 s` clean / `1.31 s` incr on `macos-15` CI) | **Verified in CI** (`AppKit` + `WKWebView` via `purego`) |
| Windows (`amd64`, `arm64`) | Verified (no MSVC/MinGW required) | **Verified in CI** (`amd64`; `Win32` + `WebView2 158` via pure-Go `syscall` COM; `0.80 s` smoke test) |
| Linux (`amd64`, `arm64`) | Verified (no gcc/`pkg-config` required) | **Real-hardware verified** (`GTK3` + `WebKitGTK 4.1` via `purego`; HTTP 206 Range verified) |

---

## Contributing & Security

See [`CONTRIBUTING.md`](CONTRIBUTING.md), [`SECURITY.md`](SECURITY.md), and the [interactive landing page](https://choism4.github.io/gouri/). [`scripts/gate1.sh`](scripts/gate1.sh) and [`skills/gouri-maintainer/SKILL.md`](skills/gouri-maintainer/SKILL.md) enforce four invariants:

1. **Zero Cgo (`CGO_ENABLED=0`).** No `import "C"` or native C/C++ build dependencies.
2. **Locked core contracts.** [`pkg/core/interfaces.go`](pkg/core/interfaces.go) must match [`pkg/core/interfaces.sha256`](pkg/core/interfaces.sha256).
3. **Keep binary payloads off JSON.** Raw bytes flow over `pkg/ipc.BinaryRegistry` and `gouri://*/binary/*`.
4. **Minimal core plugins.** Built-in plugins stay focused on OS primitives; domain logic belongs in `BindStruct` services or external `plugin.Plugin` packages.

---

## Star History

[![Star History Chart](https://api.star-history.com/svg?repos=choism4/gouri&type=Date)](https://www.star-history.com/#choism4/gouri&Date)

If Gouri saved your disk space or build time, consider giving it a ⭐ on [GitHub](https://github.com/choism4/gouri).
