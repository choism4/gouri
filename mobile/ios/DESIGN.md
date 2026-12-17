# Gouri iOS — design and status

Status: **scaffold + Go core compile-verified on Linux; nothing has run on
macOS/Xcode/simulator/device yet.** No signing, no distribution.

Reference architecture: Tauri v2 mobile — a generated native project
(Xcode/Gradle) owns the entry point and the webview; the app core is a
static library linked in; JS talks to the core over a message bridge with a
custom scheme for assets. Gouri iOS follows the same shape with Go in place
of Rust.

## Layout

| Path | What |
|---|---|
| `pkg/runtime/ios/` | Host-neutral Go backend implementing `core.App`; invoke round trip (`HandleInvoke`), init script, single fullscreen `Window`. Imports only `pkg/core` + `pkg/ipc`. |
| `mobile/ios/gocore/` | The c-archive shim (`package main`, `//export` × 4). The only cgo file in the iOS path; no C code of its own. |
| `mobile/ios/template/` | Swift app template: UIKit + WKWebView, `gouri://` scheme handler serving bundled `dist/`, `WKScriptMessageHandler` bridge, hand-written `project.pbxproj`. |
| `mobile/ios/scripts/build-go-core.sh` | macOS-only: builds `libgouri.a` (device or simulator slice). |
| `mobile/ios/scripts/scaffold.sh` | Copies the template substituting app name + bundle id. Stand-in for a future `gouri ios init`. |

Round trip implemented (stub level, wire-compatible with desktop):

```
window.__GOURI__.invoke("ping", {msg:"hello"})
  → pkg/ipc/bridge.js postMessage to webkit.messageHandlers.gouri
  → Swift GouriBridge (background queue)
  → GouriHandleInvoke (C ABI) → pkg/runtime/ios.App.HandleInvoke
  → pkg/ipc.Router → registered Go handler
  → resolve JS string → Swift evaluateJavaScript on main queue
  → promise settles with "pong: hello" (demo command in gocore)
```

The bridge JS itself is not copied into the template: Swift injects
`GouriInitScript()`, which returns `pkg/ipc.BridgeScript()` from Go, so JS
and Go cannot drift. Direct-IPC fetch transport is disabled in the init
script (the scheme handler does not serve `/__ipc__/` yet); invoke uses
postMessage, same fallback path as desktop.

## Decision: how the Go core gets into the app

Experiments run on Linux, Go 1.25.5, no Xcode (2026-12-18):

```
$ GOOS=ios GOARCH=arm64 CGO_ENABLED=0 go build .        # plain executable
ios/arm64 requires external (cgo) linking, but cgo is not enabled

$ GOOS=ios GOARCH=arm64 CGO_ENABLED=0 go build -buildmode=c-archive .
ios/arm64 requires external (cgo) linking, but cgo is not enabled

$ GOOS=ios GOARCH=arm64 go build -buildmode=c-shared .
-buildmode=c-shared not supported on ios/arm64

$ GOOS=ios GOARCH=arm64 CGO_ENABLED=1 go build -buildmode=c-archive .
# runtime/cgo
gcc_darwin_arm64.c:16:10: fatal error: 'TargetConditionals.h' file not found
# (expected: no Apple SDK on Linux; this is the path that works on macOS)

$ GOOS=ios GOARCH=arm64 CGO_ENABLED=0 go build ./pkg/core/ ./pkg/ipc/
# OK — platform-neutral core compiles for iOS with CGO_ENABLED=0

$ GOOS=ios GOARCH=arm64 CGO_ENABLED=0 go build ./pkg/runtime/ ./pkg/protocol/ ./pkg/plugin/
# github.com/ebitengine/purego
.../purego@v0.11.3/is_ios.go:13:9: undefined: _PUREGO_REQUIRES_CGO_ON_IOS
```

Options:

1. **`-buildmode=c-archive` + Swift host — CHOSEN.** Go becomes
   `libgouri.a`; Swift/UIKit owns entry point, window, webview (Tauri's
   shape). Full control of the C ABI (4 functions), no API-surface
   restrictions, no generated binding layer. Requires `CGO_ENABLED=1` and
   Apple clang at build time (macOS + Xcode), via a clang wrapper selecting
   SDK/arch — same mechanism as `$GOROOT/misc/ios/clangwrap.sh` / gomobile.
2. **gomobile bind — rejected for now.** Also cgo + Xcode, plus: generated
   ObjC/Swift binding layer, restricted exportable API surface (no arbitrary
   structs/interfaces across the boundary), XCFramework packaging opinions,
   and an extra tool dependency (`golang.org/x/mobile`, not vendored here).
   Its one advantage — ready-made XCFramework with device+simulator slices —
   can be replicated with `xcodebuild -create-xcframework` over two
   c-archive slices when needed.
3. **`-buildmode=c-shared` — impossible.** Not supported on ios/arm64
   (experiment above), before any App Store dylib-embedding questions.
4. **Pure Go executable + purego/UIKit (`CGO_ENABLED=0`) — impossible
   today.** The Go linker refuses ios/arm64 without external cgo linking,
   and purego explicitly requires cgo on iOS (`is_ios.go`). Even if it
   linked, App Store/simulator packaging (bundle, signing, entitlements)
   goes through Xcode; a hand-assembled `.app` around a Go binary is not a
   viable distribution path. Desktop's NSApplication/AppKit code also does
   not exist on iOS (UIKit differs), so the darwin backend would not carry
   over regardless.

### Where this collides with "Pure Go / zero Cgo"

Honestly: **zero-Cgo does not survive iOS.** Any embeddable Go artifact for
iOS requires cgo + the Apple toolchain at build/link time; that is a Go
toolchain constraint, not a Gouri choice. What does survive:

- All Go source — app code, `pkg/core`, `pkg/ipc`, `pkg/runtime/ios` —
  remains CGO-free and compiles for iOS with `CGO_ENABLED=0` (verified).
- Exactly one file (`mobile/ios/gocore/main.go`) imports `"C"`, contains no
  authored C code, and exists only to declare the 4-function C ABI.
- No C dependencies are vendored; the final link uses Apple system
  libraries only.

Suggested honest wording: "Pure Go source; on iOS, cgo appears only at the
link boundary (one shim file), because Go requires external linking for
ios/arm64." Do not claim zero-Cgo on iOS.

## The `darwin` build-tag trap (integration work, not done here)

`GOOS=ios` also satisfies the `darwin` build constraint, including
`_darwin.go` filename suffixes (verified with a probe package). So in an
iOS build today, 32 non-test files under `pkg/` with `//go:build darwin`
activate — `pkg/runtime/darwin/*` (AppKit), `pkg/runtime/new_darwin.go`
(selects the macOS backend in `runtime.NewApp`), `pkg/protocol/darwin_attach.go`,
and darwin plugin files (clipboard/dialog/tray/…) — and they pull in purego,
which fails to compile with `CGO_ENABLED=0` on iOS and would look for
AppKit classes at runtime with cgo on.

`pkg/runtime/ios` avoids importing any of those, so it compiles today. But
before `runtime.NewApp` or plugins can be used on iOS, one of these must
happen (deliberately **not** done in this track to avoid colliding with the
Android/CLI tracks; needs a coordinated change):

- Mechanical: add `&& !ios` to darwin-tagged files that are macOS-only, add
  `pkg/runtime/new_ios.go`, and exclude `ios` in `new_stub.go`. Touches many
  files other tracks may also touch.
- Structural: split the shared ObjC/purego layer from AppKit specifics so
  genuinely-shared darwin code (WKWebView handling) can serve both macOS
  and iOS. Bigger, but the WKWebView parts of `pkg/runtime/darwin` are
  mostly reusable in principle.

Until then, iOS apps use `pkg/runtime/ios` + `mobile/ios/gocore` directly,
not `pkg/runtime.NewApp`, and desktop plugins are unavailable on iOS.

## Known gaps / unverified

- **Never built with Xcode.** `project.pbxproj` is hand-written; Swift is
  uncompiled; `OTHER_LDFLAGS` (`-framework Security -framework
  CoreFoundation -lresolv`) is the usual Go-on-iOS set but unverified for
  this codebase. First macOS session should expect fix-ups.
- **One slice at a time.** `build-go-core.sh` builds device *or* simulator
  `libgouri.a`; no XCFramework, no lipo. Simulator arm64 slice is
  untested.
- **Emit (Go → JS unsolicited) not wired across the C ABI.** `App.Emit`
  works with a Go-side `Host`; the Swift host cannot register one yet.
  Needs a C callback registration export (`GouriSetEvalCallback`) with
  careful lifetime/threading. Until then `Emit` returns `ErrNoHost` in the
  shipped template instead of dropping events silently.
- **Assets served from the app bundle** (`dist/` folder resource), not from
  Go-embedded `fs.FS`. Needs a `GouriServeAsset` export (bytes + mime +
  ownership) to match desktop embedding and Tauri's model.
- **No shared app entry point.** Desktop apps have `main()` calling
  `runtime.NewApp`; iOS needs a `Register(app)`-style function the shim
  calls. The demo `ping` in gocore marks the spot. Designing that
  convention (so one codebase targets desktop + mobile) is the main API
  decision left, and it touches the CLI/templates.
- **Single window, no plugins, no dev mode** (no `GOURI_DEV_URL` equivalent;
  loading a LAN dev server needs ATS exceptions + scheme-handler bypass),
  no lifecycle forwarding (background/foreground), no deep links, no
  `gouri.conf.json` consumption on iOS (Xcode project is source of truth
  for name/bundle id/version until the CLI generates it).
- Direct-IPC (`/__ipc__/`) fast path disabled; postMessage only.

## Next steps (in order)

1. macOS session: run `build-go-core.sh`, open template in Xcode, fix
   pbxproj/Swift/link issues, get `ping` round trip on simulator + device.
   This is the gate for everything below.
2. Decide the shared `Register` entry-point convention with CLI track;
   wire `gouri ios init/dev/build` to scaffold/build scripts.
3. Coordinated `darwin && !ios` build-tag pass (or ObjC-layer split) so
   `runtime.NewApp` and plugins can target iOS.
4. `GouriSetEvalCallback` for Emit; `GouriServeAsset` for embedded assets;
   XCFramework packaging (device + simulator).
5. Lifecycle/deep-link forwarding, dev-server mode, config → Xcode project
   generation (name, bundle id, version, icons from `gouri.conf.json`).
