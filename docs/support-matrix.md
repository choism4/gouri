# Support Matrix

> Draft — items marked **[VERIFY]** have not been confirmed against a release
> build or real hardware yet and must be checked before this page is published
> as a support promise. Last reviewed against gouri `v0.4.1` (2026-12-16).

Gouri is a standalone Pure Go desktop runtime. It calls the operating
system's native WebView directly from Go with `CGO_ENABLED=0` — no Rust,
Xcode, MSVC, MinGW, or gcc is required at build time. Because every platform
uses a different WebView engine, rendering and web-platform behavior differ
per OS in the same way they do for Tauri/Wails. This page states, honestly,
what is verified where.

## Platform support

| OS | Architecture | WebView engine | Compile (`CGO_ENABLED=0`) | Runtime verified |
|---|---|---|---|---|
| macOS | `arm64` (Apple Silicon) | AppKit + `WKWebView` via `ebitengine/purego` | Verified | **Real hardware** |
| macOS | `amd64` (Intel) | AppKit + `WKWebView` via `purego` | [VERIFY] | [VERIFY] — not yet real-hardware verified |
| Windows | `amd64` | Win32 + Microsoft Edge `WebView2` (verified against WebView2 `158.0.4370.61`) via pure-Go `syscall` COM vtables | Verified | **Real hardware** |
| Windows | `arm64` | Win32 + `WebView2` via pure-Go `syscall` COM vtables | Verified (compile) | [VERIFY] — runtime verification status to confirm |
| Linux | `amd64` | GTK3 + `WebKitGTK 4.1`/`4.0` via `purego` | Verified | [VERIFY] — confirm real-hardware vs CI/xvfb coverage |
| Linux | `arm64` | GTK3 + `WebKitGTK 4.1` (Ubuntu) via `purego` | Verified | **Real hardware** (Ubuntu, WebKitGTK 4.1) |

Notes:

- "Compile verified" means the app builds with `CGO_ENABLED=0` for that
  target, including cross-compilation from another OS. It does **not** mean
  the resulting binary has been run on that OS/architecture.
- "Runtime verified" means a real native WebView was booted and IPC smoke
  checks passed (`gouri dev --smoke-test`), on real hardware where stated.
- iOS, Android, and web targets are **not supported yet**. They are part of
  the long-term roadmap (all platforms, all operating systems), not the
  current release. Tauri v2 supports iOS/Android today; gouri does not —
  choose accordingly.

## Runtime dependencies

### macOS

- Uses the system `WKWebView` (WebKit) that ships with macOS; nothing extra
  to install.
- Minimum macOS version: **[VERIFY]** — the deployment-target floor has not
  been pinned down and tested yet. Do not assume a specific version until
  this is confirmed.
- Web engine behavior tracks the user's installed macOS version, so newer
  web platform features may be unavailable on older systems. [VERIFY exact
  feature floor per macOS release.]

### Windows

- Requires the **Microsoft Edge WebView2 Runtime** on the end user's
  machine; gouri loads it dynamically at run time.
- WebView2 is preinstalled on most current Windows 10/11 systems, but it is
  not guaranteed on every machine (older installs, LTSC, stripped images).
  [VERIFY: does the gouri installer/bundler detect a missing WebView2
  runtime and offer to install it (bootstrapper / fixed-version bundling),
  like Tauri's bundler options? Document the exact behavior here.]
- Minimum Windows version: [VERIFY].
- Engine behavior tracks the installed WebView2/Chromium version, which
  updates independently of your app.

### Linux

- At run time, gouri dynamically loads system libraries:
  - `libgtk-3`
  - `libwebkit2gtk-4.1` (preferred) or `libwebkit2gtk-4.0`
- These are **not** bundled by default [VERIFY against current bundler
  behavior, including AppImage packaging]; on a minimal system they must be
  installed via the distribution's package manager, e.g. on Debian/Ubuntu:
  `libgtk-3-0` and `libwebkit2gtk-4.1-0` [VERIFY exact package names per
  distro/release].
- Supported distributions are effectively "any distro shipping GTK3 +
  WebKitGTK 4.1/4.0" [VERIFY: list distros/versions actually tested —
  Ubuntu arm64 is confirmed; Fedora, Arch, Debian, etc. are not yet].
- Wayland vs X11 behavior: [VERIFY and document known differences, e.g.
  clipboard, global shortcuts, window positioning].
- Engine behavior tracks the distro's WebKitGTK version, which can lag
  upstream WebKit significantly on LTS releases.

## Known WebView limitations (honest list)

These are inherent to using each OS's native WebView — gouri inherits them,
it does not hide them:

- **Engine inconsistency across OSes.** The same frontend runs on WebKit
  (macOS), Chromium (Windows), and WebKitGTK (Linux). CSS/JS feature
  support, media codecs, and rendering details differ. Test on every OS you
  ship to; there is no bundled, pinned engine like Electron's.
- **macOS / WKWebView**
  - Web platform features are gated by the user's macOS version.
  - [VERIFY: known WKWebView restrictions that affect gouri apps, e.g.
    media autoplay policies, WebRTC/camera/microphone permission flow,
    service worker support, custom scheme (`gouri://`) constraints.]
  - Host-process memory: measured macOS RSS was ~115 MiB after WKWebView
    boot in gouri's own benchmark, higher than a minimal Rust/Tauri host
    (8–20 MiB before WebKit maps windows). See Benchmarks.
- **Windows / WebView2**
  - Depends on the separately installed/updated WebView2 runtime (above).
  - [VERIFY: known WebView2 restrictions, e.g. custom scheme handling,
    download UI, permission prompts, print support.]
- **Linux / WebKitGTK**
  - Depends on distro-provided GTK3/WebKitGTK versions (above); very old
    distros may ship WebKitGTK too old for modern frontends.
  - [VERIFY: known WebKitGTK restrictions, e.g. hardware acceleration /
    DMABUF renderer issues on some GPU/driver combos, Wayland quirks,
    media codec availability depending on GStreamer plugins installed.]
- **All platforms**
  - No bundled Chromium: if you need pixel-identical rendering everywhere,
    a native-WebView runtime (gouri, Tauri, Wails) is the wrong tool.
  - [VERIFY: DevTools/inspector availability per OS in dev vs release
    builds.]

## Build-time requirements

- Go 1.25+ [VERIFY minimum supported Go version against `go.mod`].
- No C/C++ toolchain, Rust, Xcode, MSVC, MinGW, or gcc at build time
  (`CGO_ENABLED=0` on all three OSes).
- One external Go module dependency (`ebitengine/purego`) plus the Go
  standard library.

## How to read this page

- Anything without **[VERIFY]** reflects the `v0.4.1` README's stated
  verification status as of 2026-12-16.
- Anything with **[VERIFY]** is a known unknown. It will either be confirmed
  and documented, or explicitly listed as unsupported — it will not silently
  become a promise.
