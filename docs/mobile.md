# Gouri on Mobile (iOS & Android) — Design Draft

> **Status: design draft, not a support promise (2026-12-18).**
> Gouri's verified targets today are desktop only: macOS, Windows, and Linux,
> all built with `CGO_ENABLED=0`. Nothing in this document means iOS or Android
> works yet. Command names, directory layouts, and APIs below are proposals
> unless explicitly described as existing desktop behavior. This draft exists
> so the mobile work lands as one coherent design instead of three ad-hoc
> ports, and so the places where mobile breaks Gouri's desktop invariants are
> named up front rather than discovered later.

## Goals

1. **Same frontend, same Go backend.** A Gouri app's web UI and its
   `Bind`/`BindStruct` commands, `pkg/ipc` router, capability policy, and
   `gouri://` protocol handling should carry over to iOS and Android without a
   rewrite. That is the whole point: the Tauri-migration story
   ("keep your frontend, replace the backend") should also hold for mobile.
2. **System WebView, no bundled engine.** `WKWebView` on iOS, the Android
   system WebView on Android — the same bet Tauri v2 and desktop Gouri make.
3. **Mirror Tauri v2's shape where it is proven.** Generated native projects,
   `init`/`dev`/`build` CLI verbs per platform, capability-gated plugins with
   optional Swift/Kotlin native parts. Developers migrating from Tauri should
   recognize the workflow; we do not need a novel one.
4. **Keep the desktop invariants intact.** Desktop stays `CGO_ENABLED=0`,
   zero `import "C"`, locked `pkg/core` contracts, binary payloads off JSON.
   Mobile gets a narrow, explicitly-scoped exception (see
   [Where Pure Go breaks](#where-pure-go-breaks)) instead of quietly
   weakening the desktop rules.

Non-goals for the first mobile release: feature parity with every desktop
plugin, mobile-only plugins (biometrics, NFC, barcode scanning, …), a
self-updater (app stores own updates on mobile), and background execution
beyond what the OS gives a foreground WebView app.

## The reference model: Tauri v2 mobile

Tauri v2 ships mobile as part of the stable 2.0 line. The architecture that
matters for us:

- **Generated native projects.** `tauri android init` creates a Gradle/Kotlin
  project under `src-tauri/gen/android`; `tauri ios init` creates an
  Xcode/Swift project under `src-tauri/gen/apple`. These are generated once,
  then owned and committed by the app developer — signing settings, icons,
  `Info.plist`, and `AndroidManifest.xml` live there and are edited there.
  They are not disposable build output.
- **The core is a library, not an executable.** The Rust crate is compiled as
  a library and embedded in the native project (a build phase in Xcode
  invokes the CLI to compile Rust; on Android the result is a `.so` reached
  through JNI). The native shell owns the process and the app lifecycle; the
  core is called into.
- **One shared entry point.** `#[cfg_attr(mobile, tauri::mobile_entry_point)]`
  on the shared `run()` function makes the same code the desktop `main` and
  the function the mobile shell invokes. Desktop-only and mobile-only code
  split with `cfg(desktop)` / `cfg(mobile)`.
- **CLI verbs per platform.** `tauri android|ios init|dev|build` (plus `run`
  for production mode on a device). `android build` produces APKs/AABs
  (`--apk` / `--aab`); `ios build` produces an IPA and can open Xcode
  (`--open`) or select an export method (App Store Connect, TestFlight-style
  release testing, debugging). All iOS commands require a macOS host.
- **Prerequisites are heavy and unavoidable.** Android needs Android Studio
  with SDK Platform, Platform-Tools, Build-Tools, Command-line Tools, and the
  NDK (side by side), plus `JAVA_HOME`/`ANDROID_HOME`/`NDK_HOME`. iOS needs
  full Xcode (not just Command Line Tools) on macOS, and an Apple Developer
  Program enrollment for device installs and distribution.
- **Plugins can carry native mobile code.** A plugin is a Rust crate plus,
  optionally, a Kotlin Android library (a class extending
  `app.tauri.plugin.Plugin`, methods annotated `@Command`) and/or a Swift
  package (a `Plugin` subclass, `@objc` methods taking an `Invoke`). Rust
  calls into them via `PluginHandle`; JS can also reach them as
  `plugin:<name>|<command>`. The template splits `desktop.rs` / `mobile.rs`
  implementations.
- **Permissions are two-layered.** Tauri's own capability system
  (permissions + scopes attached to windows/WebViews, with an optional
  `platforms` array such as `["iOS", "android"]` so mobile-only plugin
  permissions don't break desktop) gates what the frontend may invoke. On top
  of that, the OS layer still applies: `Info.plist` usage descriptions and
  entitlements on iOS, `AndroidManifest.xml` permissions and runtime
  permission requests on Android. A capability grant without the OS
  declaration fails at runtime, and vice versa.
- **Not everything is portable.** Official plugins are a mix of
  desktop+mobile, desktop-only (e.g. the updater), and mobile-only. Tauri
  itself is candid that mobile feature parity is incomplete.

Sources for this section are listed under [References](#references).

## Proposed Gouri architecture

### Mapping table

| Concern | Tauri v2 | Gouri desktop (today) | Gouri mobile (proposed) |
| --- | --- | --- | --- |
| Native project | `src-tauri/gen/apple` (Xcode/Swift), `src-tauri/gen/android` (Gradle/Kotlin) | none; Go binary + bundle | `gen/apple`, `gen/android` next to `gouri.conf.json`, generated by `gouri ios|android init`, committed to VCS |
| Core artifact | Rust library embedded in native project | `CGO_ENABLED=0` executable | Go library: `-buildmode=c-archive` (`.a`) on iOS, `-buildmode=c-shared` (`.so`) on Android |
| Process/lifecycle owner | Native shell | Go `main()` | Swift/Kotlin shell; Go is called into |
| Entry point | `mobile_entry_point` on shared `run()` | `package main` | Shared app constructor; thin generated mobile entry package with `//export` shims |
| WebView | `WKWebView` / Android system WebView | `WKWebView` / WebView2 / WebKitGTK via purego/syscall | `WKWebView` / Android system WebView, owned by the shell |
| IPC transport | Tauri IPC over WebView bridge | `pkg/ipc` router + `bridge.js` | Same router/policy/`bridge.js`; transport swapped (`WKScriptMessageHandler`, Android JS interface / `WebMessagePort`) |
| Custom scheme | `tauri://`-style asset protocol | `gouri://` via `pkg/protocol` | `gouri://` via `WKURLSchemeHandler` (iOS) and request interception (Android) |
| Plugins | Rust crate + optional Swift/Kotlin | Go packages in `pkg/plugin` | Go package + optional Swift/Kotlin native part, registered in a manifest the CLI reads at `init`/`build` |
| Permission gate | Capabilities (permissions/scopes/platforms) | `IPCPolicy` + capability files | Same, plus OS layer (`Info.plist`, entitlements, manifest, runtime requests) |
| CLI | `tauri android\|ios init\|dev\|build\|run` | `gouri init\|dev\|build\|migrate` | Add `gouri android\|ios init\|dev\|build` mirroring Tauri's verbs and flags where sensible |
| Signing/distribution | Xcode signing + App Store; keystore + AAB/APK to Google Play | DMG/NSIS/MSI/deb/AppImage, Minisign updater | IPA via Xcode export; AAB/APK via Gradle; no self-updater |

### Project layout (proposed)

```text
my-app/
├── gouri.conf.json        # identifier, version, windows, bundle config
├── main.go                # desktop entry; calls the shared app constructor
├── app/                   # importable package: Bind/BindStruct, plugins, setup
├── dist/                  # built frontend (frontendDist)
└── gen/
    ├── apple/             # Xcode project (Swift shell), generated, committed
    └── android/           # Gradle project (Kotlin shell), generated, committed
```

Two deliberate choices here:

- **`gen/` sits next to `gouri.conf.json`, not in a `src-gouri/` folder.**
  Gouri apps have no `src-tauri` equivalent; the app directory already is the
  backend. Inventing a wrapper directory only to mimic Tauri's path would
  break existing layouts for no benefit.
- **`gen/` is committed and developer-owned after `init`,** exactly like
  Tauri's. Signing identities, provisioning, manifest permissions, and
  `Info.plist` entries are edited there. That creates an upgrade problem
  Tauri also has: when a new Gouri version changes the template, `init` must
  not silently overwrite developer edits. Proposed rule: `init` refuses to
  overwrite an existing `gen/<platform>` unless `--force` is passed, and the
  release notes call out template changes that require a manual merge or a
  re-init. A smarter three-way merge is future work, not a launch blocker —
  but it must be documented, not discovered.

### Entry point inversion

This is the deepest structural change. On desktop, Go owns the process:
`main()` builds the app and blocks in the run loop. On mobile, the OS and the
native shell own the process; Go is a library the shell calls.

Consequences:

- **User app code must be importable.** A `package main` cannot be imported
  by the generated mobile entry package, and `-buildmode=c-archive` /
  `c-shared` still require a `package main` with `//export` functions and an
  (empty) `main`. So the convention becomes: app setup lives in an importable
  package (e.g. `app.New()` returning the configured Gouri app), desktop
  `main.go` is a thin wrapper, and the CLI generates an equally thin mobile
  entry package that imports the same `app` package. `gouri init` and
  `gouri migrate` codegen must emit this shape; existing desktop-only apps
  keep working unchanged until they opt into mobile.
- **The exported C ABI stays tiny.** Proposed surface: start (with config and
  asset location), handle one IPC message, register the evaluate-JS callback,
  lifecycle notifications (pause/resume/destroy, deep-link/open-URL), and
  shutdown. Everything else — routing, policy, plugins, protocol — stays in
  ordinary Go behind that seam. A small ABI is what keeps the cgo exception
  small (below).
- **Lifecycle is the shell's.** Foreground/background, memory warnings,
  activity recreation on Android, and scene lifecycle on iOS arrive as
  callbacks into Go, not as a run loop Go controls. Desktop concepts with no
  mobile meaning (tray, global shortcuts, autostart, single-instance,
  window decorations) must degrade to explicit "unsupported on this platform"
  errors or documented no-ops per plugin — never silent success.

### WebView, assets, and IPC

- The **shell owns the WebView** (Swift `WKWebView`, Kotlin `WebView`); Go
  owns IPC routing, capability policy, plugin logic, and `gouri://` asset /
  binary serving via the existing `pkg/ipc` and `pkg/protocol`. This split is
  the natural one for an embedded library and avoids reimplementing
  UIKit/Android view management from Go.
- **Bridge injection** reuses `bridge.js` and the tauri-compat shim unchanged;
  only the transport underneath changes (`WKScriptMessageHandler` on iOS; a
  JavaScript interface or `WebMessagePort` on Android). Capability checks
  (`IPCPolicy`, per-window/per-origin rules) must run in Go at dispatch time
  exactly as on desktop — the shell is a courier, not a policy layer.
- **Binary payloads stay off JSON** (desktop invariant #3). On iOS,
  `WKURLSchemeHandler` can stream `gouri://` responses including range
  requests. On Android, the JS-interface channel is string-based, so binary
  must go through request interception (`shouldInterceptRequest` or
  `WebViewAssetLoader`-style serving) so `fetch` sees real bytes. Whether
  range streaming parity is achievable on Android's interception path is an
  open question to settle in the spike, not an assumption.
- **Dev mode** mirrors Tauri: `gouri android|ios dev` runs the frontend dev
  server, points the WebView at it (the device/emulator needs a reachable
  host address, Tauri's `TAURI_DEV_HOST` problem), and rebuilds/redeploys the
  Go library on change. Hot-reloading Go code inside a running mobile process
  is not on the table; expect a redeploy loop, slower than desktop's
  sub-second smoke test. Say so in the docs instead of implying parity.

### Plugins and permissions

- A mobile-capable plugin is a Go package plus, only when it needs OS APIs Go
  cannot reach, a Swift and/or Kotlin part — the same shape as Tauri's
  crate + Swift package / Kotlin library. The CLI needs a plugin manifest
  (name, commands, native parts, required OS permissions) so `init`/`build`
  can wire native code into `gen/` and merge permission declarations.
- **Two permission layers, both required** (as in Tauri):
  1. Gouri capabilities: which commands this window/origin may invoke,
     scoped how, on which platforms. Capability files gain a `platforms`
     field so a mobile-only permission doesn't break desktop builds and a
     desktop-only plugin (tray, updater, …) is denied — visibly — on mobile.
  2. OS permissions: `Info.plist` usage-description strings and entitlements
     on iOS; `AndroidManifest.xml` `<uses-permission>` plus runtime requests
     on Android. The plugin manifest should declare what it needs so the CLI
     can generate these entries at `init` time and warn when a capability
     grants a command whose OS permission is missing.
- Existing desktop plugins get an honest per-plugin mobile status
  (works / degraded / unsupported) in the docs as each is ported. Until a
  plugin is ported, invoking it on mobile returns an unsupported-platform
  error. The updater is permanently desktop-only; stores handle mobile
  updates.

### Signing and distribution

Nothing here is Gouri-specific invention; it is the standard platform cost,
and the CLI's job is to drive Xcode/Gradle correctly and fail with readable
errors:

- **iOS:** macOS + Xcode required to build at all. Distribution requires
  Apple Developer Program enrollment (Tauri's signing guide notes US$99/year
  at time of writing), a registered bundle identifier matching
  `gouri.conf.json`'s `identifier`, a signing certificate, and a provisioning
  profile — automatically managed by Xcode or supplied manually (CI uses an
  App Store Connect API key). `gouri ios build` should produce an IPA and
  support export for App Store Connect / TestFlight / debugging, plus
  `--open` to hand off to Xcode, mirroring Tauri.
- **Android:** release AAB/APK must be signed with an upload key from a Java
  keystore, configured in the Gradle project (`keystore.properties` +
  signing config in `gen/android`), with Play App Signing on Google's side.
  `gouri android build --aab` for Google Play, `--apk` for direct installs.
  A Play Console developer account is required to publish; the first upload
  is manual.
- **Versioning:** derive store versions from `gouri.conf.json` the way Tauri
  derives `versionCode` / `CFBundleVersion` from `version`, with explicit
  overrides (`bundle.android.versionCode`, `bundle.iOS.bundleVersion`
  equivalents). Exact formula is a decision to record before first release,
  because store version codes are effectively irreversible.
- **Minimum OS versions** are also a recorded decision, not an inheritance:
  Tauri's Android floor is API 24 (Android 7.0) by default. Gouri should pick
  its floors deliberately (Go runtime support, WebView versions in the wild,
  store requirements) and document them.

## Where Pure Go breaks

Desktop Gouri's headline invariant is `CGO_ENABLED=0`: no `import "C"`, no C
toolchain, enforced by `CONTRIBUTING.md` and Gate 1. Mobile cannot honor it
literally:

- **iOS:** Go supports `-buildmode=c-archive` (static `.a`) for iOS, not
  `c-shared`. Building it requires `CGO_ENABLED=1` and Xcode's clang, for the
  device (`arm64`) and each simulator slice separately.
- **Android:** Go supports `-buildmode=c-shared` (`.so`), but cgo needs the
  NDK's per-ABI clang as `CC`/`CXX`. The Kotlin shell reaches Go through JNI.
- **Exported entry points** (`//export`) are a cgo feature. There is no
  pure-Go way to be a library a Swift/Kotlin shell links against.
- **`gomobile bind`** is the alternative: it generates Java/ObjC bindings and
  packages an AAR / XCFramework. It is also cgo underneath, restricts the
  bindable type surface, and adds a generated-code dependency. Proposed
  direction: direct `c-archive`/`c-shared` with a small hand-written shim
  (closest to Tauri's model, full control of the ABI), keeping `gomobile` as
  a spike fallback if the hand-written JNI/ObjC seam proves painful. Either
  way, cgo is present; the choice is about surface area, not purity.

Proposed scoping of the exception, so it stays an exception:

1. Only a dedicated mobile bridge package (e.g. `pkg/mobile/bridge`) may use
   `import "C"`, and only under `ios`/`android` build tags. It contains the
   `//export` shims and nothing else — no business logic, no plugin code.
2. `pkg/core`, `pkg/ipc`, `pkg/protocol`, `pkg/plugin`, and user app code
   remain Pure Go and compile for mobile unchanged where platform APIs allow.
3. Desktop builds and Gate 1 keep the zero-cgo check, extended with an
   explicit allowlist for the bridge package that only activates for mobile
   `GOOS` values. `CONTRIBUTING.md`'s invariant #1 gets amended in the same
   PR that introduces the bridge — wording along the lines of
   "Zero Cgo on desktop; on mobile, cgo is confined to the generated-entry
   link shim" — rather than being silently violated.
4. Marketing copy follows suit: "Pure Go core, zero-cgo desktop; mobile links
   through a thin cgo shim and the platform toolchain (Xcode / Android
   Studio + NDK) is required." The desktop claim "no Xcode needed" must never
   be repeated for mobile.

Two build-tag hazards to handle before any mobile code compiles:

- `GOOS=ios` also satisfies the `darwin` build constraint, so existing
  `*_darwin.go` files and `pkg/runtime/darwin` (AppKit) would be pulled into
  iOS builds. They need `darwin && !ios` guards (or the reverse split).
- `GOOS=android` also satisfies the `linux` build constraint, so
  `*_linux.go` files (GTK/WebKitGTK) would be pulled into Android builds.
  They need `linux && !android` guards.

Both are mechanical, but they touch many files; do them as their own
reviewable change with desktop gates green before/after.

## Roadmap

Each phase has an exit criterion; a phase is not "done" because code exists.

0. **Spike (Android first).** Android is cheaper to validate: emulator, no
   signing wall, `c-shared` path is the simpler of the two. Prove: Kotlin
   shell + WebView + Go `.so` + one IPC round trip + `gouri://` asset load,
   using the smoke app. Also answer the Android binary/range question.
   *Exit: recorded demo + measured build/redeploy loop times.*
1. **Scaffolding.** `gouri android init` / `gouri ios init` generate `gen/`
   from templates; shared app-constructor convention lands in `gouri init`
   and `gouri migrate` codegen; build-tag guards for `darwin`/`linux` files.
   *Exit: a fresh app inits both platforms; desktop gates unchanged.*
2. **WebView + assets + dev loop.** Shell-owned WebView, `gouri://` serving,
   dev-server mode with reachable host, `gouri android|ios dev` redeploy
   loop. *Exit: smoke app runs on Android emulator and iOS simulator from
   the CLI, frontend HMR working.*
3. **IPC + capabilities.** `bridge.js` transport swap, `IPCPolicy` enforced
   at dispatch, capability `platforms` field, unsupported-plugin errors.
   *Exit: IPC conformance tests pass on both mobile targets; a denied
   command is denied on mobile exactly as on desktop.*
4. **Plugins + OS permissions.** Plugin manifest, Swift/Kotlin native parts,
   generated `Info.plist`/manifest entries, port the portable built-ins
   (fs, dialog, clipboard, notification, opener, os, path, log, store, sql,
   http, deep-link) with per-plugin status documented.
   *Exit: each ported plugin has a device/emulator test; unported ones fail
   loudly.*
5. **Signing, stores, CI.** IPA/AAB/APK release builds, signing config,
   version derivation, store submission docs, CI jobs (macOS runner for iOS,
   emulator tests for Android), template-upgrade policy.
   *Exit: a sample app is installable from TestFlight and a Play internal
   track, built by CI from a clean checkout.*

Order within phases can flex; the Android-first spike and the
signing-last ordering should not. Signing/store work before IPC parity would
polish the wrong end.

## Current limitations (honest list)

- **Mobile does not work today.** Desktop v0.4.x only; this document is the
  design, not a changelog.
- **Toolchain weight returns.** Xcode / Android Studio + NDK are required for
  mobile builds, and iOS builds require macOS. The desktop "no native
  toolchain" advantage does not transfer; what transfers is Go compile speed
  and the shared `GOCACHE` for the Go parts.
- **Redeploy loop will be slower than desktop.** No sub-second mobile smoke
  test is promised; emulator/simulator boot and Gradle/Xcode builds dominate.
- **Binary streaming parity on Android is unproven** (see IPC section).
- **Plugin parity will lag.** Desktop-only plugins stay desktop-only;
  mobile-only plugins (biometrics, NFC, barcode, haptics, geolocation) are
  future work, not launch scope.
- **Store review is a real gate.** App Store / Play policies (privacy
  declarations, permission justifications, WebView-app rules) apply to Gouri
  apps as to any app; Gouri cannot waive them.
- **Template upgrades are manual** until a merge strategy exists (see layout
  section).

## Licensing and attribution

Tauri's code is dual-licensed **MIT OR Apache-2.0** ("MIT or MIT/Apache 2.0
where applicable", per the Tauri repository README; the repo carries both
`LICENSE-MIT` and `LICENSE-APACHE-2.0`). Gouri itself is MIT. What that means
for this work:

- **Architecture and workflow ideas** — generated native projects,
  `init`/`dev`/`build` verbs, capability-gated plugins, a library-embedded
  core — are not Tauri code. Reimplementing the same structure in Go/Swift/
  Kotlin from the public documentation does not by itself trigger license
  obligations. (This is a practical summary, not legal advice.)
- **Copied or adapted expression does.** If template files, Swift/Kotlin
  plugin scaffolding, Gradle/Xcode project files, or code snippets are taken
  from Tauri's repositories (the CLI templates live in the Tauri monorepo
  under `crates/tauri-cli/templates/`, mobile plugin sources under
  `crates/tauri/mobile/`), the license terms attach to those parts:
  - Under **MIT**: retain the copyright notice and permission notice in all
    copies or substantial portions.
  - Under **Apache-2.0**: include a copy of the license, mark modified files
    as changed, retain copyright/patent/trademark/attribution notices, and
    reproduce any `NOTICE` file contents in the distribution.
  - Dual licensing means we may choose either for a given component.
    **Proposed default: elect MIT** for anything adapted from Tauri, since
    Gouri is already MIT and MIT's single obligation (keep the notices) is
    the easiest to satisfy correctly — e.g. a `THIRD_PARTY_NOTICES` file
    plus retained headers in adapted template files.
- **Check per component, not per brand.** "Where applicable" matters:
  individual crates, the plugins workspace, `create-tauri-app`, and template
  dependencies (Gradle wrapper, CocoaPods/SwiftPM packages, AndroidX, …) each
  carry their own licenses. Anything vendored into Gouri's templates needs
  its license identified and its notices preserved; generated `gen/`
  projects inherit whatever the templates contain, so template hygiene is
  also a favor to every Gouri app developer.
- **Trademarks and logos are not covered.** Tauri's logo is CC-BY-NC-ND, and
  neither MIT nor Apache-2.0 grants trademark rights. Gouri must not use
  Tauri's logo or imply endorsement. Nominative references ("migrate from
  Tauri", "Tauri-compatible capability files") describe compatibility and
  are the intended usage.
- **Keep a provenance log.** For each mobile template/scaffold file, record
  whether it was written from scratch, informed by Tauri's structure, or
  adapted from Tauri source (with the source path and elected license).
  That log is what makes the notices above auditable instead of aspirational.

## Open decisions

1. Direct `c-archive`/`c-shared` shim vs `gomobile bind` (proposed: direct).
2. `gen/` location and template-upgrade policy (proposed: app-root `gen/`,
   committed, `--force` to overwrite).
3. Minimum iOS / Android versions, and store version-code derivation.
4. Plugin manifest format and how native Swift/Kotlin parts are packaged
   (SwiftPM vs Xcode project; Gradle library modules).
5. Whether capability files adopt Tauri's exact `platforms` vocabulary
   (`iOS`, `android`, …) for migration compatibility (proposed: yes).
6. Exact wording of the amended zero-cgo invariant and the mobile marketing
   claim, approved before the first mobile PR merges.

## References

Tauri v2 (official documentation and repository):

- CLI reference (`android`/`ios` `init`/`dev`/`build`/`run`):
  https://tauri.app/reference/cli/
- Developing mobile apps (dev server, `--open`, Web Inspector):
  https://tauri.app/develop/#opening-the-web-inspector
- Capabilities and platform targeting:
  https://tauri.app/security/capabilities/
- Plugin development and mobile (Swift/Kotlin) plugins:
  https://tauri.app/develop/plugins/ and
  https://tauri.app/develop/plugins/develop-mobile/
- Distribution overview: https://tauri.app/distribute/
- iOS code signing: https://tauri.app/distribute/sign/ios/
- App Store distribution: https://tauri.app/distribute/app-store/
- Android code signing: https://tauri.app/distribute/sign/android/
- Google Play distribution: https://tauri.app/distribute/google-play/
- Tauri repository (license: MIT or MIT/Apache-2.0 where applicable; logo
  CC-BY-NC-ND): https://github.com/tauri-apps/tauri
- Apache License 2.0 text (redistribution conditions):
  https://opensource.org/license/apache-2.0

Go on mobile:

- Building Go for Android (`c-shared` + NDK clang) and iOS (`c-archive` only,
  Xcode clang, per-slice builds):
  https://mushaheed.me/blog/6_building-go-for-mobile-with-dart-build-hooks
