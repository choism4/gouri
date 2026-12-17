# Gouri on Android — design + scaffold

Status: **scaffold, not device-verified.** The Go side is host-tested and
cross-compiles; the Kotlin/Gradle template has never been assembled (no
Android SDK/NDK in the dev environment where this was written) or run on a
device/emulator. Everything below that says "verified" was verified by the
commands shown; everything else is explicitly marked as to-verify.

## Decision: Go core as a child process, not gomobile / c-shared

Android has no C WebView API — the WebView is a Java/Kotlin class, so a
Kotlin host project is unavoidable (Tauri v2 ships one for the same
reason). The only question is how the Go core embeds. Experiments with
Go 1.25.5, `CGO_ENABLED=0`:

| Route | Result |
|---|---|
| `go build -buildmode=c-shared` (GOOS=android/arm64) | ❌ `-buildmode=c-shared requires external (cgo) linking, but cgo is not enabled` |
| `go build -buildmode=c-archive` | ❌ `-buildmode=c-archive not supported on android/arm64` |
| gomobile bind (AAR) | ❌ by construction: gobind generates C/JNI glue, builds with `CGO_ENABLED=1` + NDK clang, adds `golang.org/x/mobile` |
| desktop trick (purego dlopen) | ❌ purego's Android port sits on `runtime/cgo`: `GOOS=android CGO_ENABLED=0 go build ./pkg/runtime/` fails with `undefined: cgo.Dlopen` |
| `go build -buildmode=pie` (GOOS=android/arm64) | ✅ aarch64 PIE ELF, interpreter `/system/bin/linker64`, no NDK, `CGO_ENABLED=0` |
| `go build -buildmode=exe` | ❌ fails to link on android/arm64; PIE is required |
| pie for android/arm, amd64, 386 | ❌ `requires external (cgo) linking` — **arm64 is the only CGO-free Android target** |

**Chosen:** the Go core is a `CGO_ENABLED=0` PIE executable packaged as
`jniLibs/arm64-v8a/libgouri_core.so` and launched by the Kotlin host as a
child process. `nativeLibraryDir` is the one app-owned location modern
Android permits exec from (with `extractNativeLibs` + legacy packaging so
the file is really extracted). Host↔core speak newline-delimited JSON over
stdin/stdout; stderr drains to Logcat.

This is the only route that keeps Gouri's Pure Go / `CGO_ENABLED=0`
principle fully intact on Android — no NDK, no generated JNI glue, no new
Go dependencies, same shared-GOCACHE story. The costs, honestly:

- **arm64-v8a only.** Fine for physical devices (≳2017) and Play's 64-bit
  rule; x86_64 emulators cannot run the core. Use an arm64 emulator image
  or a real device for development.
- **Exec-from-nativeLibraryDir must be verified on real hardware** across
  Android versions/OEMs, and Play policy review is a risk to check before
  shipping (shipping an executable named `.so` is a known technique —
  e.g. ffmpeg/yt-dlp wrappers — but it is not the sanctioned path).
- **Process lifecycle is ours to manage**: core crash = invoke stops
  (scaffold logs, does not auto-restart); Activity pause/resume/destroy
  are forwarded as lifecycle messages; no foreground service, so the OS
  may kill the core with the app in background.
- IPC is a pipe, not in-process: JSON per invoke, same payload bridge.js
  already produces. Binary IPC (`gouri://` streaming, `__ipc_res__`) is
  **not** wired yet — the direct-fetch fast path falls back to
  postMessage, which works; large binary payloads go through the base64
  fallback in bridge.js until asset/IPC interception is extended.

**Fallback if the child-process route is blocked** (device policy, Play
review, exec restrictions): gomobile bind. It is strictly less hand-written
JNI than c-shared + a C shim, at the price of `CGO_ENABLED=1` + NDK for the
Android build only, generated Java bindings, and the `x/mobile`
dependency. The Kotlin host and wire protocol in this scaffold are shaped
so that swap only replaces `GoProcess` with AAR calls; the WebView,
bridge shim, and asset serving stay.

## Architecture

```
┌─ APK ─────────────────────────────────────────────────────────────┐
│ MainActivity (Kotlin)                                             │
│   WebView ── https://gouri.localhost/index.html                   │
│     │  assets served by shouldInterceptRequest from APK assets/   │
│     │  bridge.js injected unmodified; SHIM maps                   │
│     │  webkit.messageHandlers.gouri.postMessage                   │
│     ▼  @JavascriptInterface GouriAndroid.postMessage(json)        │
│   GoProcess ── NDJSON over stdin/stdout ──► libgouri_core.so      │
│                                              (Go PIE child proc)  │
│                                                pkg/runtime/android│
│                                                ipc.Router + Bind  │
└───────────────────────────────────────────────────────────────────┘
```

- Frontend contract unchanged from desktop: same `bridge.js`, same
  `__GOURI_INTERNALS__.invoke/resolve`, same `core.InvokeHandler` /
  `BindStruct` on the Go side. Origin `https://gouri.localhost` is
  already in `pkg/ipc`'s local-origin list.
- The core sends `{"type":"ready","initScripts":[...]}` (bridge + user
  scripts) before reading input; the host loads the frontend only after
  ready, so injection can't race first paint. Injection is in
  `onPageStarted`, not true document-start — frontend code must wait for
  `window.__GOURI_INTERNALS__` (bundled `index.html` shows the pattern).
  `androidx.webkit` `addDocumentStartJavaScript` + `WebViewAssetLoader`
  is the first upgrade; the scaffold deliberately has zero dependencies.
- Wire messages: `invoke`/`lifecycle`/`ping` host→core;
  `ready`/`eval`/`window`/`pong` core→host. See
  `pkg/runtime/android/host.go`. Invokes run concurrently; replies are
  serialized but not ordered. EOF/destroy drains in-flight invokes
  (bounded 2s) before exit.

## What exists

Go (`pkg/runtime/android/`, platform-neutral + one android-tagged file):

- `doc.go` — decision record (short form of this file)
- `host.go` — `Host` implementing `core.App` over the NDJSON protocol
- `app_android.go` — `//go:build android` `NewApp` entry point
- `host_test.go` — full invoke round-trip, error paths, emit, lifecycle

Template (`mobile/android/`): Gradle project (AGP 8.5.2, Kotlin 2.0.20,
compileSdk/targetSdk 34, minSdk 26, arm64-v8a only), `MainActivity.kt`
(WebView + asset serving + bridge shim), `GoProcess.kt` (child process +
NDJSON), demo `assets/index.html`, `example-go/main.go` (ping backend),
`build-go.sh` (cross-compile core into `jniLibs/`).

No existing files were modified. In particular `pkg/runtime`'s factory is
**not** wired for Android yet (see below), so apps use
`pkg/runtime/android` directly from their `main` package, as
`example-go` does.

## Verified (Go 1.25.5, linux/amd64 host)

- `go vet` + `go test ./pkg/runtime/android/` — pass (invoke round-trip
  with the exact bridge.js payload shape, unknown-command and handler
  errors resolve instead of killing the loop, emit, window eval,
  ping/pong, lifecycle/destroy, EOF).
- `./build-go.sh` — produces `libgouri_core.so`, 5,308,769 bytes stripped
  (example ping app incl. embedded bridge/Tauri-internals scripts),
  `ELF 64-bit LSB pie executable, ARM aarch64, interpreter
  /system/bin/linker64`.
- `GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build ./pkg/runtime/android/`
  — pass. `./pkg/core/` and `./pkg/ipc/` also cross-compile clean.
- Desktop protocol smoke: piping invoke/ping/destroy NDJSON into
  `go run ./mobile/android/example-go` returns ready, pong, and
  `eval` with `__GOURI_INTERNALS__.resolve({"id":"req_1","ok":true,
  "data":"pong: hello"})`.

## Not verified / blocked

- **APK assembly and on-device behavior: not done.** No Android SDK, NDK,
  Java, Gradle, or kotlinc in this environment; Kotlin was written but
  not compiled. First person with Android Studio: generate the wrapper
  (`gradle wrapper --gradle-version 8.9`; jar/scripts are not committed),
  `./build-go.sh`, `./gradlew assembleDebug`, install on an arm64 device,
  tap through the ping demo. Expect at least small Kotlin/Gradle fixes.
- Exec of the core from `nativeLibraryDir` on real Android versions/OEMs,
  SELinux denials, Play policy — unknown until device testing.
- `GOOS=android go build ./...` **fails today**: android implies the
  `linux` build tag, so `pkg/runtime` selects `new_linux.go` and the
  GTK/WebKitGTK backend, and `pkg/plugin`/`pkg/protocol` pull their
  `*_linux.go` files, all ending in purego's cgo requirement. Failing
  packages: `pkg/runtime`, `pkg/runtime/linux`, `pkg/protocol`,
  `pkg/plugin` and most `pkg/plugin/*`. This scaffold avoids touching
  those files (other tracks own them); the fix is mechanical —
  `linux && !android` guards on the linux-tagged files, a
  `pkg/runtime/new_android.go` wiring the factory to
  `pkg/runtime/android`, and `!android` in `new_stub.go` — but it must be
  coordinated, since the same pattern presumably applies to iOS/darwin.

## Next steps (in order)

1. Device smoke test (above). This gates everything else: if exec is
   blocked, pivot to the gomobile fallback before building more.
2. Build-tag cleanup + factory wiring so `runtime.NewApp` works on
   Android and `GOOS=android go build ./...` is green in CI.
3. `gouri build --target android` in the CLI: generate/sync this template
   from `gouri.conf.json` (identifier → applicationId, productName,
   version), copy frontend dist into `assets/`, run `build-go.sh`,
   invoke Gradle. (CLI is another track's territory; not touched here.)
4. androidx.webkit: document-start injection + WebViewAssetLoader;
   remove the frontend's bridge-ready wait.
5. Binary IPC + `asset://` protocol through `shouldInterceptRequest`
   forwarding to the core; deep links, notifications, and other plugins
   as Kotlin-side implementations behind the same invoke commands.
6. Core crash restart policy, background/foreground service decision,
   signing/release pipeline, Play policy check.
