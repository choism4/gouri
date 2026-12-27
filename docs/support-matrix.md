# Support Matrix

> Last complete review: gouri `v0.4.1` (2026-12-16); the table of platforms: `v0.6.0`
> (2026-12-26), whose window code is new. "Not yet verified"
> below means exactly that — it is a known unknown, not a support promise.

Gouri is a standalone Pure Go desktop runtime. It calls the operating
system's native WebView directly from Go with `CGO_ENABLED=0` — no Rust,
Xcode, MSVC, MinGW, or gcc is required at build time. Because every platform
uses a different WebView engine, rendering and web-platform behavior differ
per OS in the same way they do for Tauri/Wails. This page states, honestly,
what is verified where.

## Platform support

| OS | Architecture | WebView engine | Compile (`CGO_ENABLED=0`) | Runtime verified |
|---|---|---|---|---|
| macOS | `arm64` (Apple Silicon) | AppKit + `WKWebView` via `ebitengine/purego` | Verified | CI (`macos-latest` runners); real hardware up to v0.4.1 |
| macOS | `amd64` (Intel) | AppKit + `WKWebView` via `purego` | Verified | CI (`macos-15-intel` runners); not yet maintainer-hardware verified |
| Windows | `amd64` | Win32 + Microsoft Edge `WebView2` via pure-Go `syscall` COM vtables | Verified | CI (`windows-latest` runners); real hardware up to v0.4.1 |
| Windows | `arm64` | Win32 + `WebView2` via pure-Go `syscall` COM vtables | Not in CI cross-compile matrix | Not yet verified |
| Linux | `amd64` | GTK3 + `WebKitGTK 4.1` via `purego` | Verified | CI (Ubuntu + xvfb) |
| Linux | `arm64` | GTK3 + `WebKitGTK 4.1` (Ubuntu) via `purego` | Verified | **Real hardware** (Ubuntu + xvfb, WebKitGTK 4.1) |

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
- Minimum macOS version: bundles default to
  `LSMinimumSystemVersion` 12.0 (configurable via bundle config).
  That is a packaging default, not a tested floor — running on macOS
  versions older than the maintainers' test machines is not yet
  verified.
- Web engine behavior tracks the user's installed macOS version, so newer
    web platform features may be unavailable on older systems. A
  per-release feature floor has not been documented yet.

### Windows

- Requires the **Microsoft Edge WebView2 Runtime** on the end user's
  machine; gouri loads it dynamically at run time.
- WebView2 is preinstalled on most current Windows 10/11 systems, but it is
  not guaranteed on every machine (older installs, LTSC, stripped images).
  The installers check the registry for the WebView2 runtime and,
  if missing, download and silently install Microsoft's Evergreen
  bootstrapper (Tauri's `downloadBootstrapper` behavior);
  `webviewInstallMode` can put it into the installer or skip it. A
  fixed-version bundled runtime is not offered by the installer today.
- Minimum Windows version: not yet documented or tested as a floor.
- Engine behavior tracks the installed WebView2/Chromium version, which
  updates independently of your app.

### Linux

- At run time, gouri dynamically loads system libraries:
  - `libgtk-3`
  - `libwebkit2gtk-4.1` (`4.0` was the last resort up to v0.5.0)
- The AppImage contains those of the computer that built it, as Tauri's
  does. In every other case they must be installed via the distribution's
  package manager. The `.deb` declares them as dependencies
  (`libwebkit2gtk-4.1-0`, `libgtk-3-0` on Debian/Ubuntu; package names
  on other distros have not been documented yet).
- Supported distributions are effectively "any distro shipping GTK3 +
  WebKitGTK 4.1", but only Ubuntu has actually been tested (CI
  `ubuntu-latest` amd64 under xvfb, real hardware arm64). Fedora,
  Arch, Debian, etc. are not yet verified.
- Wayland vs X11: both display servers are handled, with known
  differences — e.g. Wayland has no window-manager hint to disable
  maximize/minimize (that call returns an unsupported error) and
  clients cannot read the global pointer position. A full
  difference list has not been documented yet.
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
  - WKWebView restrictions (media autoplay policies,
    WebRTC/camera/microphone permission flow, service worker support,
    custom-scheme constraints) apply as on any WKWebView app; a
    gouri-specific tested list has not been documented yet.
  - Host-process memory: measured macOS RSS was ~115 MiB after WKWebView
    boot in gouri's own benchmark, higher than a minimal Rust/Tauri host
    (8–20 MiB before WebKit maps windows). See Benchmarks.
- **Windows / WebView2**
  - Depends on the separately installed/updated WebView2 runtime (above).
  - WebView2 restrictions (custom scheme handling, download UI,
    permission prompts, print support) apply as on any WebView2 app;
    a gouri-specific tested list has not been documented yet.
- **Linux / WebKitGTK**
  - Depends on distro-provided GTK3/WebKitGTK versions (above); very old
    distros may ship WebKitGTK too old for modern frontends.
  - WebKitGTK restrictions apply: hardware-acceleration/DMABUF
    renderer issues on some GPU/driver combos, Wayland quirks, and
    media codec availability depending on installed GStreamer
    plugins. Note WebKitGTK cannot play `<video>`/`<audio>` from a
    custom scheme, so gouri serves Linux media through a token-guarded
    loopback HTTP server (see [security-model.md](security-model.md)).
- **All platforms**
  - No bundled Chromium: if you need pixel-identical rendering everywhere,
    a native-WebView runtime (gouri, Tauri, Wails) is the wrong tool.
  - DevTools/inspector: on macOS the WebView is inspectable in dev
    mode (`setInspectable:`, macOS 13.3+, for Safari remote
    inspection); on Windows DevTools are enabled in the WebView2
    settings; Linux inspector availability is not yet documented.
    Treat release-build inspection as available unless you verify
    otherwise for your build.

## Build-time requirements

- Go 1.25+ (per `go.mod`: `go 1.25.0`).
- No C/C++ toolchain, Rust, Xcode, MSVC, MinGW, or gcc at build time
  (`CGO_ENABLED=0` on all three OSes).
- Two external Go module dependencies (`ebitengine/purego` and `golang.org/x/net`) plus the Go
  standard library.

## How to read this page

- "Verified" reflects the `v0.4.1` README, CI configuration, and
  maintainer hardware checks as of 2026-12-16.
- "Not yet verified/documented" is a known unknown. It will either be
  confirmed and documented, or explicitly listed as unsupported — it
  will not silently become a promise.
