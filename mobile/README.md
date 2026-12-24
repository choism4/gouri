# In-process mobile foundation

This directory is a standalone ABI and lifecycle experiment. No application API or desktop
runtime imports it. The sample uses one embedded HTML page, one Go main package, one exported
function and two small native hosts. The reference builds the same page with real Tauri.
See [the port sequence](PLAN.md) for the work needed to replace the fixture.

## Decision and build evidence

Use an Android shared library and a static archive in the iOS application. The native host
owns the UI thread in both cases. Keep cgo in the mobile entry package. Desktop builds
continue to use CGO_ENABLED=0. Gate 1 lists the module with cgo off and on for every Go desktop target. It also parses Go imports and #cgo directives and checks native filenames in directories containing any Go source, including custom tags, tests, nested modules and vendor trees. Only mobile-constrained native code is allowed.

These are headless results with Go 1.26.0, purego 0.11.3, NDK 28.2.13676358 and Apple SDK
26.0. The negative probes built an empty main package with cgo disabled. The positive builds
include purego, a callback and the actual exported entry point.

| Target | Empty PIE without cgo | Library with cgo | What linked |
|---|---|---|---|
| android/arm64 | yes | c-shared | AArch64 ELF in debug APK |
| android/amd64 | external link required | c-shared | x86-64 ELF in same APK |
| ios/arm64 device | external link required | c-archive | arm64 Mach-O with Swift host |
| ios/arm64 simulator | same Go target | c-archive | separate arm64 simulator executable |
| ios/amd64 simulator | external link required | c-archive | x86-64 simulator executable |

Both ELF files export Java_org_example_probe_MainActivity_probe. Both iOS arm64 builds use
GOOS=ios. The SDK, target triple and deployment version must also reach clang and the final
Swift link. Do not combine device and simulator arm64 in a single fat archive.

* [Go platform rules](https://github.com/golang/go/blob/go1.26.0/src/internal/platform/supported.go)
  reject c-archive on Android and c-shared on iOS.
  [The linker](https://github.com/golang/go/blob/go1.26.0/src/cmd/link/internal/ld/config.go)
  requires external linking for these library modes. With cgo disabled the empty iOS amd64
  archive probe printed “cannot find runtime/cgo”. An archive alone would not demonstrate
  callable exports. Generating the header and C ABI trampolines via //export also requires cgo.
* [purego](https://github.com/ebitengine/purego/tree/v0.11.3) fails even a package-only
  no-cgo build on both Android targets (dlfcn_android.go calls missing internal/cgo
  Dlopen, Dlsym and Dlclose) and both iOS architectures (is_ios.go deliberately references
  _PUREGO_REQUIRES_CGO_ON_IOS). The Unix callback implementation in syscall_unix.go uses
  a finite process-lifetime table of 2,000 slots. Allocate once. The sample calls its
  uintptr callback through SyscallN with 41 and requires 42. Linking proves availability.
  Only a runtime callback-ok log proves this call shape on that architecture. No arbitrary
  JNI, Objective-C struct ABI or foreign-thread callback compatibility follows from it.
* [PR 126](https://github.com/choism4/gouri/pull/126) avoids the NDK for the arm64 PIE.
  Its ProcessBuilder launches an extracted file from nativeLibraryDir and uses JSON lines,
  two drain threads and a waiter. Process separation isolates Go crashes and signals. It
  adds exec and extraction assumptions, process death and restart policy, pipe backpressure
  and a second lifetime for activity-bound resources. The [Android execution restriction](https://developer.android.com/about/versions/10/behavior-changes-10#execute-permission)
  on writable app home directories alone does not rule out its native-library location.
  That launch path remains untested. It also fails to solve the no-cgo x86-64 emulator
  build. The iOS scaffold already used an archive and four exports. This experiment keeps
  that model with one narrow export.

## Reproduce from this directory

Compared with Tauri, install Go instead of Rust. Android still needs the NDK and iOS still needs Xcode. Only arm64-v8a and x86_64 are supported here. armeabi-v7a and x86 are excluded. Android builds set and verify 16 KiB ELF LOAD alignment before packaging and check both stored libraries and their zip alignment in the APK. A 16 KiB device remains untested.

For Android use Go, JDK 17, Gradle 8.11.1, an Android SDK with platform 35 and NDK clang.
Set ANDROID_HOME and ANDROID_NDK_HOME. For iOS use macOS, full Xcode with the matching
device and simulator SDKs, clang and Swift. These commands only build. Local Apple
outputs are unsigned link checks. CI also compiles the storyboard and signs for simulation.

```sh
CGO_ENABLED=0 go test .
bash build.sh android arm64
bash build.sh android amd64
gradle -p android assembleDebug
for pair in "arm64 iphoneos" "arm64 iphonesimulator" "amd64 iphonesimulator"; do
  bash build.sh ios $pair
  bash ios/link.sh $pair
done
```

For the negative controls use a temporary file containing package main and func main() {}
on separate lines. For each GOOS and GOARCH above run CGO_ENABLED=0 go build with
-buildmode=pie, c-shared and c-archive separately against that file. Also run CGO_ENABLED=0
go build github.com/ebitengine/purego with each target in the repository module.

## Lifetime and safety

[Go runtime startup](https://github.com/golang/go/blob/go1.26.0/src/runtime/proc.go)
initializes packages and skips main.main for libraries. The exported call waits for
initialization. Do not start a second UI loop there or wait in init for the host to call
back. A pinned goroutine is not necessarily the application thread. Android calls arrive
on UI, interception and IPC executor threads. JNI borrows the current JNIEnv only for the
call. No object or Go pointer survives it. The fixed wire strings use the ASCII subset of
modified UTF-8. For arbitrary payloads use explicit byte lengths. Swift and JNI free
each C allocation. UI evaluation runs on the native UI thread. No callback blocks waiting
for work posted back to that same thread.

[Library signal installation](https://github.com/golang/go/blob/go1.26.0/src/runtime/signal_unix.go)
is process-wide. Go treats synchronous faults, SIGPIPE and preemption (SIGURG) specially
and normally leaves other asynchronous handlers alone. Preserve existing handlers and
alternate stacks as described in [os/signal](https://pkg.go.dev/os/signal#hdr-Non_Go_programs_that_call_Go_code).
The Go runtime installs handlers even though the probe registers none itself. Chaining with crash reporters, background execution
limits, memory pressure, process death and restoration need separate tests.

## What the comparison checks

[Actions](../.github/workflows/mobile.yml) generates the reference projects with CLI 2.12.6
from the same [release commit](https://github.com/tauri-apps/tauri/tree/9319e539f34237035cb4693bed9246660bc0a926)
as Tauri 2.12.7 and runtime-wry 2.12.5. The manifest also pins tao 0.37.3 and wry 0.57.4.
Only the reference needs Rust, npm, the generated Gradle or Xcode project and its dependencies.
Android uses an API 35 x86-64 emulator. iOS uses an arm64 simulator and XCTest. Each pair
shares the same virtual device.

Android intercepts http://tauri.localhost/ locally, as WebView maps a custom scheme to
a virtual HTTP origin. Both Android hosts evaluate 6 * 7 and must receive 42.
The Go host also probes a same-origin child and a sandboxed child. See
[A4](A4.md) for the sender checks and WebView requirements. WebKit handles tauri://localhost/ directly. The page invokes echo,
receives a separate pulse event and reports the observed pair with viewport orientation.
Tauri uses its global API, event listener and Rust Emitter. Go uses the fixture's sequential
JSON frames. On iOS its commands are POST requests to ipc://localhost, so WebKit has to deliver the Origin header, the body and the sending frame. This does not exercise the production Tauri IPC wire format, ACLs, plugins,
arbitrary origins or concurrent requests. Never load untrusted pages into this host.

compare.py checks both traces for tall and wide hello/42 reports, pause, resume and a new
successful report in order. It compares normalized transitions and requires a final landscape report. It permits a transient portrait after resume and one initial Go resume. tao ndk_glue.rs suppresses the first resume per activity ID, and the A1 fixture now applies that rule. Logs and screenshots are uploaded per platform. The page activity handles configuration
changes in place. iOS uses application callbacks in the probe. A rotation pass says nothing
about full activity recreation or scene restoration. Emulator and simulator runs cannot
establish physical-device behavior or store readiness.

## Attribution

* Android Ipc.kt adapts [wry 0.57.4](https://crates.io/crates/wry/0.57.4)
  src/android/kotlin/Ipc.kt to require provider-verified senders. MainActivity.kt uses
  the K1 WryActivity and RustWebViewClient. See [wry licenses](licenses/wry).
* Logger.swift comes from tauri 2.12.7 mobile/ios-api/Sources/Tauri with trailing
  whitespace removed. LaunchScreen.storyboard and the reference icon come from
  tauri-cli 2.12.6 templates/mobile (Android mipmap-mdpi/ic_launcher.png).
  The reduced manifest, Gradle module and plist adapt the Android app template and iOS
  project.yml. The reference CLI renders the complete templates. See [Tauri licenses](licenses/tauri),
  identical in both published crates.
* The executable Go fixture, JNI adapter, Swift host and test harness are original.

## Observations from the first paired runs

* [Android API 35, x86-64](https://github.com/choism4/gouri/actions/runs/51251395996/job/158311406917)
  passed with both apps. Go logged an initial resume before the first report. Tauri's
  window trace began with the first report. Both then logged portrait and landscape
  hello/42, pause, resume and eight further successful reports.
* [iPhone 16 Pro simulator, arm64](https://github.com/choism4/gouri/actions/runs/51251395996/job/158311406715)
  captured both apps with the same payloads and six successful reports each after
  resume. That job failed a separate XCTest assertion on Tauri's application frame.
  It remained 402 by 874 in accessibility coordinates despite the rotated screenshot
  and six landscape page reports. Replaying compare.py against the exported logs passed.
  XCTest now checks device orientation and the comparator checks the WebView viewport.
* Both Go logs contained callback-ok. On both platforms a page report arrived after pause
  and before resume. Pause does not prove all web or Go execution stopped immediately.
