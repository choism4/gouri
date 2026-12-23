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

Run `python3 mobile/ownership.py` against the published archives or pass an unpacked
crate directory root. [The ownership index](owners.tsv) assigns one accountable slice
per file, including native trees, CLI templates, cargo-mobile2, shared WebKit and shared
Rust files mentioning mobile targets. A file owner lands the shared contract and delegates
platform functions to the specified adapter PRs. Test assets and desktop-only branches
inside these trees require a recorded disposition, not a second translation. This check
is independent of the architecture ledger. D3 and D4 denote desktop slices 3 and 4.

The inventory includes tao-macros 0.1.4 (A1 JNI symbol generation), tauri-utils
2.10.4 (C1 platform/config, manifest and Swift build helpers, R2 ACL schema)
and tauri-runtime 2.12.4 (R1 runtime, window and webview contracts) from
Tauri 2.12.7 Cargo.lock. C8 owns tauri-plugin 2.8.0 native build hooks from
the pinned plugins workspace Cargo.lock.

## Dependency order

Each row is a PR. Satisfied rows can run concurrently. Paths are relative to crate src
unless marked otherwise. Both platforms can integrate separately.

| PR | Needs | Source and work | Exit check |
|---|---|---|---|
| A1 | — | tao platform/android.rs and platform_impl/android/ndk_glue.rs. Generate package-specific exports in the app's mobile main package. Use typed C wrappers for JNI table calls, scope references and thread attachment, map exceptions and recover callback panics. Track activities and suppress the first resume per ID (ndk_glue.rs 476–487). | Foreign-thread calls, exception and panic tests, recreation and final destroy |
| I1 | — | tao platform/ios.rs and platform_impl/ios/{ffi,mod}.rs. Native main-thread bootstrap through start_app with panic recovery at each C entry. | One UIKit loop. Test signal chaining with a crash reporter here and in A1 before release. |
| K1 | — | Render all eight wry Kotlin files and shrinking rules together using crate build.rs 31–110. WryActivity.kt 36,60 needs RustWebView. | Compile as one library with generated package and library names |
| K2 | K1 | Tauri crate build.rs 282–315 and mobile/android, android-codegen and proguard rules. Render TauriActivity and reuse the Kotlin plugin API. | Compile all 24 Kotlin files with K1 |
| K3 | — | Tauri mobile/ios-api Swift package and crate build.rs iOS linking hooks under K2 file ownership. | Link all eight Swift sources and SwiftRs |
| A2 | A1, K1, D3 | tao platform_impl/android/mod.rs. Bind A1 hooks to the looper, event pipe, window, input and intents. | First resume suppressed, subsequent resume reaches the loop, stale references rejected |
| I2 | I1, D3 | Merge former I2 and I3. Translate platform_impl/ios/{event_loop,app_state,scene,view,window,monitor,keycode,badge}.rs together. view.rs 32 and window.rs 600–612 depend on each other. | Scene and legacy callbacks, rotation, input and safe areas |
| A3 | A2, D4 | wry android/{mod,main_pipe}.rs. Register proxies, construct all K1 objects including both clients and Ipc (main_pipe.rs 267–300), dispatch UI work and release references. Use fake request hooks until A4. | Check creation order and independent teardown |
| A4 | A3 | wry android/binding.rs. Translate request, IPC, navigation, evaluation and asset loader callbacks. Disable the unverified all-frame fallback of Ipc.kt 36–44 when origin checks are unavailable. | Reject subframes and unknown origins, test real requests and cancellation |
| I4 | I2, D4, shared WebKit | wry wkwebview/ios/{mod,WKWebView}.rs, mobile branches of mod.rs and class/{wry_web_view,wry_web_view_parent}.rs. Translate UIKit view ownership and attachment. | Detach/recreate without leaking a delegate |
| I5 | I4 | wry wkwebview/class/{url_scheme_handler,wry_navigation_delegate,wry_web_view_delegate,wry_web_view_ui_delegate}.rs and mobile branches of download.rs, navigation.rs and class/wry_download_delegate.rs. Reuse shared WebKit implementations. | Stop a scheme task, reject late replies and test navigation |
| R1 | D3, D4, shared runtime | Own runtime-wry lib.rs, webview.rs, monitor and window, and Tauri app.rs, manager, window and webview. Land common dispatch with platform hooks. | Fake both adapters |
| R1a | R1, A4, K2 | Android context, startup and event arms of R1 plus Tauri path/android.rs. | Android public lifecycle trace |
| R1i | R1, I5, K3 | UIKit context, startup and event arms of R1. | iOS public lifecycle trace |
| R2 | R1, shared IPC | Tauri protocol, ipc and event trees. Bind JS, capabilities, origins, callbacks and channels. | Shared tests, then run the reference API page with each available adapter |
| P3 | R2, shared plugin contracts | Own Tauri plugin.rs and plugin/mobile.rs common pending calls and cancellation. | No blocked UI thread or duplicate completions |
| P1 | P3, R1a | Android registration, run_command, responses and channels via K2 PluginManager. | Permission denial and rotation with pending result |
| P2 | P3, R1i | Tauri ios.rs and iOS plugin/mobile.rs functions. Map SwiftRs ownership to K3 commands and channels. | Registration and channel round trip |

The desktop dependencies are the platform-neutral event, window and WebView types, manager,
protocol/IPC, permission and plugin contracts, the objc bindings and macOS WebKit split.
Coordinate explicit darwin && !ios and linux && !android desktop tags before importing
these packages. Keep shared WebKit methods on darwin where appropriate. No change to
pkg/core/interfaces.go is proposed. Native bootstrap, CLI generation and fixtures can land
before those dependencies.

## CLI track

Use the existing CLI entry in a later integration change. The proposed commands below
are future work. Each line is a separate PR under tauri-cli src/mobile.

First port cargo-mobile2 0.22.5 as distinct PRs. The CLI imports it on 23 lines in
src/mobile. M1 owns shared target, project, device, doctor, environment and templating
modules including embedded resources. Test configuration against CLI fixtures. M2 and M3
follow M1 independently for src/android and src/apple respectively. Test device selection,
ABI and SDK mapping and generated build commands. Retire Rust-only tool checks explicitly.

1. C1 after M1 uses cargo-mobile2 config, environment, options, OS and reserved name helpers. It owns tauri-macros 2.7.6 src/mobile.rs 75–90 (android_binding! and start_app), tauri-build 2.7.6 src/mobile.rs (manifest hooks) and translates mod.rs and init.rs into target discovery, project metadata and deterministic template rendering. Test repeated generation without overwriting app edits.
2. C2 after C1, M2 and K2 implements **gouri android init** from android/{mod,project,check_java_gradle_versions}.rs. Render templates/mobile/android, keep resources, manifest and MainActivity, replace RustPlugin.kt and BuildTask.kt with Go ABI build hooks. Set 16 KiB ELF alignment for both supported ABIs. Verify SDK, NDK, Gradle and JDK compatibility.
3. C3 after C1 and M3 implements **gouri ios init** from ios/{mod,project}.rs. Render templates/mobile/ios including XcodeGen, Podfile, plist, storyboard, entitlements and bindings. Replace the Rust build phase. Check Xcode and SDK selection.
4. C4 after C2 and A4 implements **gouri android dev** from android/{dev,run,android_studio_script}.rs. Device selection, adb reverse, reload, logs and per-ABI rebuilds must survive reconnection.
5. C5 after C3 and I5 implements **gouri ios dev** from ios/{dev,run,xcode_script}.rs. Select simulator or provisioned phone, propagate platform and architecture, forward dev URLs and restart cleanly.
6. C6 after C2 and A4 implements **gouri android build** from android/build.rs. Bundle ABI-specific libraries and assets, split APKs or AAB, apply shrink rules, separate debug signing from release keystore configuration and verify signatures. Verify LOAD alignment and APK zip alignment on a 16 KiB target. Keep credentials out of generated projects and logs.
7. C7 after C3 and I5 implements **gouri ios build** from ios/build.rs and signing helpers in ios/mod.rs. Separate simulator app, device archive and IPA export. Match team, bundle ID, certificate, profile, capabilities and entitlements. Audit stat, fstat and mach_absolute_time usage and declare applicable approved reasons in PrivacyInfo.xcprivacy before distribution. Test unsigned builds and verify signed archives separately with protected signing infrastructure.

8. C8 after C1, K2 and K3 owns plugin generators and native plugin templates. Compile the generated examples with K2 or K3.

## Official plugin track

At [plugins-workspace v2 commit 31c6cad](https://github.com/tauri-apps/plugins-workspace/tree/31c6cadbe0978e96bb6e4f7a98cba22e03d40feb/plugins)
13 of 30 plugin directories have android or ios subdirectories. Count .kt under
android/src/main and .swift under ios/Sources. Zero means no file in that subtree.
Check build.rs, manifests, permissions, entitlements and package dependencies in each
plugin too. Retain its native implementation and license. Translate the Rust integration
and test the existing JavaScript API. One PR per row after P1 for Android or P2 for iOS and the respective CLI
project hooks, all independent except where one plugin imports another.

| Plugin | Kotlin | Swift | Rust source under plugin src | Required case |
|---|---:|---:|---|---|
| barcode-scanner | 2 | 3 | mobile.rs | Camera denial and cancellation |
| biometric | 2 | 1 | mobile.rs | Interrupted prompt |
| clipboard-manager | 1 | 1 | mobile.rs | Read/write on foreground |
| deep-link | 1 | 0 | lib.rs | Cold and warm URL delivery |
| dialog | 2 | 2 | mobile.rs | Picker cancellation |
| fs | 1 | 0 | android.rs and ios.rs | Scoped content URI |
| geolocation | 2 | 1 | mobile.rs | Permission and watch cleanup |
| haptics | 5 | 1 | mobile.rs | Unsupported hardware |
| log | 0 | 1 | lib.rs | iOS tauri_log export |
| nfc | 1 | 1 | mobile.rs | Session invalidation |
| notification | 8 | 5 | mobile.rs | Permission and tap resume |
| opener | 1 | 1 | lib.rs | No handler installed |
| shell | 1 | 1 | lib.rs | Allowed and denied open requests |

Camera, biometric, NFC, haptic, notification and signing behavior require device gates
where simulators cannot reproduce the relevant hardware or provisioning.
