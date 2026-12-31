# Support Matrix

> Last complete review: gouri `v0.13.0` (2026-12-30). Every verified claim below
> names the workflow, test, or release backing it. "Not yet verified" means
> exactly that — it is a known unknown, not a support promise.

Gouri is a standalone Pure Go desktop runtime. It calls the operating
system's native WebView directly from Go with `CGO_ENABLED=0` — no Rust,
Xcode, MSVC, MinGW, or gcc is required at build time. Because every platform
uses a different WebView engine, rendering and web-platform behavior differ
per OS in the same way they do for Tauri/Wails. This page states, honestly,
what is verified where.

## Platform support

| OS | Architecture | WebView engine | Compile (`CGO_ENABLED=0`) | Runtime verified |
|---|---|---|---|---|
| macOS | `arm64` (Apple Silicon) | AppKit + `WKWebView` via `ebitengine/purego` | Verified (`ci.yml` cross-compile; `bundles.yml` dep check) | CI (`macos-latest` on `main`/daily/manual runs in `ci.yml` and `bundles.yml`: `TestDarwinOwnPagesInAWebView`, Gate 2, Gate 4, `e2e/upgrade`, `.dmg` smoke test); real hardware up to `v0.4.1` |
| macOS | `amd64` (Intel) | AppKit + `WKWebView` via `purego` | Verified (`bundles.yml` dep check; native build in `ci.yml`) | CI (`macos-15-intel` in `ci.yml`, `bundles.yml`, `parity.yml`); maintainer hardware not yet verified |
| Windows | `amd64` | Win32 + Microsoft Edge `WebView2` via pure-Go `syscall` COM vtables | Verified (`ci.yml` cross-compile; `bundles.yml` dep check) | CI (`windows-latest` in `ci.yml`: `TestWindowsOwnPagesInAWebView`, `examples/smoke-app`, Gate 4, `e2e/upgrade`; `bundles.yml`: NSIS/MSI install smoke tests and `windows-no-webview2`; `webview2-port.yml`); real hardware up to `v0.4.1` |
| Windows | `arm64` | Win32 + `WebView2` via pure-Go `syscall` COM vtables | Dependency check only (`bundles.yml` `go list -deps`); not in `ci.yml` `go build` matrix | **Partial — one package only:** `webview2-port.yml` (`webview2-arm64` on `windows-11-arm`) runs `go test ./internal/port/wry/webview2`. Full app runtime, `examples/smoke-app`, Gate 4, and installers are **not yet verified**. |
| Linux | `amd64` | GTK3 + `WebKitGTK 4.1` via `purego` | Verified (`ci.yml` cross-compile; `bundles.yml` dep check) | CI (`ubuntu-latest` + xvfb in `ci.yml` `linux-gtk`: `TestLinuxOwnPagesInAWebView`, `migrated-invoke.sh`, `e2e/upgrade`, Gate 4; `bundles.yml`: `.deb` and `.AppImage` smoke tests) |
| Linux | `arm64` | GTK3 + `WebKitGTK 4.1` (Ubuntu) via `purego` | Dependency check only (`bundles.yml` `go list -deps`); not in `ci.yml` `go build` matrix | **Real hardware** up to `v0.4.1` (Ubuntu + xvfb, WebKitGTK 4.1); not exercised on a CI runner |

Notes:

- "Compile verified" means `CGO_ENABLED=0 go build` runs in CI for that
  target. "Dependency check only" means `bundles.yml` verifies `cmd/gouri`
  and `pkg/...` do not import `mobile/` for that `GOOS`/`GOARCH` with
  `go list -deps`, without running a full `go build`.
- "Runtime verified" means a real native WebView was booted and the listed
  tests passed. Where `v0.4.1` is noted, the maintainer hardware check has
  not been repeated on `v0.13.0`.
- Mobile targets (iOS/Android) have CI build and hook workflows under
  `.github/workflows/mobile*.yml`, but desktop-equivalent end-user mobile
  app runtime support is not covered by this matrix. Web targets are not
  supported.

## Runtime dependencies

### macOS

- Uses the system `WKWebView` (WebKit) that ships with macOS; nothing extra
  to install.
- Minimum macOS version: bundles default to `LSMinimumSystemVersion` 12.0
  (configurable via bundle config). That is a packaging default, not a
  tested floor — running on macOS versions older than the CI runners is
  not yet verified.
- Web engine behavior tracks the user's installed macOS version, so newer
  web platform features may be unavailable on older systems. A per-release
  feature floor has not been documented yet.

### Windows

- Requires the **Microsoft Edge WebView2 Runtime** on the end user's
  machine; gouri loads it dynamically at run time.
- WebView2 is preinstalled on most current Windows 10/11 systems, but it is
  not guaranteed on every machine (older installs, LTSC, stripped images).
  Without WebView2 installed, the smoke-test binary logs
  `smoke_test_timeout` and fails to start (verified in `bundles.yml`
  `windows-no-webview2` via `scripts/windows_no_webview2_smoke.sh`).
- Installers check the registry `pv` values for
  `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
  (`cmd/gouri/nsis_template/includes/webview2.nsh` and
  `cmd/gouri/wix_template/main.wxs`) and support every Tauri
  `bundle.windows.webviewInstallMode` option
  (`cmd/gouri/installer_webview2.go`):
  - `downloadBootstrapper` (default): downloads and runs Microsoft's
    Evergreen bootstrapper. Verified for NSIS and MSI on `windows-latest`
    with the Evergreen runtime uninstalled via its official `setup.exe`
    (`bundles.yml` `windows-no-webview2`, `scripts/windows_no_webview2_smoke.sh`).
  - `embedBootstrapper`: embeds the Evergreen bootstrapper in the
    installer. Verified for NSIS and MSI in `windows-no-webview2`.
  - `offlineInstaller`: embeds Microsoft's standalone offline installer.
    Verified for NSIS and MSI in `windows-no-webview2`.
  - `fixedRuntime`: copies the configured WebView2 folder alongside the
    app as a bundled resource and skips system WebView2 installation in
    both NSIS and MSI templates. Tested with placeholder files in
    `TestRenderNSISAndMSIFixedRuntime`, `TestBuildNSISAllOptionsFixedRuntime`,
    and `TestBuildMSIAllOptionsFixedRuntime`
    (`cmd/gouri/installer_webview2_test.go`); **not yet verified** with a
    real Microsoft Fixed Version runtime archive.
  - `skip`: skips checking, downloading, and installing WebView2.
- Minimum Windows version: not yet documented or tested as a floor.
- Engine behavior tracks the installed WebView2/Chromium version, which
  updates independently of your app.

### Linux

- At run time, gouri dynamically loads system libraries:
  - `libgtk-3`
  - `libwebkit2gtk-4.1` (`4.0` was the last resort up to `v0.5.0`)
- Packaging tested in `.github/workflows/bundles.yml`:
  - `.deb`: installed, probed, launched under `xvfb-run --smoke-test`, and
    purged on Ubuntu (`scripts/installers_smoke.sh`).
  - `.rpm`: writer tested in `TestBuildRpm`; installed with `dnf`, probed,
    launched under `xvfb-run --smoke-test`, and removed inside a
    `fedora:44` container (`scripts/rpm_install_smoke.sh`).
  - `.AppImage`: extracted, run with `APPIMAGE_EXTRACT_AND_RUN=1`, and
    launched in a clean container of the build host's Ubuntu release
    without GTK or WebKitGTK (`scripts/appimage_clean_launch.sh`).
- Wayland vs X11: both display servers are handled, with known
  differences — e.g. Wayland has no window-manager hint to disable
  maximize/minimize (that call returns an unsupported error) and
  clients cannot read the global pointer position. A full difference list
  has not been documented yet.
- Engine behavior tracks the distro's WebKitGTK version, which can lag
  upstream WebKit significantly on LTS releases.

## Multi-display DPI transitions

Verified against Tauri on the default configuration (no `unstable`, no child
webview) via `e2e/parity` scenario `dpi-two-displays` (`.github/workflows/parity-system.yml`,
`Parity` run `52736823859`), moving a window between two active displays via
`setPosition` and a real title-bar drag:

- **macOS `amd64` (`macos-15-intel`, real `1x` + `CGVirtualDisplay` `2x`):**
  3/3 Tauri & Gouri matched on `monitorCount`, `devicePixelRatio` (`1` ↔ `2`),
  `scaleFactor`, `innerSize`/`outerSize` (`640x480` ↔ `1280x960`),
  `outerPosition`, `WKWebView` bounds, `tauri://scale-change`, and
  `NSWindowDidChangeBackingProperties@main`. Only intermediate drag-frame
  move samples varied (Tauri 29 varying values; `B04`/`B05` in
  `e2e/parity/allowed.json`).
- **Windows `amd64` (`windows-latest`, `1x` `1024x768` + pinned
  `VirtualDisplayDriver 26.12.3` `1.25x` `1920x1080`,
  `scripts/windows_virtual_display.ps1`):** 3/3 Tauri & Gouri matched on
  `monitorCount`, `devicePixelRatio` (`1` ↔ `1.25`), `scaleFactor`,
  `innerSize` (`640x480` ↔ `802x602`), `outerSize` (`656x519` ↔ `820x649`),
  `outerPosition`, `WRY_WEBVIEW#1` bounds, `tauri://scale-change`, and
  `tauri://resize`. Same `dom.resize` variation seen in both (e.g.
  `api-to-scale-2` without transient `(512,384)`: Tauri 8/13, Gouri 7/12 in
  the repeat job; 0 findings before an unrelated clipboard flake on run 13).

## Apple notarization

Manual check (not part of CI):

- **2026-12-31 (`v0.13.0`):** `gouri build --hardened-runtime --dmg --notarize`
  was run against Apple's real notarization service using a Developer ID
  certificate, hardened runtime, and a keychain profile made from an App Store
  Connect API key. The submission was accepted, and `stapler validate` and
  `spctl` accepted both the `.app` next to the disk image and the `.dmg`.
- **Gap found and fixed (#394):** in `v0.13.0`, the `.app` inside the mounted
  `.dmg` did not have a stapled ticket because the disk image was built before
  stapling the `.app`. `gouri build` now notarizes and staples the `.app`
  before building the `.dmg`, then signs, notarizes, and staples the `.dmg`.
  This ordering fix is covered by fake-runner tests
  (`TestDMGAndNotarizeCommandFlow` in `cmd/gouri/bundle_release_test.go`).
- **2026-12-31 (PR #395, commit `efd3a4cf1`, manual check):** re-run against
  Apple's real notarization service with the test app using `APPLE_API_KEY`
  and `APPLE_API_ISSUER` only (no `APPLE_API_KEY_PATH`), so the `.p8` key was
  found via the search in `~/.appstoreconnect/private_keys`. The run took 54 s;
  both the `.app` and the `.dmg` were accepted; `stapler validate` passed on
  the `.app`, the `.dmg`, and the `.app` inside the mounted `.dmg`; `spctl`
  reported `Notarized Developer ID` for both the `.dmg` and the `.app` inside
  it; neither the key ID nor the issuer appeared in the output.
- **Credential variables:** Gouri runs notarization only when `--notarize` is
  passed (unlike Tauri, which notarizes automatically when signing is enabled
  and credentials are set). Precedence matches Tauri after Gouri's keychain
  profile extra:
  1. `--notary-profile` / `GOURI_NOTARY_PROFILE`
  2. `APPLE_ID` + `APPLE_PASSWORD` + `APPLE_TEAM_ID` (with `GOURI_APPLE_ID`,
     `GOURI_APPLE_PASSWORD`, and `GOURI_APPLE_TEAM_ID` overrides, plus
     `APPLE_APP_SPECIFIC_PASSWORD` as a fallback after `APPLE_PASSWORD`; if
     Apple ID and password are set without a team ID, notarization fails)
  3. `APPLE_API_KEY` + `APPLE_API_ISSUER` + `APPLE_API_KEY_PATH` (when
     `APPLE_API_KEY_PATH` is unset, searches `AuthKey_<APPLE_API_KEY>.p8` in
     `./private_keys`, `~/private_keys`, `~/.private_keys`, and
     `~/.appstoreconnect/private_keys`, in that order)
  The API key form with the `~/.appstoreconnect/private_keys` search path is
  verified against Apple above; `APPLE_ID` with `APPLE_PASSWORD` is still
  covered by fake-runner tests only (`TestNotarizeCredentialsAndPrecedence`).
- **Not checked:** opening the downloaded `.dmg` on a Mac without a network
  connection.

## Not yet verified

The items below have no end-to-end CI or hardware evidence today and must
not be treated as verified:

- **Moving a window between two monitors with different scales (remaining
  cases):** child webviews across two displays with different scales
  (`unstable` feature, kept out of the default parity sample app so
  existing scenarios continue comparing `WindowContent`), Linux
  (`scale_other.go` returns a constraint), two physical monitors, Windows
  scale factors other than `1.0x`/`1.25x`, and macOS `arm64` are not
  verified.
- **Input methods (IME) on Linux, and for Japanese and Chinese:**
  `e2e/parity/runner/ime_other.go` returns `errPlatform` on Linux, and the
  parity IME helpers (`e2e/parity/runner/ime_darwin.go`,
  `e2e/parity/runner/ime_windows.go`) only cover Korean. Input methods on
  Linux (IBus/Fcitx) and Japanese/Chinese input methods on any OS are not
  verified.
- **Linux distributions other than Ubuntu:** CI desktop jobs run on
  Ubuntu (`ubuntu-latest` / `ubuntu-24.04`). The `.rpm` check runs inside
  a headless `fedora:44` Docker container under Xvfb
  (`scripts/rpm_install_smoke.sh`), not on a desktop session. Desktop
  Fedora, Arch, Debian, openSUSE, and other distributions are not verified.
- **Windows `arm64` full app runtime and installers:** only
  `internal/port/wry/webview2` is tested on `windows-11-arm`
  (`.github/workflows/webview2-port.yml`).
- **WebView2 `fixedRuntime` with a real runtime binary:** only placeholder
  resource bundling and template compilation tests exist
  (`cmd/gouri/installer_webview2_test.go`).
- **OS version floors:** minimum macOS, Windows, and WebKitGTK/distro
  versions are not tested as compatibility floors.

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
  - Memory usage: in GitHub Actions `macos-15` CI (`2026-12-31`, run `52911817012`,
    `v0.13.0` plus 26 later commits, `gouri-starter` vs `tauri-starter` 2.12.7),
    app + WebKit memory footprint (what Activity Monitor shows) was `65.98 MiB`
    vs `55.0 MiB` (`1.20×` more), app process only was `26.5 MiB` vs `17.0 MiB`
    (`1.56×` more), and app + WebKit RSS was `158.58 MiB` vs `136.75 MiB`
    (`1.16×` more). Tauri uses less memory. See
    [benchmarks/bench_report.md](benchmarks/bench_report.md).
- **Windows / WebView2**
  - Depends on the separately installed/updated WebView2 runtime (above),
    unless `fixedRuntime` is used.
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

- Go 1.25+ (per `go.mod`: `go 1.25.0`; CI workflows use Go `1.26`).
- No C/C++ toolchain, Rust, Xcode, MSVC, MinGW, or gcc at build time
  (`CGO_ENABLED=0` on all three OSes).
- Core Go module dependencies are `ebitengine/purego` and `golang.org/x/net`
  plus the Go standard library; optional plugin features declare
  additional `gouri:optional=...` dependencies in `go.mod`.

## How to read this page

- "Verified" reflects `v0.13.0` (2026-12-30) CI workflows and tests under
  `.github/workflows/`, plus earlier `v0.4.1` maintainer hardware checks
  where explicitly noted.
- "Not yet verified" is a known unknown. It will either be confirmed with
  a workflow/test and documented, or explicitly listed as unsupported — it
  will not silently become a promise.
