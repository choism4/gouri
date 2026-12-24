# Baseline Sample Application (`mobile/sample-app`)

This package is the Go sample application on top of `internal/port/tauri` and `internal/port/tauriruntimewry`, mirroring `mobile/reference/src/lib.rs` and `mobile/reference/tauri.conf.json`:

- Commands: `echo` (on Android runs `EvalWithCallback("6 * 7", ...)` and logs `eval-42` or `FAIL`, emits `"pulse"` with payload `42`, returns `value`) and `report` (`PASS hello/42 tall`, `PASS hello/42 wide`, or `FAIL`).
- Window lifecycle: `WindowEventSuspended` -> `pause`, `WindowEventResumed` -> `resume`.
- Android exit path: `RunEventOpened` with `https://example.org/close` calls `handle.Exit(0)`, which routes through `tauri.Context.FinishActivity` (`finishAffinity` on the Android UI thread); terminal `RunEventExit` logs `closed`.
- Log output: Android writes tag `Probe` at level `4` (`ANDROID_LOG_INFO`) via `__android_log_write`; iOS appends to `$HOME/Documents/probe.log`.
- Plugins: PR #291 (`choism4/mobile-sample-plugin`) owns the shared `EchoPlugin` (`mobile/plugin_gouri_{android,ios}.go` under build tag `mobileplugin`). This package intentionally does not add a second plugin sample.

## Required Native Exports

- Android (`org.example.baseline`): all 24 symbols from `taurimacros.AndroidBindingExports("org_example", "baseline")` (22 in `android_jni.c`, 2 `PluginManager` callbacks in `android.go`). No external `-DJNI_PREFIX` flag is required.
- iOS: `start_app` (checked by `internal/port/tauricli/mobile/ios/xcode_script.go`), plus `gouri_event`, `GouriPluginReply`, and `GouriChannelData` in `ios.go`.

## Build Notes

- Host unit tests & vet: `CGO_ENABLED=0 go test -p 2 -count=1 ./mobile/sample-app`
- Android (`arm64` / `x86_64`): `CGO_ENABLED=1 GOOS=android GOARCH={arm64,amd64} CC=<ndk-clang> CGO_LDFLAGS="-Wl,-z,max-page-size=16384" go build -p 2 -buildmode=c-shared -o libbaseline.so ./mobile/sample-app`
- iOS (`arm64` simulator / device): `CGO_ENABLED=1 GOOS=ios GOARCH=arm64` with `xcrun --sdk {iphonesimulator,iphoneos} clang` (`-buildmode=c-archive`).

## Lifetime Review Checklist (for second reader)

1. **Activity recreation (`android.go`)**:
   - `onDestroy` routes through `glue.DestroyCallback` with `isChangingConfigurations` and `IsSameObject`; stale callbacks log `stale-ignored` and never touch the replacement activity.
   - `onStart`/`onResume`/`onPause`/`onStop`/`onWindowFocusChanged` check `glue.MatchActivity` via `IsSameObject` before forwarding.
   - `onWebviewDestroy` routes through `views.DestroyObserved` with `isChangingConfigurations` and `IsSameObject`, ignoring `w.ErrGone` after pipe teardown.
   - `globals` counts every `NewGlobalRef`/`DeleteGlobalRef` pair; inspect `globals-<n>` after destroy.
2. **Thread & JNI local frame lifetimes (`android.go`)**:
   - `withEnv` calls `runtime.LockOSThread()`, attaches foreign threads with `AttachCurrentThreadAsDaemon`, pushes a 32-slot local frame (`PushLocalFrame`/`PopLocalFrame`), and detaches before returning.
   - `SampleDispatch`, `SampleWebBinding`, and `SampleWebDestroy` borrow `JNIEnv` only inside the callback frame and never retain local refs across calls.
   - `Java_app_tauri_plugin_PluginManager_{handlePluginResponse,sendChannelData}` lock the OS thread, copy UTF-16 via `GetStringRegion` before returning to the JVM, and recover panics at the CGO boundary.
3. **Callbacks after teardown / exit**:
   - `SampleWebReady` returns `0` on error or panic so `ALooper` unregisters the fd, then calls `views.Shutdown(e)` and closes both pipe ends.
   - `finishActivity` posts `finishAffinity` via `RunOnAndroidContext` and logs `FAIL` if the view is already `nil` or the callback is dropped.
   - `appHandle` in `runSampleApp` is assigned during `Setup` and immediately after `b.Build` before `RunReturn` begins; verify no command runs before `appHandle` is non-nil.
   - `gouri_event` in `ios.go` ignores events when `loop == nil` and wraps dispatch in `ios.GuardCallback` with `runtime.LockOSThread()`.
   - `GouriPluginReply` / `GouriChannelData` recover panics at the CGO boundary; `recordIOS` closes `probe.log` on every call.
4. **iOS ObjC non-ARC retention (`ios_host.m`)**:
   - Compiled with `-fno-objc-arc`.
   - `SampleUIWindow` (`becomeKeyWindow`/`resignKeyWindow`) and `draw`/`layout`/`scaleView` retain/release `self` around `gouri_event`.
   - `gouri_Retain` / `gouri_Release` transfer ownership explicitly to `ios.EventLoop`.
