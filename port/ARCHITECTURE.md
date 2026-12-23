# Port architecture

How tao, wry, tauri-runtime-wry, muda, tray-icon and the parts of tauri above them become Go.
The rules here were tried on one slice first: tao's Windows window state, in
[`internal/port/tao/platform_impl/windows`](../internal/port/tao/platform_impl/windows).

## Goal and limits

- A reviewer can open an upstream file and its Go file side by side and compare them function by
  function. That beats idiomatic structure whenever the two conflict.
- `CGO_ENABLED=0` on macOS, Windows and Linux. System calls go through `syscall` and purego.
- `pkg/core/interfaces.go` does not change. Nothing found so far needs it to.
- `main` works after every pull request, and the public Go and JavaScript API keeps working.

## Package layout

Upstream paths are kept, including `platform_impl`, so the Go path follows from the Rust path.

| Upstream | Go package |
|---|---|
| `tao/src/*.rs` | `internal/port/tao` |
| `tao/src/platform_impl/windows/*.rs` | `internal/port/tao/platform_impl/windows` |
| `tao/src/platform_impl/{macos,linux}/*.rs` | `internal/port/tao/platform_impl/{macos,linux}` |
| `wry/src/*.rs` | `internal/port/wry` |
| `wry/src/{webview2,wkwebview,webkitgtk}/*.rs` | `internal/port/wry/{webview2,wkwebview,webkitgtk}` |
| `muda/src/…`, `tray-icon/src/…` | `internal/port/muda/…`, `internal/port/trayicon/…` |
| `tauri-runtime-wry/src/*.rs` | `internal/port/runtimewry` |
| app, manager, window, webview, ipc, menu, tray of `tauri` | `internal/port/tauri/…` |
| the `windows` and `webview2-com` crates | `internal/port/sys/win32`, `internal/port/sys/webview2` |
| `objc2` and its framework crates | `internal/port/sys/objc` |

One Rust file is one Go file with the same name (`window_state.rs` → `window_state.go`). A Rust
file too long for one Go file is split as `window.go`, `window_create.go`, never merged with
another. `internal/` keeps the translation out of the public API; `pkg/runtime/{darwin,windows,linux}`
stay the public packages and end up as adapters.

Every translated file starts with the upstream copyright and SPDX lines and
`Translated from <crate> <version>, src/<file>.`, and says what part is missing. Each crate
directory carries the upstream license text. Code that is not in upstream says so where it stands.

### Build tags

The operating system calls of a package are behind one interface (`win32` in the slice) with a
real implementation in a tagged file. The logic has no build tag. This is what lets a test on any
machine check the exact order of the native calls, without opening a window.

| Code | Constraint |
|---|---|
| Windows calls | `//go:build windows` |
| macOS calls | `//go:build darwin && !ios` |
| Linux desktop calls | `//go:build linux && !android` |
| shared logic | none, and no import of a tagged package |

`GOOS=ios` also satisfies `darwin`, and `GOOS=android` also satisfies `linux`, both in build tags
and in `_darwin.go` / `_linux.go` file names. So new files use neither suffix without the explicit
exclusion. The existing `pkg/runtime/{darwin,linux}` files do not exclude mobile yet; the split
slices below add it. Code that iOS and macOS share upstream (much of `wkwebview`) goes into files
tagged `darwin`, with the AppKit half in separate `darwin && !ios` files, as upstream does with
`cfg(target_os = "macos")`.

## From Rust to Go

### Types

| Rust | Go |
|---|---|
| `snake_case` method, `CamelCase` type | same name in Go case, exported only if another package uses it |
| fieldless enum | typed integer constants in upstream order |
| enum with data, closed set, matched often | interface with an unexported marker method and one struct per variant; type switch with a `default` that reports an unknown variant |
| enum with data, two or three variants, compared | struct with a documented invariant (`Fullscreen`), plus an `equal` method |
| `Option<T>` | pointer for structs, `(T, bool)` for lookups; zero value only if upstream's `None` is not distinguishable anyway |
| `Result<T, E>` | `(T, error)`; an ignored result (`let _ =`) stays ignored |
| `bitflags!` | unsigned integer type with the same bit values and `Contains`, `Intersects`, `Set` |
| trait used for dispatch | interface declared where it is consumed |
| trait used as an extension (`WindowExtWindows`) | plain methods |
| generic event type `T` | dropped; the user event is always the runtime's message type |
| `as` casts from float | explicit rounding and saturation; Go leaves out-of-range conversions undefined |
| `unwrap`, `expect`, `assert!` on system results | error returned or logged; see Panics |
| `#[cfg(feature)]` | the features tauri enables by default are translated; others are not-applicable |

### Ownership and Drop

Go has no destructors, and finalizers run late on another thread, so they are never used for native
objects. A type with a `Drop` implementation gets a `close` method with the same steps in the same
order. The owner calls it on the owning thread, exactly once, from the place where upstream drops
the value. A Rust guard value (`ImeContext`, a lock) becomes `defer`.

### Locks and reentrancy

Native calls can call back into the window procedure or a delegate before they return.

- Upstream's `Arc<Mutex<State>>` becomes a struct with its own mutex.
- No lock is held across a call that can send messages or call a delegate. Upstream drops the guard
  explicitly in these places (`WindowState::set_window_flags`); keep the unlock in the same spot.
- Go mutexes, like parking_lot's, are not reentrant: a missed case is a deadlock, not a race. The
  fake operating system in tests sends the same messages back, so a missed unlock hangs the test.
- State that only the main thread touches needs no mutex but says so in a comment.

### Threads and the event loop

- AppKit, Win32 windows, WebView2 and GTK objects belong to one thread. The runtime locks it in
  `init` with `runtime.LockOSThread`.
- `EventLoopThreadExecutor::execute_in_thread` is a hook: run now when on the owning thread,
  otherwise hand over. Translated code never starts a goroutine that touches native objects.
- Upstream collects events in an ordered queue (`event_loop/runner.rs`, `app_state.rs`) and calls the
  application between native callbacks. Gouri calls handlers inside them. The event loop slices
  introduce the queue; until then new code must not add handlers called from inside a callback.
- **The port does not assume that Go owns the process entry point or the main thread.** The event
  loop gets an explicit `attach` entry besides `run`, as the thread and its loop belong to the host on
  iOS and Android. `init` time locking and `os.Exit` stay in the desktop adapters, not in translated code.

### Callbacks

- `syscall.NewCallback` and `purego.NewCallback` slots are never freed and there are about 2000 of
  them. Create one per signature at package level and find the object from the handle or `self`.
  Never create one per window or per call.
- Only integer and pointer arguments work in `syscall.NewCallback`. Check the argument and result
  classes of every Objective-C method against purego before translating it.
- Objective-C classes are registered once. A Go value is found from `self` through a map, removed in
  `dealloc` or at close, not through a pointer stored in an ivar.
- Every Objective-C callback body and every main-thread closure runs in an autorelease pool that is
  pushed and popped on the same thread.

### Memory

- The Go collector does not see references held by native code. Anything native keeps longer than
  the call lives in a Go map or in `runtime.Pinner` until native releases it.
- A Go pointer becomes a `uintptr` only inside the argument list of the call. Helpers that take
  `uintptr` arguments need `//go:uintptrescapes` (`comSyscall`), because a callback during the call can
  grow and move the goroutine stack while native code still writes to the old address.
- Never store a `uintptr` that came from a Go pointer.
- Bytes from native memory are copied before the callback returns, unless native ownership is
  retained explicitly.

### COM

- `AddRef` and `Release` follow the `windows` crate: a getter returns an owned reference, storing a
  clone adds one, dropping releases. Each `clone()` in Rust is one `AddRef` in Go.
- A Go object implementing a COM interface starts with a pointer to a static vtable, keeps its own
  count, and stays in a live map until the count reaches zero.
- `QueryInterface` answers exactly the interfaces upstream implements.

### Objective-C

- `Retained<T>` is an owned reference: `Retain` for values from getters, nothing for `alloc`/`new`/`copy`,
  one `Release` at the point of drop.
- `Weak<T>` becomes a map lookup that can fail, not a stored pointer.
- `MainThreadMarker` becomes the `OnMain` suffix.

### Struct layout

- Structs passed by pointer are declared field by field, with a size test (`TestStructSizes`) and offset
  tests when they have pointers.
- Structs passed by value depend on the architecture. On Windows amd64 anything other than 1, 2, 4 or
  8 bytes goes by hidden pointer; on arm64 up to 16 bytes go in two registers (`PutBounds` has both). On
  macOS purego handles structs, but `NSRect` results differ between arm64 and amd64
  (`objc_msgSend_stret`). Each new signature gets a test on both architectures.

### Panics

- A Go panic must not unwind through a native frame: it would crash the process or corrupt the
  native stack. Every callback recovers, logs, and returns the value that means "not handled".
- Upstream catches panics in the window procedure and raises them again from the event loop. The
  loop slices do the same.
- Where upstream panics on a failed system call, Go returns or logs an error and restores the state
  from before the call. That is a deliberate difference and is written at the function.

## What stays and what goes

| Gouri today | Decision |
|---|---|
| `pkg/core`, `pkg/ipc`, `pkg/plugin` command names and payloads | stay; they are the public API |
| `pkg/runtime/darwin/objc`, COM and WebView2 bindings in `com_layout.go`, `com_windows.go` | stay, moved to `internal/port/sys` |
| `pkg/runtime/<os>` `App` and `Window` types and exported methods | stay as adapters |
| window, event loop and frame code inside them | replaced file by file by the tao slices |
| web view creation, handlers and custom schemes | replaced by the wry slices |
| menus and tray in `pkg/runtime` and `pkg/plugin/{menu,tray}` | replaced by one muda and one tray-icon port behind the same plugins |
| direct IPC and binary responses | stay; upstream has no equivalent |
| Linux web view media loopback and similar Gouri-only workarounds | stay until their slice shows whether they are still needed |

### Swapping one module

1. **Translate.** New files under `internal/port`, upstream tests, call-order tests. Nothing uses them.
   Rows become `divergent` with "Translated and unit tested; the runtime does not call it yet."
2. **Swap.** The adapter creates the translated object and forwards to it, and the code it replaces is
   deleted in the same pull request. There is no switch between old and new: two owners of one
   native state is exactly the kind of bug the port removes. All writers of a state move together (in
   the first slice: style bits, show state and fullscreen).
3. **Prove.** A CI test compares what the operating system reports before and after. Only then does
   the evidence become `live`.

Small slices do all three at once. A swap that breaks a Gate 4 test is reverted, not patched.

Shared files make swaps collide, translations do not. So any number of translation slices can run at
once, but only one swap per system and crate at a time.

## Slices

`T` translates, `S` also swaps. One row is one pull request.

| # | Slice | Upstream | Needs |
|---|---|---|---|
| 0 | **done here:** window state, styles, fullscreen, placement (S) | tao windows `window_state`, parts of `window`, `event_loop` | |
| 1 | Split `pkg/runtime/windows` into window, web view and adapter files; move COM and WebView2 bindings to `sys` (moves only) | | 0 |
| 2 | The same for `pkg/runtime/darwin`, with `!ios` tags | | |
| 3 | tao shared types: `event`, `event_loop`, `window` attributes, `monitor`, `icon`, `error` (T) | tao `src/*.rs` | |
| 4 | wry shared types and `inject_initialization_scripts`, `permissions`, `custom_protocol_workaround` (T) | wry `src/*.rs` | |
| W1 | Window creation, size limits, position, monitors, DPI, undecorated shadow (S) | tao windows `window`, `monitor`, `dpi`, `util` | 1, 3 |
| W2 | Event queue, exit, session end, taskbar restart, focus, theme (S) | tao windows `event_loop`, `runner`, `dark_mode` | W1 |
| W3 | WebView2 container window, environment, settings, theme, DevTools (S) | wry `webview2/mod` first half | 1, 4 |
| W4 | WebView2 handlers: permission, new window, download, custom protocol, cookies, zoom, print (S) | wry `webview2/mod` second half | W3 |
| W5 | Resize border of undecorated windows (S) | runtime-wry `undecorated_resizing` | W1, W3 |
| W6 | Keyboard, IME, cursor, dragging (S) | tao windows `keyboard*`, `keycode`, `ime` | W2 |
| M1 | Window and window delegate: creation, fullscreen in all modes, maximize, size limits (S) | tao macos `window`, `window_delegate`, `monitor`, `util` | 2, 3 |
| M2 | App state, observers, event queue, delegate, exit, Dock (S) | tao macos `app_state`, `observer`, `event_loop`, `app_delegate`, `dock` | M1 |
| M3 | WKWebView configuration, element fullscreen, scripts, custom protocol (S) | wry `wkwebview/mod`, `url_scheme_handler` | 2, 4 |
| M4 | WKWebView delegates: popups, permission, downloads, navigation, parent view keys, mouse buttons (S) | the rest of wry `wkwebview` | M3 |
| M5 | View, keyboard, IME, cursor (S) | tao macos `view`, `event`, `keycode` | M2 |
| U1 | Menu: shared types, accelerators (T), then Windows (S), then macOS (S): three pull requests | muda | 1 for Windows, 2 for macOS |
| U2 | Tray: Windows (S), macOS (S): two pull requests | tray-icon | U1 |
| R1 | Runtime messages and window events (S) | runtime-wry `lib` | W2, M2, W4, M4 |
| R2 | App and manager: exit requests, more than one web view per window, on-page-load order (S) | tauri | R1 |
| L… | Linux in the same order | tao, wry `linux` / `webkitgtk`, muda and tray-icon `gtk` / `ksni` | R1 for the shared part, nothing for translation |

Four workers without shared files:

| | Lane A: Windows window | Lane B: Windows web view | Lane C: macOS window | Lane D: macOS web view |
|---|---|---|---|---|
| Round 1 | 1 | 4 | 2 | 3 |
| Round 2 | W1 | W3 | M1 | M3 |
| Round 3 | W2 | W4 | M2 | M4 |
| Round 4 | W6 | W5 | M5 | U1 shared |
| Round 5 | U1 Windows | R1 | U1 macOS | L translation |

After slices 1 and 2, lanes A and B edit different files of `pkg/runtime/windows`, and C and D of
`pkg/runtime/darwin`. Ledger rows live in one file per upstream file, so lanes do not meet there.

## Open pull requests

Read, not changed. The JavaScript modules, plugin commands and Gate 4 tests in these are written
against the public API and survive the port. The native parts are the kind of per-symptom code the
port replaces.

| Pull request | Worth keeping | Superseded by |
|---|---|---|
| #80 maximum size and constraints | plugin commands, compat module, tests | native part: W1, M1 |
| #81 monitors | `main` already has monitor commands; compare the tests, then close | W1, M1 for the native part |
| #82 attention, focused window, close event | commands, compat module, tests | native part: W2, M2 |
| #83 cursor | commands, compat module, tests | native part: W6, M5; the Windows clip and hide rules are already translated in slice 0 |
| #84 resize drag | commands, tests; the macOS part, as tao has no resize drag there | Windows part: W6 |
| #85 theme | commands, tests | native part: W2, M2 |
| #87 background color | color parsing, commands, tests | native part: W3, M3 |
| #92 shadow, title bar style, simple fullscreen | commands, compat events, tests | native part: W1, M1 |
| #94 app show, hide, Dock, exit | commands, tests | native part: M2; `exit` also needs R2 |
| #96 fullscreen on a monitor | command, tests | native part: slice 0 already takes a monitor on Windows; M1 on macOS. It also contains flag and monitor code `main` already has |
| #99, #103 image, clipboard image | all; outside the ported crates | |
| #90, #97, #100, #102, #105, #106, #107, #108 | all; plugins, outside the ported crates | |
| #109, #110, #111, #112, #113 installers | all; tauri-bundler, not part of this port | |
| #115 compat refactor, #116 dev watch, #117 Gate 4 retry | all | |
| #68 gofmt | redo last; it touches files the slices move | |
| #126 mobile scaffold | its findings on iOS linking and build tags, and the native templates | see below |

## Mobile

Not ported now. The enumeration covers the iOS and Android entries of the same crates, all
`unreviewed`, so the size is known. The rules above keep the way open: explicit `!ios` and
`!android`, no Go-owned main thread in translated code, and no desktop package imported by shared
logic.

#126 recorded one hard limit: Go links `ios/arm64` only with an external linker and cgo, and purego
needs cgo there. Go source for iOS can stay free of cgo, but the final link cannot.

Outside a function-by-function translation:

- the Kotlin sources of wry and tauri (activity, web view client, plugin manager) and the Swift
  sources of tauri (plugin API), which the Rust side calls through JNI and C symbols. They would be
  used as they are, with their licenses, not translated to Go;
- the Xcode and Gradle project templates, and the mobile commands of tauri-cli (`init`, `dev`, `build`);
- code signing, provisioning, entitlements, manifests and store packaging;
- the official plugins' mobile halves, each with its own Kotlin or Swift code;
- the iOS link step.

## What cannot be translated directly

| Upstream | Why | Instead |
|---|---|---|
| `Drop` for native handles | no destructors | explicit `close` on the owning thread |
| Panics that cross the event loop | unwinding through native frames | recover in the callback, raise again from the loop |
| `Send` / `Sync`, `MainThreadMarker` | not expressible in Go's type system | `OnMain` names and hooks |
| Callbacks with floating point arguments on Windows | `syscall.NewCallback` does not support them | none needed so far; check per handler |
| `WM_DPICHANGED` giving the app a mutable size | a Go handler gets a value | the handler returns the size it wants |
| Generic user events | one runtime, one type | the runtime's message type |
| raw-window-handle traits | an interface between Rust crates | `NativeHandle` |
| Linked frameworks | no linker without cgo | `purego.Dlopen` at start, with an error when a symbol is missing |
