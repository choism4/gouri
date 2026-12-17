// Package android is the Android runtime backend for Gouri.
//
// # Why a child process
//
// Android has no C WebView API: the WebView is a Java/Kotlin class, so some
// Java-side host is unavoidable (Tauri v2 ships a Kotlin/Gradle project for
// the same reason). The question is only how the Go core is embedded in it:
//
//   - gomobile bind (AAR) and -buildmode=c-shared (.so + JNI) both require
//     CGO_ENABLED=1 and an Android NDK clang. Verified with Go 1.25.5:
//     "GOOS=android CGO_ENABLED=0 go build -buildmode=c-shared" fails with
//     "-buildmode=c-shared requires external (cgo) linking, but cgo is not
//     enabled", and c-archive is not supported on android/arm64 at all.
//     Either route breaks Gouri's CGO_ENABLED=0 principle at build time and
//     adds generated C/JNI glue (plus golang.org/x/mobile for gomobile).
//   - The desktop trick does not transfer either: ebitengine/purego's
//     Android port is implemented on top of runtime/cgo, so
//     "GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build ./pkg/runtime/"
//     fails inside purego (undefined: cgo.Dlopen). Note GOOS=android implies
//     the "linux" build tag, so today that command also drags in the Linux
//     GTK/WebKitGTK backend; see mobile/android/README.md.
//   - A pure Go PIE executable does cross-compile with CGO_ENABLED=0:
//     "GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build -buildmode=pie"
//     produces an aarch64 ELF with interpreter /system/bin/linker64.
//     (Plain -buildmode=exe fails on android/arm64; PIE is required.)
//
// So the Android backend keeps the principle intact: the Go core is a
// CGO_ENABLED=0 PIE binary packaged in the APK as
// jniLibs/<abi>/libgouri_core.so (the only location an app may exec from on
// modern Android, with extractNativeLibs enabled), launched by the Kotlin
// host as a child process. Host and core speak newline-delimited JSON over
// the child's stdin/stdout; stderr is drained to Logcat by the host.
//
// The frontend contract is unchanged from desktop: the Kotlin host shims
// window.webkit.messageHandlers.gouri.postMessage onto an
// @JavascriptInterface, so pkg/ipc/bridge.js runs unmodified, and invoke
// replies are delivered as the same __GOURI_INTERNALS__.resolve(...) JS the
// desktop runtimes evaluate. Assets are served by the host from the APK at
// https://gouri.localhost/, an origin pkg/ipc already treats as local.
//
// Status: scaffold. The Go side is host-tested (host_test.go) and
// cross-compiles for android/arm64; the Kotlin/Gradle template in
// mobile/android has not been built or run on a device/emulator yet.
// Exec-from-nativeLibraryDir, Play policy, and process lifecycle on real
// hardware are the first things to verify. If that route is blocked, the
// documented fallback is gomobile bind, accepting CGO_ENABLED=1 + NDK for
// the Android build only.
package android
