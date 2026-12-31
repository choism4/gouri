# <img src="docs/assets/logo.png" alt="Gouri Logo" width="56" height="56" align="middle" />&nbsp; Gouri

**English** · [한국어](README.ko.md) · [日本語](README.ja.md) · [简体中文](README.zh-CN.md) · [Website](https://choism4.github.io/gouri/)

[![Release](https://img.shields.io/github/v/release/choism4/gouri?style=flat-square&color=10b981)](https://github.com/choism4/gouri/releases) [![v0.13.0](https://img.shields.io/badge/version-v0.13.0-0284C7?style=flat-square)](https://github.com/choism4/gouri/releases) [![Go Reference](https://pkg.go.dev/badge/github.com/choism4/gouri.svg)](https://pkg.go.dev/github.com/choism4/gouri) [![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=flat-square)](LICENSE) [![CGO_ENABLED=0](https://img.shields.io/badge/CGO__ENABLED-0-10b981?style=flat-square)](CONTRIBUTING.md) [![Platforms](https://img.shields.io/badge/OS-macOS%20%7C%20Windows%20%7C%20Linux-zinc?style=flat-square)](#architecture) [![GitHub Stars](https://img.shields.io/github/stars/choism4/gouri?style=flat-square)](https://github.com/choism4/gouri/stargazers) [![Live Site](https://img.shields.io/badge/Site-choism4.github.io%2Fgouri-10b981?style=flat-square)](https://choism4.github.io/gouri/)

> Zero cgo applies to desktop. The [mobile experiment](mobile/README.md) uses a mobile-only cgo bridge.

**Standalone Pure Go desktop runtime — 100× lighter builds than Rust Tauri.** Ship native desktop apps in pure Go, not `target/`: instant compile loops, one shared `GOCACHE` across parallel worktrees, zero Cgo, raw `gouri://` binary streaming, and agent-native `--smoke-test` verification. Try the interactive [Worktree Cache & Build Calculator](https://choism4.github.io/gouri/).

![Gouri — Ship desktop apps, not target/.](docs/assets/hero.png)

Gouri calls native OS WebViews directly from Go with `CGO_ENABLED=0`: macOS `AppKit`/`WKWebView` via [`ebitengine/purego`](https://github.com/ebitengine/purego), Windows `Win32`/`WebView2` via pure-Go `syscall` COM vtables, and Linux `GTK3`/`WebKitGTK` (`4.1`) via `purego`. It pulls in two external core Go modules and needs no Rust, Xcode, MSVC, MinGW, or gcc compiler at build time. On Apple M4 Pro (`46f8d8838`, `2026-12-31`, starter pair `examples/smoke-app` vs `tauri-starter`), warm 1-line incremental rebuilds take `0.65 s` on Gouri vs `13.50 s` on Tauri (release).

> **Status (`v0.13.0` — 3-OS Capability Isolation, WebView Hooks & Tauri v2 compatibility):** The window code is new in `v0.6.0`. It is verified with real windows on GitHub-hosted **macOS** (`arm64` and `amd64`, `WKWebView`), **Windows** (`amd64`, `WebView2`) and **Linux** (`amd64`, `WebKitGTK 4.1`) machines and on an Ubuntu `arm64` machine. The earlier runs on our own Mac and Windows PC were made with the window code before it. All `CGO_ENABLED=0` pure Go powered by `Go stdlib + ebitengine/purego + golang.org/x/net` (2 external dependencies), with per-window/per-origin IPC capabilities (`DisableIPC` + `IPCPolicy`), 3-OS WebView navigation/download/lifecycle hooks, auto-CSP delivery, and built-in Zero-Cgo Tauri v2 plugins.

---

## Why Gouri?

![Gouri Hero Demo](docs/assets/demo.gif)

1. **One `GOCACHE`, zero Rust or C toolchain.** Gouri binds macOS `AppKit`/`WKWebView` (`purego`), Windows `Win32`/`WebView2` (pure-Go `syscall` COM vtables), and Linux `GTK3`/`WebKitGTK` (`purego`) with `CGO_ENABLED=0` — no Xcode, MSVC, MinGW, or gcc required at build time. On the starter pair (`46f8d8838`, `2026-12-31`, Apple M4 Pro), 20 git worktrees share one `290.95 MiB` `GOCACHE` vs `16.26 GiB` calculated per-worktree Tauri `target/` (`57.2×`; `0.813 GiB` / `2.9×` if Tauri shares `CARGO_TARGET_DIR`).
2. **Verify a real WebView in under a second.** `gouri dev --smoke-test` compiles the app, boots a real native WebView (`WKWebView`, `WebView2`, or `WebKitGTK`), runs JSON IPC, `gouri://` binary + HTTP 206 Range, and plugin checks, emits structured JSON (`"smoke.pass"`), and exits `0` (older `v0.1.0-bootstrap`, `2026-12-06`: **0.631 s** on macOS, pending CI re-measurement; **0.80 s** on Windows).
3. **Raw binary streaming over `gouri://`.** `pkg/ipc.BinaryRegistry` streams `[]byte` payloads through native custom scheme handlers (`WKURLSchemeHandler`, `WebView2` `WebResourceRequested`, `WebKitGTK` URI scheme) straight into an `ArrayBuffer` with RFC 7233 HTTP 206 Range support and no JSON or base64 overhead. A 1 MiB WebView fetch hits the **1.00 ms** `performance.now()` timer floor on macOS; in-process `pkg/protocol` routing handles 4 MiB in **6.917 µs**.
4. **Migrating from Tauri?** `gouri migrate` reads the existing configuration, capabilities and Rust command signatures. It generates `gouri.conf.json`, Go bindings and a `package main` backend. Keep the original frontend and port the command bodies to Go.

![Gouri Build and Agent Verification Speed](docs/benchmarks/build_speed.svg)

![Gouri Artifact Footprint, Memory, and Binary Protocol](docs/benchmarks/binary_size_and_loop.svg)

---

## Public verifiable migrations (clone & verify)

> **All 4 public MIT showcases upgraded to Gouri `v0.4.0`:** [`choism4/cc-switch-gouri`](https://github.com/choism4/cc-switch-gouri) (`160k★`), [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri) (`10.4k★`), [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri) (`9.6k★`), and [`choism4/apiark-gouri`](https://github.com/choism4/apiark-gouri) (`1.3k★`) are upgraded to `v0.4.0` with **3-OS `CGO_ENABLED=0` compilation** (`darwin`, `windows`, `linux`) and **per-window capability boundaries** (`DisableIPC` + `IPCPolicy`) verified. Cache and build figures in each showcase table are for that app on an Apple M4 Pro (unthrottled 12-core); they are not expected to match the 756-command headline figures or each other.
>
> The build and size figures of the showcases below were measured with `v0.4.0`. Apps built after `v0.6.0` are larger (starter `.app` is `20.57 MiB` on `46f8d8838`).
>
> **Rebuild check (`46f8d8838`, `2026-12-31`):** Both `choism4/neohtop-gouri` (`2bd55f0`) and `choism4/open-pencil-gouri` (`f21a0c6`) **fail to build** on current `main` because they import `github.com/choism4/gouri/pkg/runtime/darwin/objc`, which commit `7fd74a443` moved to `internal/port/sys/objc` (before `v0.10.0`).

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

### OpenPencil (`open-pencil/open-pencil`, 10.4k★ MIT open-source Figma alternative)

We migrated [`open-pencil/open-pencil`](https://github.com/open-pencil/open-pencil) (57 macOS Tauri commands, Vue + CanvasKit WebGL/WASM design editor) to 100% Pure Go (`CGO_ENABLED=0`) in [`choism4/open-pencil-gouri`](https://github.com/choism4/open-pencil-gouri) (upgraded to `v0.4.0`, 3-OS `CGO_ENABLED=0` compilation and per-window capability boundaries verified) with **0 lines changed in `src/`** and **57/57 commands ported** (including native menus via `pkg/plugin/menu`, Minisign updater via `pkg/plugin/updater`, 522 macOS system fonts, `.fig` zstd compression, and binary IPC channels):

![OpenPencil running live on macOS WKWebView with Pure Go Gouri](docs/assets/open-pencil-gouri-live.png)

| Metric (Apple M4 Pro, unthrottled 12-core) | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | Delta |
| --- | ---: | ---: | --- |
| Clean release build (stripped) | `236.87 s` | **`4.01 s`** | **`59.1×` faster** |
| Clean debug build | `56.66 s` | **`4.20 s`** | **`13.5×` faster** |
| 1-line incremental rebuild | `3.32 s` | **`0.54 s`** | **`6.1×` faster** |
| 20-worktree cache (`20 × target/` vs shared `GOCACHE`) | `134.5 GiB` | **`256.1 MiB`** | **`538×` less disk** |
| Stripped release binary | `12.65 MiB` | **`8.11 MiB`** | **`1.56×` smaller** |
| Command & UI parity | `57` commands | **`57/57` ported · `0` `src/` edits** | Zero UI rewrite |

### NeoHtop (`Abdenasser/neohtop`, 9.6k★ MIT Tauri v2 app)

We migrated [`Abdenasser/neohtop`](https://github.com/Abdenasser/neohtop) (18 Tauri commands, SvelteKit + real-time CPU/Memory/GPU/Process telemetry) to 100% Pure Go (`CGO_ENABLED=0`) in [`choism4/neohtop-gouri`](https://github.com/choism4/neohtop-gouri) (upgraded to `v0.4.0`, 3-OS `CGO_ENABLED=0` compilation and per-window capability boundaries verified) with **0 lines changed in `src/`** and **18/18 commands ported** (including Mach/libproc telemetry, IOKit Apple Silicon GPU stats, `NSWorkspace` native app icons, and `NSStatusBar` tray companion):

![NeoHtop running live on macOS WKWebView with Pure Go Gouri](docs/assets/neohtop-gouri-live.png)

| Metric (Apple M4 Pro, unthrottled 12-core) | Rust Tauri v2 | Gouri (`CGO_ENABLED=0`) | Delta |
| --- | ---: | ---: | --- |
| Clean release build (stripped) | `99.47 s` | **`4.10 s`** | **`24.3×` faster** |
| Clean debug build | `37.36 s` | **`4.36 s`** | **`8.6×` faster** |
| 1-line incremental rebuild | `5.54 s` | **`0.39 s`** | **`14.3×` faster** |
| 20-worktree cache (`20 × target/` vs shared `GOCACHE`) | `77.6 GiB` | **`245.9 MiB`** | **`323×` less disk** |
| Command & UI parity | `18` commands | **`18/18` ported · `0` `src/` edits** | Zero UI rewrite |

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

> **Verified across all 4 public MIT showcases (`v0.4.0`):** CC Switch (`160k★`), OpenPencil (`10.4k★`), NeoHtop (`9.6k★`), and ApiArk (`1.3k★`) are all upgraded to Gouri `v0.4.0` with **3-OS `CGO_ENABLED=0` compilation** (`darwin`, `windows`, `linux`) and **per-window capability boundaries** (`DisableIPC` + `IPCPolicy`) verified. Build and cache figures above reflect Apple M4 Pro measurements.

---

## How Gouri compares to Wails v2, Rust Tauri v2, and Electron

| Dimension | Gouri (Pure Go) | Wails v2 (Go + Cgo) | Rust Tauri v2 | Electron |
| --- | --- | --- | --- | --- |
| **Cgo / native compiler required** | **No** (`CGO_ENABLED=0` — no Xcode/MSVC/MinGW/gcc) | Yes (Cgo + Xcode / gcc / MinGW) | Yes (Rust + Cargo + C linker) | No (Node + Chromium) |
| **Build cache (starter pair, `46f8d8838`, `2026-12-31`)** | **`282.35 MiB`** (1 wt) · **`290.95 MiB`** (20 wt shared) | Shared Go + Cgo cache (reference) | `0.813 GiB` (1 wt) · `16.26 GiB` (20 wt calc*) · `0.813 GiB` (shared `target/`) | Per-worktree `node_modules` |
| **Clean build (starter pair, release)** | **`6.81 s`** low load (`9.74 s` high load) | `5–15 s` (reference) | **`42.25 s`** (`37.86–42.89 s`, worktree script)† | `10–45 s` (reference) |
| **Dev reload (1-line edit, release)** | **`0.65 s`** (warm `GOCACHE`) | `1–4 s` (reference) | **`13.50 s`** (`incremental=false`) | `0.5–3 s` (reference) |
| **Runtime core** | **`Go stdlib + ebitengine/purego + golang.org/x/net`** (`2` external deps, 3-OS Zero-Cgo) | Go + Cgo native OS bindings | Rust `wry` / `tao` runtime | Chromium + Node.js runtime |
| **Starter bundle / binary size (macOS)** | `20.57 MiB` stripped `.app` | `8–15 MiB` (reference) | **`11.06 MiB`** stripped binary (smaller) | `120–200+ MiB` (reference) |
| **Built-in agent `--smoke-test`** | **Yes** (`0.63 s` macOS `v0.1.0-bootstrap`, `2026-12-06` · `0.80 s` Win · `xvfb-run` Linux) | No (external WebDriver) | No (`tauri-driver` / WebDriver) | No (Playwright / external) |
| **Tauri v2 frontend compatibility** | **Yes** (`@tauri-apps/api` + official plugin shim, 0 `src/` edits) | No (Wails JS runtime) | Native (`@tauri-apps/api`) | No (Electron preload/IPC) |
| **Desktop & plugin parity (since `v0.4.0`; current `v0.13.0`)** | **Desktop features** (per-window/origin `IPCPolicy` + `DisableIPC`, auto-CSP, 3-OS `OnNavigation`/`UserAgent`/`OnPageLoad`/`OnDownload`, cross-window `event.emit()`, `opener`, `tray`, `menu` checkmarks, `vibrancy`, `shortcuts`, `autostart`, `window-state`, `deep-link`, `updater`, `fs` watch, `sql`, `os`, real 3-OS `clipboard`/`shell`/`notification`, `single-instance`, `ipc.Channel`, Hardened Runtime/notarize/DMG) | Core desktop + menus/dialogs | Full official + community plugins | Full desktop + Node ecosystem |
| **Cross-platform runtime (since `v0.4.0`; current `v0.13.0`)** | **macOS, Windows, Linux** (all 3 verified with real windows in CI, `CGO_ENABLED=0`) | Mature (macOS, Windows, Linux) | Mature (macOS, Windows, Linux, iOS, Android) | Mature (macOS, Windows, Linux) |

> **Honest tradeoff:** Rust Tauri v2 and Wails v2 have years of production battle-testing, larger third-party plugin ecosystems, and (for Tauri v2) iOS/Android mobile support. Gouri `v0.13.0` (desktop parity since `v0.4.0`) ships CI-verified `CGO_ENABLED=0` backends on macOS (`WKWebView`), Windows (`WebView2`), and Linux (`WebKitGTK 4.1`) with per-window/per-origin IPC capabilities, 3-OS WebView hooks, built-in Tauri v2 desktop plugins, and zero C/C++ build toolchains. Choose Gouri when you want zero-Cgo builds, sub-second compile/verify loops, one shared `GOCACHE` across parallel agent worktrees, or a drop-in Pure Go migration path from Tauri v2.

### What's new & Tauri v2 compatibility (since `v0.4.0`; current release `v0.13.0`, all `CGO_ENABLED=0`)

Every built-in desktop primitive compiles with `CGO_ENABLED=0` and ships matching `@gouri-apps/tauri-compat` JS/TS bindings (`0` lines changed in migrated `src/`):

- **Tauri migration in `v0.13.0`** keeps the original frontend and links to the source settings by default. It preserves supported startup, window, tray and plugin behavior when you port command bodies to Go. See the [compatibility guide](docs/tauri-compatibility.md) for limits.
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
CGO_ENABLED=0 go install github.com/choism4/gouri/cmd/gouri@v0.13.0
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

### 3. Coming from Rust Tauri?

```sh
# Generate gouri-backend/ (main.go, go.mod, gouri.conf.json, Go bindings) + .gouri/tauri-compat/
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

Keep `@tauri-apps/api` imports and the original npm packages for translated plugins. The generated `main.go` registers those plugins on the native bridge. `--no-compat` skips extraction of the optional JavaScript shim. Test the same frontend with `gouri dev --dir ./gouri-backend --smoke-test` and `gouri build --dir ./gouri-backend`.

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

Measured side by side on Apple M4 Pro (12 cores, 24 GiB RAM, macOS 27.0.1 `arm64`, `go1.26.0`, `rustc 1.98.1`, `cargo 1.98.1`) on `2026-12-31` at Gouri commit **`46f8d8838`** (`v0.13.0-14-g46f8d8838`) vs Tauri **`2.12.7`** (`tauri-plugin-fs =2.7.1`, `release`: `opt-level=3`, `strip=true`, `debug=false`, `incremental=false`, `lto=false`, `codegen-units=16`). Raw runs: [`docs/benchmarks/results.json`](docs/benchmarks/results.json); protocol & caveats: [`docs/benchmarks/methodology.md`](docs/benchmarks/methodology.md).

### 1. Starter pair (`examples/smoke-app` vs `benchmarks/repro/tauri-starter`)

| Metric | Gouri (`46f8d8838`) | Tauri (`2.12.7`) | Notes |
| --- | ---: | ---: | --- |
| Clean build (low-load / high-load) | **6.81 s** / **9.74 s** | 176.98 s / 216.78 s† | `tauri-worktree-cache.sh`: **42.25 s** (`37.86–42.89 s`) |
| 1-line incremental rebuild (warm) | **0.65 s** (`0.64–1.08 s`) | **13.50 s** (`13.41–13.80 s`) | `20.8×` faster |
| Stripped binary | 20.69 MiB (`21,691,954 B`) | **11.06 MiB** (`11,595,984 B`) | **Gouri is 1.87× larger** |
| `.app` bundle (`gouri build`) | 20.57 MiB (`21,568,964 B`) | — (+~18 KiB plist/icon) | **Gouri is 1.86× larger (+9.51 MiB)** |
| Host + WebKit memory & start-up | Pending CI runner | Pending CI runner | `.github/workflows/bench-runtime.yml` |

† `compare-pair.py` Tauri clean builds ran under an active host `rustc` wrapper and concurrent background load (load `4.1–28.2`, one outlier `473.02 s`).

### 2. Worktree build cache (starter pair, release)

| Worktrees | Gouri shared `GOCACHE` (measured) | Tauri per-worktree `target/` | Ratio | Tauri shared `CARGO_TARGET_DIR` |
| ---: | ---: | ---: | ---: | ---: |
| 1 | **282.35 MiB** | `0.813 GiB` (`832.40 MiB`) | `2.9×` | `0.813 GiB` (`832.36 MiB`) |
| 3 | — | `2.439 GiB` (measured) | — | **`0.813 GiB`** (`65.05 s` wall) |
| 5 | **284.16 MiB** | `4.06 GiB` *(calculated `5×`)* | `14.6×` | — |
| 20 | **290.95 MiB** | `16.26 GiB` *(calculated `20×`)* | **`57.2×`** | — (`2.9×` if shared) |

Gouri really built all 20 git worktrees (`+8.61 MiB` total growth from wt-2..20; concurrent `parallel=20` wall `127.83 s`). Tauri really built 3 git worktrees; 5 and 20 are calculated. With `compare-pair.py`'s `0.894 GiB` single-`target/` reading, calculated 20-worktree Tauri is `17.88 GiB` (`62.9×`). Sharing `CARGO_TARGET_DIR` saves `~15.4 GiB` at 20 worktrees, but Cargo's lock serializes concurrent builds (`65.05 s` wall for 3 concurrent worktrees vs `37.86 s` for 1 cold build).

### 3. Older dated measurements (not re-measured on `46f8d8838`)

- **Private 756-command app** (not reproducible): `185 MB` shared `GOCACHE` vs `~74 GB` `target/` (20 worktrees), `4.60 s` vs `147–572 s` clean (`opt-level 0/1`), `1.44 s` vs `44–53 s` incremental.
- **`v0.1.0-bootstrap` (`dd0dac7`, `2026-12-06`):** `--smoke-test` `0.631 s` (macOS), `gate1` `0.329 s`, host RSS `115.03 MiB` (no Tauri comparison), 1 MiB `gouri://` fetch `1.00 ms`, 4 MiB router `6.917 µs`, cross-compile `linux/amd64` `93.8 ms` / `windows/amd64` `96.8 ms`, stripped binary `7.50 MiB`.

### Reproduce locally

```sh
python3 benchmarks/repro/compare-pair.py --name starter --work-dir /path/to/scratch \
  --out-json results/starter.json --runs 3 --gouri-dir . --gouri-pkg ./examples/smoke-app \
  --gouri-edit examples/smoke-app/main.go --tauri-dir benchmarks/repro/tauri-starter \
  --tauri-edit src/main.rs --tauri-bin tauri-starter
WORKTREES=20 TARGET=./examples/smoke-app bash benchmarks/repro/worktree-cache.sh
APP_DIR=. MANIFEST_REL=benchmarks/repro/tauri-starter/Cargo.toml WORKTREES=3 \
  CARGO_PROFILE=release bash benchmarks/repro/tauri-worktree-cache.sh
```

### Where Rust Tauri v2 and Wails v2 win today

1. **Smaller starter binaries (Tauri).** Tauri's stripped starter binary is **11.06 MiB** vs Gouri's **20.57 MiB** `.app` (**1.86× smaller**). Gouri embeds its runtime, GC, reflection metadata, and the translated window code from `v0.6.0`.
2. **Memory & start-up (pending CI re-measurement).** Host + WebKit memory and start-up have not yet been measured side by side on a macOS CI runner (`.github/workflows/bench-runtime.yml`). The older `v0.1.0-bootstrap` (`2026-12-06`) host RSS was `115.03 MiB` after `WKWebView` boot (no Tauri comparison).
3. **1-worktree and shared-target disk cache (Tauri).** For 1 worktree — or when Tauri shares `CARGO_TARGET_DIR` — disk is `2.9×`, not `57×` or `100×`.
4. **Showcase compatibility.** `neohtop-gouri` (`2bd55f0`) and `open-pencil-gouri` (`f21a0c6`) fail to build on `46f8d8838` because `pkg/runtime/darwin/objc` moved to `internal/port/sys/objc` (`7fd74a443`).
5. **Mobile targets, ecosystem maturity & zero-GC compute (Tauri v2 / Wails v2).** Tauri v2 supports iOS/Android and larger plugin ecosystems; LLVM without GC pauses leads on tight numerical/DSP/codec loops.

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

| Target | Compile (`CGO_ENABLED=0`) | Native runtime (since `v0.4.0`; current `v0.13.0`) |
| --- | --- | --- |
| macOS (`arm64` Apple Silicon) | Verified (`6.81 s` clean low-load / `0.65 s` incr, `46f8d8838`) | **Verified in CI** (`AppKit` + `WKWebView` via `purego`) |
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
