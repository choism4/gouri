# Mobile port sequence

Use the source layout and per-file copyright, SPDX and translation headers in
[the draft architecture](https://github.com/choism4/gouri/pull/140). Place translations
under internal/port by crate, with platform-independent logic tested through fake OS calls.
The current sample is disposable. Do not make its message format public.

## Counted scope

These counts use the published crates linked below. Count regular files recursively in
each named directory, with the indicated extension. Include tests inside Rust modules,
exclude sibling integration tests and count template assets as files. Shared files are
listed separately to avoid presenting all macOS code as iOS work.

| Source | Android | iOS |
|---|---|---|
| [tao 0.37.3](https://crates.io/crates/tao/0.37.3) src/platform_impl | 2 .rs | 10 .rs |
| [wry 0.57.4](https://crates.io/crates/wry/0.57.4) src | android has 3 .rs and 8 .kt | wkwebview has 18 .rs including 2 under ios |
| [tauri 2.12.7](https://crates.io/crates/tauri/2.12.7) mobile | 23 .kt in android/src/main and 1 in android-codegen | 8 .swift in ios-api/Sources |
| [tauri-cli 2.12.6](https://crates.io/crates/tauri-cli/2.12.6) src/mobile | 7 .rs | 6 .rs |
| Same CLI, templates/mobile | 40 files | 28 files |

There are also two shared CLI sources (mod.rs and init.rs), tao's platform extensions
and the mobile branches in [runtime-wry 2.12.5](https://crates.io/crates/tauri-runtime-wry/2.12.5)
and Tauri. A file count does not measure function parity. Track every translated
function, cfg branch and exclusion in the common inventory as each slice lands.

## Dependency order

Each row is one PR. Rows with satisfied dependencies may run concurrently. Paths are
relative to the named crate's src unless marked otherwise. Android and Apple work can
proceed independently. Split ownership of shared Rust files by function and cfg, with
one integration PR for common dispatch.

| PR | Needs | Source and work | Exit check |
|---|---|---|---|
| A1 | — | tao platform/android.rs and platform_impl/android/ndk_glue.rs. Generate package-specific JNI exports, JavaVM access, scoped refs and exception mapping. | Foreign callback, attach/detach and release tests |
| I1 | — | tao platform/ios.rs and platform_impl/ios/ffi.rs, mod.rs. Use the CLI Sources main.mm and bindings.h contract with a Go start_app export and native main-thread bootstrap. | Launch and terminate a single UIKit loop |
| A2 | A1 | tao platform_impl/android/mod.rs. Translate the activity registry, looper, window, input, pause/resume and destroy paths. Reuse wry Kotlin Rust.kt and WryActivity.kt with template substitutions. | Recreate twice, reject stale activity references |
| I2 | I1 | tao platform_impl/ios/{event_loop,app_state,scene,view}.rs. Translate scene and legacy app callbacks, wakeups and run-loop ordering. | Resign/foreground per window with and without scenes |
| I3 | I2 | tao platform_impl/ios/{window,monitor,keycode,badge}.rs. Translate screen, input, orientation and window operations. | Rotation and safe area changes on a live window |
| A3 | A2 | wry android/{mod,main_pipe}.rs. Translate proxy registration, WebView creation, UI dispatch and teardown. Reuse RustWebView, RustWebChromeClient, PermissionHelper and Logger Kotlin. | Close one view while another receives work |
| A4 | A3 | wry android/binding.rs. Translate handle_request, ipc, navigation, evaluation and asset loader callbacks. Reuse RustWebViewClient.kt, Ipc.kt and the shrinking rules. | Headers, binary responses, subframe origins and cancellation |
| I4 | I3, shared WebKit | wry wkwebview/ios/{mod,WKWebView}.rs, mobile branches of mod.rs and class/{wry_web_view,wry_web_view_parent}.rs. Translate UIKit view ownership and attachment. | Detach/recreate without leaking a delegate |
| I5 | I4 | wry wkwebview/class/{url_scheme_handler,wry_navigation_delegate,wry_web_view_delegate,wry_web_view_ui_delegate}.rs and mobile branches of download.rs, navigation.rs and class/wry_download_delegate.rs. Reuse shared WebKit implementations. | Stop a scheme task, reject late replies and test navigation |
| R1 | A4, I5, shared runtime | runtime-wry lib.rs and webview.rs, Tauri app.rs and manager/{window,webview}.rs. Translate mobile window events, context access and startup. | Same ordered traces through public window events |
| R2 | R1, shared IPC | Tauri protocol/tauri.rs, ipc/{mod,protocol,channel,authority}.rs and event/{mod,listener,plugin}.rs. Bind existing JS, origin rules, capabilities, channels, callbacks and event IDs. | Run the unchanged reference API page with no fixture adapter |
| P1 | A4, shared plugin contracts | Tauri plugin/mobile.rs Android registration, run_command, responses and channels. Reuse all 24 Tauri Kotlin files including TauriActivity, PluginManager and annotations. | Permission denial, rotation with pending result, duplicate completion |
| P2 | I5, shared plugin contracts | Tauri ios.rs and plugin/mobile.rs iOS half. Map SwiftRs strings and ownership at a narrow ABI, reuse the 8 Swift files including Tauri.swift, Invoke and Channel. | register_plugin, on_webview_created, run_plugin_command and channel round trip |
| P3 | P1, P2, R2 | Tauri plugin/mobile.rs common pending calls, sync/async adapters and cancellation. Share the manager, error model and capability checks. | No blocked UI thread, all pending IDs released on shutdown |

The desktop dependencies are the platform-neutral event, window and WebView types, manager,
protocol/IPC, permission and plugin contracts, the objc bindings and macOS WebKit split.
Coordinate explicit darwin && !ios and linux && !android desktop tags before importing
these packages. Keep shared WebKit methods on darwin where appropriate. No change to
pkg/core/interfaces.go is proposed. Native bootstrap, CLI generation and fixtures can land
before those dependencies.

## CLI track

Use the existing CLI entry in a later integration change. The proposed commands below
are future work. Each line is a separate PR under tauri-cli src/mobile.

1. C1 translates mod.rs and init.rs into target discovery, project metadata and deterministic template rendering. Test repeated generation without overwriting app edits.
2. C2 after C1 implements **gouri android init** from android/{mod,project,check_java_gradle_versions}.rs. Render templates/mobile/android, keep resources, manifest and MainActivity, replace RustPlugin.kt and BuildTask.kt with Go ABI build hooks. Verify SDK, NDK, Gradle and JDK compatibility.
3. C3 after C1 implements **gouri ios init** from ios/{mod,project}.rs. Render templates/mobile/ios including XcodeGen, Podfile, plist, storyboard, entitlements and bindings. Replace the Rust build phase. Check Xcode and SDK selection.
4. C4 after C2 and A4 implements **gouri android dev** from android/{dev,run,android_studio_script}.rs. Device selection, adb reverse, reload, logs and per-ABI rebuilds must survive reconnection.
5. C5 after C3 and I5 implements **gouri ios dev** from ios/{dev,run,xcode_script}.rs. Select simulator or provisioned phone, propagate platform and architecture, forward dev URLs and restart cleanly.
6. C6 after C2 and A4 implements **gouri android build** from android/build.rs. Bundle ABI-specific libraries and assets, split APKs or AAB, apply shrink rules, separate debug signing from release keystore configuration and verify signatures. Keep credentials out of generated projects and logs.
7. C7 after C3 and I5 implements **gouri ios build** from ios/build.rs and signing helpers in ios/mod.rs. Separate simulator app, device archive and IPA export. Match team, bundle ID, certificate, profile, capabilities and entitlements. Test unsigned builds and verify signed archives separately with protected signing infrastructure.

## Official plugin track

At [plugins-workspace v2 commit 31c6cad](https://github.com/tauri-apps/plugins-workspace/tree/31c6cadbe0978e96bb6e4f7a98cba22e03d40feb/plugins)
13 of 30 plugin directories have android or ios subdirectories. Count .kt under
android/src/main and .swift under ios/Sources. Zero means no file in that subtree.
Check build.rs, manifests, permissions, entitlements and package dependencies in each
plugin too. Retain its native implementation and license. Translate the Rust integration
and test the existing JavaScript API. One PR per row after P3 and the respective CLI
project hooks, all independent except where one plugin imports another.

| Plugin | Kotlin | Swift | Rust source under plugin src | Required case |
|---|---:|---:|---|---|
| barcode-scanner | 2 | 3 | mobile.rs | Camera denial and cancellation |
| biometric | 2 | 1 | mobile.rs | Interrupted prompt |
| clipboard-manager | 1 | 1 | mobile.rs | Read/write on foreground |
| deep-link | 1 | 0 | lib.rs | Cold and warm URL delivery |
| dialog | 2 | 2 | mobile.rs | Picker cancellation |
| fs | 1 | 0 | android.rs | Scoped content URI |
| geolocation | 2 | 1 | mobile.rs | Permission and watch cleanup |
| haptics | 5 | 1 | mobile.rs | Unsupported hardware |
| log | 0 | 1 | lib.rs | iOS tauri_log export |
| nfc | 1 | 1 | mobile.rs | Session invalidation |
| notification | 8 | 5 | mobile.rs | Permission and tap resume |
| opener | 1 | 1 | lib.rs | No handler installed |
| shell | 1 | 1 | lib.rs | Allowed and denied open requests |

Camera, biometric, NFC, haptic, notification and signing behavior require device gates
where simulators cannot reproduce the relevant hardware or provisioning.
