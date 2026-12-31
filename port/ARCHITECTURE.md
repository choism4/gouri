# Port architecture

How tao, wry, tauri-runtime-wry, muda, tray-icon and the parts of tauri above them become Go.
The rules here were tried on one slice first: tao's Windows window state, in
[`internal/port/tao/platform_impl/windows`](../internal/port/tao/platform_impl/windows).

## Goal and limits

- A reviewer can open an upstream file and its Go file side by side and compare them function by
  function. That beats idiomatic structure whenever the two conflict.
- `CGO_ENABLED=0` on macOS, Windows and Linux. System calls go through `syscall` and purego.
- `pkg/core/interfaces.go` does not change. Nothing found so far needs it to.
- `main` works after every pull request, and the documented Go and JavaScript API keeps working.
  Exported helpers that were implementation detail may go with the code they served; the pull
  request says so as a breaking change.
- An application behaves as it does on Tauri, also where we would have designed it differently. A
  defect of upstream is matched, listed under [Upstream quirks](#upstream-quirks) and has a test. The
  only reasons to depart are a crash, memory unsafety or a security problem, and one more case: work
  queued for a window that is closed by the time it runs is dropped if it would bring back a window that
  neither the application nor the user can close. See [Departures](#departures-from-upstream).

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
| `tauri-runtime/src/*.rs` | `internal/port/tauriruntime`, one package for its modules |
| `tauri-runtime-wry/src/*.rs` | `internal/port/tauriruntimewry` |
| app, manager, window, webview, ipc, menu, tray of `tauri` | `internal/port/tauri/…` |
| the `windows` and `webview2-com` crates | `internal/port/sys/win32`, `internal/port/sys/webview2` |
| `objc2` and its framework crates | `internal/port/sys/objc` |

One Rust file is one Go file with the same name (`window_state.rs` → `window_state.go`). A Rust
file too long for one Go file is split as `window.go`, `window_create.go`, never merged with
another. `internal/` keeps the translation out of the public API; `pkg/runtime/{darwin,windows,linux}`
stay the public packages. They are thin: the App of all three is `internal/desktopapp.App`, which stands on
`internal/desktopadapter`.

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
exclusion. Code that iOS and macOS share upstream (much of `wkwebview`) goes into files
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
| `std::time::Instant` | `tao.Instant` with `tao.InstantNow`, never `time.Time`: on Windows `time.Now` stands still for up to 15.6 ms, so a short wait that starts again can get the end of the one before. `time.Duration` stays |
| `as` cast from float to integer | truncate toward zero, saturate at the limits of the target type, NaN becomes 0 (`1.9 as i32` is 1). Go leaves out-of-range conversions undefined, so write the saturation out. Do not round: where a value is rounded, upstream does that in a step of its own, as `dpi` does with `f64::round` (half away from zero, `math.Round`) before its cast |
| `unwrap`, `expect`, `assert!` on system results | error returned or logged; see Panics |
| `#[cfg(feature)]` | the features tauri enables by default are translated; others are not-applicable. One exception: `mac-proxy` of wry is the build tag `macos_proxy` |

### Ownership and Drop

Go has no destructors, and finalizers run late on another thread, so they are never used for native
objects. A type with a `Drop` implementation gets a `close` method with the same steps in the same
order. The owner calls it on the owning thread, exactly once, from the place where upstream drops
the value. A Rust guard value (`ImeContext`, a lock) becomes `defer`.

Go copies a struct with `=`, which moves or borrows in Rust, so a closable handle that is passed by value
must not depend on which copy is closed:

- One handle has one release flag, on the heap. Plain copies share it: they are the same handle, and
  closing any of them, or several, releases it once.
- Only `Clone` makes a new handle, with a flag of its own, and adds one to the reference count.
- `Clone` never raises the count from zero, as the object is already being released then. It returns an
  empty handle instead, and the caller checks for that after cloning.
- Where upstream holds a `Weak`, Go holds a weak reference too, not a counted one, and getting the object
  from it can fail.

### Locks and reentrancy

Native calls can call back into the window procedure or a delegate before they return.

- Upstream's `Arc<Mutex<State>>` becomes a struct with its own mutex.
- No lock is held across a call that can send messages or call a delegate. Upstream drops the guard
  explicitly in these places (`WindowState::set_window_flags`); keep the unlock in the same spot.
- Go mutexes, like parking_lot's, are not reentrant: a missed case is a deadlock, not a race. The
  fake operating system in tests sends the same messages back, so a missed unlock hangs the test.
- State that only the main thread touches needs no mutex but says so in a comment.

The application runs in there too: a focus or resize handler may close the window whose method is
still on the stack. In tao this cannot happen, because events are buffered while a handler or a
window operation runs; here it can. So after every native
call that can send a message, call a delegate or run a nested loop:

- Do not use a native object read before it. Hold a reference of your own for as long as you use the
  object, and get it from
  the owner under its lock.
- Look again whether the window is still open before a call that would create, attach or show
  something. A held reference is safe to call but may belong to a closed window.
- If a handler changed the same state meanwhile, its change is the newer one. Do not finish the
  older one over it (`WindowState.SetWindowFlags`, `Window.superseded`).
- Creating a window counts. It can be closed before the constructor returns, and must not be
  registered afterwards.
- A slice has a test that closes the window from inside each operation it adds
  (`TestE2EHookClosesWindow`, `TestDarwinHookClosesWindow`).

**RefCell in the runtime.** tauri-runtime-wry keeps its windows in a `RefCell` and borrows it for a whole
message, native calls included. If the system calls back into the application meanwhile, and the application
into the runtime, Rust panics. `tauriruntimewry` does not refuse such a call with `ErrBusy` as the menu types
do (see Panics), because a command of the runtime has no way to report that, and a real application gets
there: a resize handler that sets the title is enough. Instead:

- A message takes what it needs out of the store (`sharedWindow`, `webviewWrapper`, a snapshot of the
  listeners), and no lock and no other claim is held while tao, wry or the application run.
- A call from inside runs at once and sees the state of that moment.
- After a native call the message looks the window or web view up again before it writes to the store. If it
  is gone or has moved, that is the newer state, and the message ends.

**What is being made has an owner.** In Rust a local owns a new window or web view until it is in the store, so
a panic in `after_window_creation` drops it, and the runtime cannot be dropped inside one of its own calls. In
Go `createWindow` and the like release it in a deferred function unless it was handed over, and `Wry.Close`
from a callback takes effect when the outermost call of the runtime returns.

So the same calls come in the same order wherever upstream does not panic, and where it does, the call goes
through. This also covers the mutexes that upstream holds over such calls and that would hang: the one of the
web contexts while a web view is made, the one of the plugins during an event, and the window ID of a web view
that is moved. The one lock that is left, of the message queue, is never held over a call.

### Threads and the event loop

- AppKit, Win32 windows, WebView2 and GTK objects belong to one thread. The runtime locks it in
  `init` with `runtime.LockOSThread`.
- `EventLoopThreadExecutor::execute_in_thread` is a hook: run now when on the owning thread,
  otherwise hand over. Upstream then returns without waiting. The window slice waits, because its
  methods return the errors that upstream panics with. That is only right for callers that can wait: if
  the owning thread is itself waiting for the caller, both hang. Where that can happen (a worker the
  owner joins, a native callback on another thread), post the function as upstream does and do not
  return a result.
- **A rejected function is an error, not a success.** The loop can end before a function is handed over
  or while it is queued; then it never runs, not even later. The dispatcher returns an error
  (tao's `ErrThreadGone`), and every method that can return an error returns that one.
  Nothing the function should have set may be used, a window it should have made above all.
  Getters without an error return the zero value, and commands without one do nothing.
- Translated code never starts a goroutine that touches native objects.
- **Menu snapshots reach the native side later than upstream.** On Windows and macOS muda's
  `dispatch_on_main_thread` runs the function at once, on the calling thread, despite its name. Here
  `DispatchOnMainThread` hands it to the owner thread. So after a snapshot of a check item is activated,
  the native check mark changes in a later turn, and with the state it has by then. What the last
  snapshot or queued action leaves behind (state, icon, native item) is also released there.
- A window is created and entered in the list of the app in one turn on its thread
  (`createAndRegisterOnMain`), so nothing sees it half registered.
- Upstream collects events in an ordered queue (`event_loop/runner.rs`, `app_state.rs`) and calls the
  application between native callbacks. Gouri calls handlers inside them. The event loop slices
  introduce the queue; until then new code must not add handlers called from inside a callback.
- **The port does not assume that Go owns the process entry point or the main thread.** The event
  loop gets an explicit `attach` entry besides `run`, as the thread and its loop belong to the host on
  iOS and Android. `init` time locking and `os.Exit` stay in the desktop adapters, not in translated code.

### The runtime contract

`internal/port/tauriruntime` has the interfaces between `tauri` and `tauri-runtime-wry`. tauri imports
only this package, and `tauriruntimewry` implements it. What Rust says in types is agreed here. The package
`runtimetest` below it has these rules as a test: `Check` takes any runtime, so `tauriruntimewry` can run it
against its own fakes and against real windows. Its `Fake` is a runtime without a window system that keeps
to the rules, for the tests of what is written against the contract.

**Associated types and generics.** There are no type parameters. The user event is an `any`. The
associated types are the interfaces themselves, so a runtime can be given a window builder of another
one: it checks the type and fails with `InvalidArgumentError`. What is called on the type and not on a
value (`Runtime::new`, `WindowBuilder::new`, `with_config`) is in `RuntimeType`, which tauri holds in
place of the parameter `R`. A generic closure is a `func`, `Into<String>` a `string`. A method that
exists on some systems only exists here on all: elsewhere a command does nothing and returns nil, and
one that has to deliver a value fails with `UnsupportedError`.

**Threads.** The main thread is the one that made the `Runtime`. The methods of `Runtime` belong to it;
handles, proxies and dispatchers may be used from every goroutine.

| Call | On the main thread | From elsewhere |
|---|---|---|
| command, `RunOnMainThread` | runs before it returns, nested in what is running there | queued, does not wait |
| getter, `CreateWindow`, `CreateWebview`, `Reparent` | runs before it returns | queued, waits for the answer |
| `Close` and `Destroy` of a window, `RequestExit`, `SendEvent`, `OnWindowEvent`, `OnWebviewEvent` | queued | queued |

So no lock may be held by a caller on the main thread that a handler takes too, and the main thread must
not wait for a goroutine that calls a getter. A command on a window or webview that is gone does nothing
and returns nil; a getter fails with `FailedToReceiveMessageError`.

Go does not tell when a closure is dropped, and upstream relies on it: whoever waits for a sender in the
closure gets an error. So `WithWebview` and `RunOnAndroidContext` take a second function, `dropped`. Exactly one
of the two is called, `dropped` also when the call returns an error. It runs on whichever goroutine gives the
closure up, perhaps before the call returns, and must not wait for another one.

**Closing and moving.** A webview is closed when `Close` returns on the main thread. A window is gone from
the moment its close is approved or `Destroy` has its turn: from then on commands do nothing and getters
fail, also in the handlers of `WindowEventDestroyed`, the last event, which comes in a later turn. Its
entry stays until that event has been delivered, with its listeners and webviews, and as upstream what needs
only the entry goes on until then:

| Between the approved close and `WindowEventDestroyed` | |
|---|---|
| another `Close` | asks the listeners and the callback again, with no effect on the window |
| an event of one of its webviews | is delivered |
| `Reparent` of a webview out of the window | works, and the webview lives on |
| `Reparent` into it, `CreateWebview` | fail as for an unknown window |

`CreateWebview` in a window that is unknown or closed fails with `WindowNotFoundError` from the `Runtime`, and
with `FailedToReceiveMessageError` from a handle or dispatcher.

`Reparent` changes the window for every copy of the dispatcher, after the system has moved the webview and
before the main thread does anything else. What the system calls back until then finds the webview in its old
window: it can be used and closed there, and then `Reparent` returns nil. If
it fails with the webview taken from the old window, the webview is closed, so its error has to reach
whoever keeps a window of their own for it. While it waits, tauri-runtime-wry holds the lock that every
method of the dispatcher takes, so a main thread that uses the dispatcher at that moment hangs. A runtime
here must not do that. A dispatcher finds its window or webview by an ID that is never used again, not by the
label.

**Start and end of the loop.** `Run` and `RunReturn` begin with `RunEventReady` and end with `RunEventExit`.
Each `RunIteration` ends with `RunEventExit` too, although the runtime goes on. On Windows and Linux each one
also begins with `RunEventReady`, on macOS only the first, as in tao. Whoever acts on either with
`RunIteration` has to expect it more than once.

**After the loop has ended**, which is when the callback has returned from `RunEventExit`, every call
returns at once: with `FailedToSendMessageError`, or `EventLoopClosedError` from a proxy. A getter still
in the queue gets `FailedToReceiveMessageError`. A queued command is dropped without a word, as the
caller has gone on; only what `ReleaseOnMainThread` has queued still runs. This departs from upstream on the main thread: there the windows live as long as any
handle, and a call goes on to a window whose loop is gone. Go has no such count, so the runtime releases
them and the call fails. `Run`, `RunReturn` and `Close` use up the runtime: after them its methods fail with
`AlreadyUsedError`.

**Ownership.**

- The runtime owns windows and webviews, from their creation until they are closed or the loop ends.
  `DetachedWindow`, `DetachedWebview`, handles, proxies and dispatchers own nothing: a copy is `Clone`,
  there is nothing to close, and they keep nothing alive.
- A native object in `WebviewAttributes` is in a `NativeRef`: one reference, whatever the number of copies.
  The first `Release` or `Take` counts for all. It is released on the thread that its maker names, for
  AppKit, COM and GTK the main thread by way of `ReleaseOnMainThread`, also when a creation fails on a
  worker. The end of the loop does not end the thread: there the release runs at once, whatever the loop
  does, and what is still queued when the loop ends runs then. `RunOnMainThread` is not good enough, as it
  fails after the end. Only a release from another thread after the end has no way to the main thread any
  more. Then the object is left to the end of the process.
- A window builder, `WebviewAttributes`, `PendingWindow` and `PendingWebview` own the native references
  in them. Giving one away (`SetWebview`, `CreateWindow`) gives away the ownership, also when the call
  fails. The receiver calls `Take` first, which works once and takes the webview with its window. Whoever keeps one calls `Close`, which does
  nothing after `Take`, so it can be deferred.
- What a callback gets is borrowed for the call: `RawWindow`, the argument of `WithWebview`, the opener
  of a new window. To keep it, make a reference of its own.
- A sender in an event (`WindowEventCloseRequested`, `RunEventExitRequested`) counts until the event has
  been delivered; later `Send` fails. The first value decides.

**Listeners** are called on the main thread, after the callback of `Run`, and before it for a requested
close. The order among them is not defined, so if one lets a window close and another does not, either may
win. The runtime calls them on a snapshot and without a lock: a listener may register another, which gets
the next event, and may close the window. As upstream, the contract has no way to remove one: it stays
until the window is gone. tauri registers one per window and keeps a registry above it, and that is where
a listener removes itself.

**Nil and zero.** A nil pointer, `func`, `dpi.Position` or `dpi.Size` is Rust's `None`, where the comment of
the method or field says so. Where it does not, nil is `InvalidArgumentError`, not a crash. A method that
cannot return an error does nothing then, and `OnWindowEvent` and `OnWebviewEvent` give out an ID without a
listener. A nil interface or a zero
`DetachedWindow` is no handle and must not be used. A zero struct has the defaults of upstream only if its
comment says so; else there is a `New…` or `Default…` function. Enums are in upstream order, so their zero
value is the first variant and not always the default.

### The application contract

The cyclic part of tauri 2.12.7 lives in one Go package, `internal/port/tauri`. Flatten a
module path by joining its components with underscores. Keep one implementation file per
Rust file. The owners below can work in parallel. Each owns the matching ledger rows and
tests too. A call into an unfinished slice returns `MissingSliceError` naming the module.
For a required interface with no error result, an unimplemented operation panics with that
error. Constructors must fail before handing out a partially usable object.

| Owner | Go files in tauri | Boundary |
|---|---|---|
| Application | lib.go, app.go, plugin.go, manager_mod.go, manager_window.go, manager_webview.go, manager_menu.go, manager_tray.go | Context, Builder, App, AppHandle, Manager, Listener, Emitter, Plugin and all registries |
| Window | window_mod.go, window_plugin.go | Window, WindowMenu, newWindow and windowPlugin |
| Webview | webview_mod.go, webview_webview_window.go, webview_plugin.go | Webview, WebviewWindow, newWebview, buildConfiguredWindow and webviewPlugin |
| Menu | menu_*.go | Menu, MenuEvent, initForWindow and menuPlugin |
| Tray | tray_*.go | TrayIcon as a resources.Resource, TrayIconEvent and trayPlugin |
| App commands | app_plugin.go | appPlugin |
| Command registration | image_plugin.go, path_plugin.go, resources_plugin.go | imagePlugin, pathPlugin and resourcesPlugin adapt the existing leaf commands |

The leaf packages ipc, event, protocol, path, image and resources keep their own files.
Their interfaces point inward through method sets, with no imports of the application.
The adapters above only register commands. Keep each command body in its existing leaf
plugin.go. Scope decisions use ipc.RuntimeAuthority and the protocol scope interfaces.
StateManager stays in state.go. Both event and tauri use taurierr for the error types,
re-exported by aliases in tauri. A Webview implements ipc.Webview and event.WebviewEmitter.
Adapter methods for event.PluginApp accept raw JSON and delegate to Emitter. A plugin
factory returns (*Plugin, error). Its ExtendAPI takes ipc.Invoke and reports whether it
handled the command. The application owns registration order.

**Managers and runtime.** The unexported manager method seals Manager. App, AppHandle,
Window, Webview and WebviewWindow embed managerRef with the same app pointer, their own
target and the appropriate resource table. Use Manage, TryState and ManagedState for the
generic operations. Registry snapshots copy maps, retaining the same handle pointers.
Never hold a registry lock while entering a dispatcher, plugin, script or user closure.
Use pointer identity when checking if a webview is still registered after label reuse.

Judge a request by the committed address of the sending webview. A started navigation
does not change that address. Refuse a direct request missing Origin or the invoke key.
The runtime supplies CommittedSender in the native extensions of every script message.
A known subframe cannot invoke commands. WebKitGTK can report an unknown frame only when
the invoke-key script was installed for the top frame alone.

No system names, with public functions, the frame that asks for something over a custom
scheme. One rule holds for all systems (internal/port/tauri/ipc/document.go):

- The key script draws 128 bits with crypto.getRandomValues in each document and keeps
  the value in its closure. Its first message announces the document: a private prefix of
  this web view, 32 lowercase hexadecimal digits, a colon and location.href. The manager
  puts the prefix in place of `__GOURI_DOCUMENT_PREFIX__` before a runtime sees the script.
- An announcement counts only with what the system says about the message: the main frame
  of this web view, at the origin of the address. On WebKitGTK it is the last committed
  address, which must be equal, and only the first value of a commit counts.
- A request over the scheme carries the value in the header `Gouri-Document`. The manager
  builds the CommittedSender, with the committed address, if the value belongs to the live
  document of exactly that web view. The Origin must agree. A missing, old or foreign value
  gives no sender, and an extension on the request does not count. The channel fetch is
  exempt from the permission list as in Tauri, but not from this.
- Some systems tell about a commit after the first message of its document. A commit and an
  announcement belong together if they name the same address, in either order, and each is
  used once. Every other commit ends the live document, whatever was expected. One gap
  is left: an announcement without a commit, as after a renewed value or a page from the
  page cache, still expects one, and a reload of the same address uses it up. Then the old
  value counts until the new document announces itself, unless the adapter's IsCurrent
  knows better.
- The value ends with the next commit, the next announcement and the web view, whichever
  comes first. A value never counts twice. Channel data that was not fetched goes with it.
- A document gets its first request and its first message when everything that ends with the
  last one has ended, also on another thread.
- A request can overtake the announcement. One with the invoke key and an unknown value
  waits, up to 10 seconds. A request that is refused, or whose document ends, gets an
  answer all the same, with the headers for other origins: the script takes only a failed
  fetch for a broken scheme and then uses the message route until the next document.
- A request whose document is not known gets the status 412, and nothing has run for it.
  The script then draws a new value, announces it and sends the request once more. So a
  document that was ended by mistake, because an older commit was told so late, goes on.
  Nobody else may answer a request that carries a value with 412.
- A page that comes back from the page cache draws a new value on a trusted pageshow.
- The script takes the native post function, fetch and what else handles the prefix or the
  value once at document start, so a page cannot put its own in place. It adds the header
  only to addresses of the scheme. The header is removed before a command sees the request,
  and no value is written to a log or an error.
- On the message route the value ties a message to its document. On WebKitGTK the message
  counts only with the value of the live document (`__TAURI_DOCUMENT__`). Elsewhere the
  system names the frame, and the value only adds the end of the document.

Windows and Android put the key script into subframes too. A document there makes a value of
its own, but the system names the subframe, or does not deliver its announcement at all, so
the value never counts. A custom invoke script must announce its documents and send the
header in the same way.

WebKitGTK still cannot distinguish an earlier document's previously unseen announcement
first delivered after a new commit to exactly the same address. Native adapters must also
check the generation when running work queued for the UI thread.

App owns the main-thread Runtime. AppHandle.RuntimeType supplies the associated constructors
of R and AppHandle.RuntimeHandle supplies the cross-thread operations described above.
Window construction calls AppManager.PrepareWindow on the pending value, then
Menu.PrepareWindowMenuCreationHandler on the manager's Menu field, creates through the
runtime and calls AttachWindow. For an attached webview, call PrepareWebview before
transferring the pending value and AttachWebview after the owning window is registered.
Preparation borrows and mutates in place. The builder closes the pending value if preparation
fails. CreateWindow and CreateWebview consume it even on error. The two attachment methods
call newWindow and newWebview respectively. These constructors set up managerRef and native
dispatch fields. The manager registers callbacks and publishes the handle. Tray creation
records the resource ID with AppManager.Tray.Register.

**Moves and callbacks.** A consuming builder stores its state behind a shared pointer.
Taking that state invalidates all copies, including on a failed build. A consuming setter
returns a fresh owner. Reuse returns an error. Close releases untransferred native values
and clears callbacks once. App.Run and RunReturn consume App. RunIteration borrows it.
Go function values retain captures. Remove a one-shot closure before invoking it and release
unused captures on replacement, failed initialization or shutdown. Plugin OnDrop is explicit.
Native releases follow the runtime contract above. No finalizer decides callback order.
Wrap system failures with the corresponding ErrorKind and cause. Report setup errors
through SetupError. Keep unimplemented calls distinct from successful optional hooks.

### Callbacks

- `syscall.NewCallback` and `purego.NewCallback` slots are never freed and there are 2000 of them.
  Create them once at package level, one per distinct behaviour, and find the object from the handle
  or `self`. Never create one per window or per call.
- One per behaviour, not per signature: a callback is not told which vtable slot or message it was
  called through. Two COM methods with the same signature on the same object need two Go functions.
- `syscall.NewCallback` on Windows amd64 and arm64 takes a function with exactly one result, of the
  size of a pointer and not floating point (`uintptr`), and arguments that are each at most the size
  of a pointer and not floating point. Anything else panics when the callback is created. A larger
  struct arrives as a pointer on amd64. On arm64 that holds only above 16 bytes; up to there it arrives
  in integer registers, so the arguments have to be declared one by one. The exception is a struct of one
  to four fields that are all `float` or all `double`: it arrives in SIMD registers, whatever its size,
  and a callback cannot read it. See Struct layout.
- On Windows a callback runs on a goroutine stack: mostly that of the goroutine whose native call let the
  message in, or a new one if a native thread comes in without Go below it. Windows reports a hardware
  fault, such as a nil pointer, on that same stack, and Go keeps only a small room there. If the report
  does not fit, the process can end before `recover` runs, or memory below the stack is overwritten
  (golang/go#81238). How much it takes depends on the processor and the Go version. It was seen on one
  hosted runner; nothing was measured that would give a safe size, and a large frame of a caller is
  no reserve for what is called later. So `recover` in a callback is for ordinary panics only.
- What protects translated code instead is the rule that it causes no such fault: native code gets
  numbers and not addresses, an address from a message is read only where the system is known to have
  sent it, after a check for zero, and an object is looked up again after anything that can run other
  code. Nothing protects a handler of the application, which runs in the same callback: a nil pointer
  there may end the process. A test with an ordinary panic says nothing about that.
- Check the argument and result classes of every Objective-C method against purego before
  translating it.
- Objective-C classes are registered once. A Go value is found from `self` through a map, removed in
  `dealloc` or at close, not through a pointer stored in an ivar.
- Every Objective-C callback body and every main-thread closure runs in an autorelease pool that is
  pushed and popped on the same thread.

### Memory

- The Go collector does not see references held by native code. There are two ways to let native code
  keep something longer than the call:
  - **An opaque ID.** Give it a number and look the Go value up in a map. Prefer this wherever
    native only hands the value back (`lParam`, a context argument). The ID is not an address, so
    nothing has to be pinned.
  - **A pinned address**, when native reads or calls through the memory itself, as with a COM object
    implemented in Go. A map keeps the value alive but does **not** promise that it stays at its
    address. Pin the object with `runtime.Pinner`, and separately everything it points to that native
    follows, such as the vtable, unless that is a package variable. Keep the `Pinner` itself reachable
    as long, for instance in the live map next to the object: an unreachable `Pinner` unpins. Unpin
    when the last native reference is released, not when Go is done with it.
- A Go pointer becomes a `uintptr` only inside the argument list of the call. Helpers that take
  `uintptr` arguments need `//go:uintptrescapes` (`comSyscall`), because a callback during the call can
  grow and move the goroutine stack while native code still writes to the old address.
- Never store a `uintptr` that came from a Go pointer, except in the native structure of a pinned
  object.
- Bytes from native memory are copied before the callback returns, unless native ownership is
  retained explicitly.

### COM

- `AddRef` and `Release` follow the `windows` crate: a getter returns an owned reference, storing a
  clone adds one, dropping releases. Each `clone()` in Rust is one `AddRef` in Go.
- A Go object implementing a COM interface starts with a pointer to a static vtable, keeps its own
  count, and is pinned and in a live map together with its `Pinner` until the count reaches zero.
- A vtable slot has its own Go function even if another slot has the same signature.
- `QueryInterface` answers exactly the interfaces upstream implements.

### Objective-C

- `Retained<T>` is an owned reference: `Retain` for values from getters, nothing for `alloc`/`new`/`copy`,
  one `Release` at the point of drop.
- `Weak<T>` becomes a map lookup that can fail, not a stored pointer.
- `MainThreadMarker` becomes the `OnMain` suffix.

### Struct layout

- Structs passed by pointer are declared field by field, with a size test (`TestStructSizes`) and offset
  tests when they have pointers.
- Structs passed by value depend on the architecture, their size **and their fields**.
  - Windows amd64: 1, 2, 4 or 8 bytes go in one integer register or stack slot, anything else as a
    pointer to a copy.
  - Windows arm64: a struct of one to four fields that are all `float` or all `double` goes in SIMD
    registers, one per field, which `SyscallN` cannot fill. Otherwise up to 8 bytes take **one** integer
    register and 9 to 16 bytes take two; a `POINT` is one register, and the next argument follows right
    after it. If the registers left do not hold all of it, it goes on the stack whole. More than 16
    bytes go as a pointer to a copy. `PutBounds` shows both cases for a `RECT`, which is 16 bytes of
    integers; do not copy it for another type without counting.
    ([Windows ARM64 ABI](https://learn.microsoft.com/en-us/cpp/build/arm64-windows-abi-conventions),
    parameter passing, stages B and C.)
  - macOS: purego handles structs, but `NSRect` results differ between arm64 and amd64
    (`objc_msgSend_stret`).
- Each new signature gets a test on both architectures.

### Panics

- A Go panic must not unwind through a native frame: it would crash the process or corrupt the
  native stack. Every callback recovers, logs, and returns the value that means "not handled".
- Upstream catches panics in the window procedure and raises them again from the event loop. The
  loop slices do the same.
- **Where upstream panics on a failed system call, Go returns an error** and leaves the state as it was
  before the call. A message handler has no caller to return to: it logs, skips only what needs the
  failed result and lets the system go on as requested. Rules that do not depend on it still apply: when
  `GetWindowRect` fails in `WM_WINDOWPOSCHANGING`, the move is not adjusted, but a window that belongs at
  the bottom still goes there. This is one rule for the whole port, so it alone does not make a ledger
  row `divergent`; the function says what it does.
- **Where upstream panics because a `RefCell` is borrowed already, Go returns `ErrBusy`** and has changed
  nothing. There is no exception and no change that is kept for later. In the menu types every setter of an
  item, a submenu and a menu returns an error and holds the exclusive borrow of the item for its whole run,
  and so do adding and removing for the container. A call from inside of such a run, or from another
  goroutine, is `ErrBusy`. In the menu and tray types `WithPlatform` stands for `borrow` and `WithPlatformMut` for `borrow_mut`, and a
  platform package uses the one that upstream uses there. A call that upstream refuses before it borrows
  returns that error, such as removing an item that is in another menu. Only the drop of the last owner is
  never refused, as in Rust.
- **Attaching and removing borrow the item and everything in it before anything changes.** Upstream borrows
  each item when it comes to it and panics halfway. So a native copy is made, filled and filed without a
  change in between, and all copies of an item always show the same.
- **When the platform refuses an icon, the item keeps the one it has**, in the state and in every native
  item. Upstream panics after it has changed the state. A platform package prepares what can fail before it
  changes the first native item. An accelerator that is refused stays in the state, because upstream
  returns that error itself; see the quirks below.
- **An icon whose width times height does not fit into 32 bits is refused** with the error for a wrong
  number of pixels. In a release build muda and tray-icon wrap there and accept 65536 by 65536 without a
  pixel, and Windows then reads past the buffer. Tests: `TestIconSizeDoesNotWrap` of muda,
  `TestIconDimensionsOverflowRefused` of trayicon.

### Logging

- `log::error!` and the like become `slog` calls of the same level on the default logger, with the crate
  name in front of the message. Log after unlocking: a handler is code of the application.

## Upstream quirks

Behaviour that looks like a mistake and is matched on purpose. Add a row when a slice finds one.
"Tauri" means it was seen in a real Tauri app at the pinned versions, recorded in
[reference/windows-window](reference/windows-window/README.md), and `TestE2EMatchesTauri` holds Gouri to
it. "muda" and "tray-icon" mean a program with the published crate did the same: on Windows in every run of
`muda-windows-compare.yml` and `tray-windows-compare.yml`, on macOS recorded in or run from
[platform_impl/macos/testdata](../internal/port/muda/platform_impl/macos/testdata), which the scripts of
that package and [those of the tray](../internal/port/trayicon/platform_impl/macos/testdata) are compared
with. "Source" means it was read in
the pinned source only.

| Quirk | Seen in | Test |
|---|---|---|
| On iOS the scale-change handler can change the view frame but the following resize carries the original suggestion. Its control-flow changes affect only a copy. | source | `TestDrawAndSuggestedSize`, `TestReentrantScaleAndReuse` |
| On iOS the first scene adopts unattached windows even after legacy startup. Reconnection of an unmatched scene requests a new window. | source | `TestReadyBeforeScene`, `TestSceneLaunch` |
| On iOS the run-loop entry mask contributes zero. Mode exits do no work. | source | `TestObserversAndProxy` |
| Android activities use random IDs (wry 0.57.4 WryActivity.kt, startActivity). If an ID collides with a live activity, tao 0.37.3 treats onCreate as replacement and an existing window can return the other manager. Concurrent launches of the same class with the same ID can claim the wrong completion. | source | `TestQuirkCollidingActivityIDs` |
| Windows: leaving fullscreen while the window is hidden shows it, and hiding it again does nothing, because the state already says hidden | Tauri | `fullscreen-hide-exit` and similar scenarios |
| Windows: a style change made while the window is minimized is stored but not written, and restoring does not write it; the next other change does | Tauri | `minimized-*` scenarios |
| Windows: any change that writes the styles, hiding included, enables a disabled window again | Tauri | `disabled-*` scenarios |
| Windows: `SetSize` may go below the minimum size, and shrinks a fullscreen window | Tauri | `size-*` and `min-size*` scenarios, `TestE2EWindowGeometryIsPhysicalAndRoundTrips` |
| Showing does not activate a visible window or restore a minimized one; focusing does nothing for a hidden or minimized one | Tauri on Windows, source on macOS | `show-*`, `focus-*` and `second-instance*` scenarios, `TestSetFocus`, `TestDarwinShowAndFocusAreSeparate` |
| Windows: creating a hidden window takes the foreground, because its web view gets the focus | Tauri | `created-hidden` |
| Windows: the page of a hidden window is not told that it is hidden | Tauri | `page-*` scenarios |
| Windows: a borderless fullscreen request for a monitor that is gone makes the window fullscreen on the primary monitor instead of failing | source | `TestQuirkFullscreenOnMissingMonitor` |
| Windows: switching from one fullscreen monitor or mode to another replaces the saved placement, so leaving returns to the first fullscreen rectangle | source | `TestQuirkSwitchingMonitorReplacesTheSavedPlacement` |
| macOS: window levels are the keys of the levels, so a window on top is on level 5, where AppKit's floating windows are on 3 | source | `TestQuirkWindowLevels` |
| macOS: going from exclusive fullscreen on one display to exclusive fullscreen on another leaves the first captured | source | `TestQuirkFirstDisplayStaysCaptured` |
| macOS: closing a window that is in exclusive fullscreen leaves the display captured (one that is closed on the way in gives it back), and in simple fullscreen the Dock and the menu bar hidden | source | `TestQuirkClosingDoesNotRestoreTheScreen` |
| macOS: of two windows in simple fullscreen, the first to enter shows the Dock and the menu bar again when it leaves, though the other still covers the screen; that one then leaves them hidden | source | `TestQuirkTwoWindowsInSimpleFullscreen` |
| macOS: entering and leaving fullscreen in one turn of the loop queues two toggles, and the second comes in the middle of the first transition | source | `TestQuirkFullscreenOnAndOffAtOnce` |
| macOS: leaving simple fullscreen makes the window lower by its title bar, since the rectangle of the content is saved as that of the window | source | `TestSimpleFullscreen` |
| macOS: a new position of the traffic lights shows only after the view is drawn again | source | `TestQuirkTrafficLightInsetWaitsForDrawing` |
| macOS: a position given for a web view that fills the window is used all the same and moves it | source | `TestFrame` |
| macOS: focusing the parent of a web view that fills the window does nothing, because that view is no longer in the window | source | `TestQuirkFocusParentOfAFullWebView` |
| macOS: the callback of a script that waits for the first page is never called | source | `TestEval` |
| macOS: when a web view and one that shares its content controller are open and the first is closed first, its message handler stays on the controller | source | `TestSharedController` |
| macOS: a message to the native side ends at its first NUL character | source | `TestMessages` |
| macOS: a page goes on for some milliseconds after its window has closed, until the loop delivers `Destroyed` and the web view goes. It can report the loss of the focus, another size and that it is hidden, and it gets the answer of a command that runs on the main thread. The answer of one on another thread comes too late | Tauri on macOS 15 with [e2e/repeat](../e2e/repeat/main.go), command `close`: in 5 of 300 closes, Gouri 7 of 300; with a slow main thread in all, on both | `TestQuirkPageOutlivesItsWindow` |
| macOS: the first syllable typed into a page can come apart, `ㅎks` for `한`. The text input context of a web view gets active only with an event that comes after the page has said that a text field has the focus. If that event is the first key and more keys wait behind it, AppKit reads those while the keyboard layout is the Latin one for a moment, and the input method lets them pass | Tauri on macOS 15 with [e2e/repeat](../e2e/repeat/main.go), command `compose`: in 9 of 300 first words, Gouri 5 of 300; with the page and the application held up in all, on both, and in none if the pointer moves before the keys | none: it is between AppKit, WebKit and the input method |
| macOS: a second web view with the id of an open one takes its entry over, and whichever closes first removes it | source | `TestSameIDTwice` |
| macOS: of several response headers with one name only the last is sent, and a `Content-Length` of the application replaces the right one | source | `TestQuirkContentLength`, `TestSchemeRequest` |
| macOS: the cookies for an address leave out those of a parent domain, and all of them when the host is an IP address | source | `TestCookies` |
| macOS: a cookie without a policy is reported as `SameSite=None`, and `SameSite=None` is not passed on when a cookie is set | source | `TestCookieFromWebKit`, `TestCookieIntoWebKit` |
| macOS: a cookie set with an explicit `secure` or `httpOnly` of false gets the attribute, because `NSHTTPCookie` only looks whether there is a value | source, and `NSHTTPCookie` itself | `TestNativeCookies` |
| macOS: printing changes the margins in the shared print settings of the application | source | `TestSmallMethods` |
| macOS: moving a web view to another window keeps its frame and leaves the old container behind | source | `TestReparent` |
| macOS: a link that asks for a download skips the navigation handler, and is cancelled when there is no download handler | source | `TestQuirkDownloadLinkSkipsTheNavigationHandler` |
| macOS: the number for a download whose name is taken goes before the first dot, so `a.tar.gz` becomes `a (1).tar.gz` and `.profile` becomes ` (1).profile` | source | `TestDownloadPolicy` |
| macOS: a finished download is reported without its path | source | `TestDownloadCompleted` |
| macOS: the position of a drag is counted in the window and turned over with the height of the web view, so it is wrong for a child web view that does not start at the bottom left | source | `TestQuirkDragPositionOfAChild` |
| macOS: the place of a window that a page opens ignores where the screen starts, so it is wrong on every screen but the primary one | source | `TestQuirkPopupIgnoresTheOriginOfTheScreen` |
| Windows: web views that fill the same window share one subclass slot. The last one made follows the size of the window, the others do not, and closing any of them stops the last one too | source | `TestQuirkTwoWebViewsFillOneParent`, `TestNativeQuirkTwoWebViewsFillOneParent` |
| Windows: when creating a web view fails, its container stays in the window, and once the subclass is attached the web view stays with it | source | `TestFailureOfEachCall`, `TestReplacedBoxOfAFailedWebView`, `TestNativeFailureInAHandler` |
| Windows: a `WM_QUIT` that arrives while a web view is made ends the creation with an error, and is not posted again | source | `TestLateAnswer`, `TestNativeQuit` |
| Windows: a background color with any alpha but 0 is opaque | source | `TestThemeAndBackground`, `TestNativeSettings` |
| Windows: before Windows 8.1, reading the DPI keeps the device context | source | `TestHWNDDPI` |
| Windows: `update_drag_hwnd_rgn_for_undecorated` turns the shadows off for the drag window whatever the new value is, since the value travels in `lparam` and both procedures read `wparam`. With the next change of size all four edges are cut out again | unmodified file with a simulated system | `TestResizingMatchesUpstream`, `TestNativeResizing` |
| Windows: in a window without a frame the drag window stays over the edges in fullscreen, because only a maximised window is an exception | source | `TestResizingMatchesUpstream` |
| GTK 3 leaves an existing submenu or icon label unchanged after SetText because the menu item contains a box | muda calls gtk_menu_item_set_label on the item | `TestLateAcceleratorAndBoxLabels`, `TestNativeRecording` |
| GTK: the border for resizing is multiplied by the scale factor, though positions and sizes are logical, so it is twice as wide with a factor of 2 | unmodified file with simulated signals | `TestGtkMatchesUpstream` |
| Linux: `make_key_event` populates both `text` and `text_with_all_modifiers` with the group-0/level-0 character (not the event's modified character) and takes `location` from the group-0/level-0 keyval | source | `TestLinuxMakeKeyEventQuirksAndModifiers` |
| Linux: `raw_key_to_location` maps `Meta_L`/`Meta_R` to `Left`/`Right` even though `raw_key_to_key` leaves them unmapped | source | `TestLinuxMakeKeyEventQuirksAndModifiers` |
| Linux: `get_modifiers` returns only the modifier bit of the single key event itself, and `hardware_keycode_to_keyval` returns nothing unless an entry has both `group == 0` and `level == 0` | source | `TestLinuxMakeKeyEventQuirksAndModifiers` |
| Linux: `keycode_from_scancode` maps 12 keys (`Again`, `Props`, `Undo`, `Select`, `Copy`, `Open`, `Paste`, `Find`, `Cut`, `Help`, `WakeUp`, `Eject`) that `keycode_to_scancode` omits | source | `TestLinuxKeycodeRoundtripAndTruncation` |
| Windows: a `window.ipc` message of a frame does not reach the application | source | `TestNativeMessageSources` |
| Windows: a page load counts as finished also when the navigation failed or was refused, with the address of the page that stays | source | `TestSimpleEvents`, `TestNativePageEvents` |
| Windows: a custom protocol is asked for an address that the navigation handler refuses | source | `TestNativePageEvents` |
| Windows: when a custom protocol request cannot be read, the page gets a 400 whose headers are the text of the error | source | `TestProtocolRequestFailures` |
| Windows: with the clipboard enabled, every page may read it, but the permission handler is asked too and its answer is the last one | source | `TestPermissions` |
| Windows: the result of a script that throws is an empty string, and there is no answer at all when the script could not be run | source | `TestEval`, `TestNativeEval` |
| Windows: loading an address with headers does nothing, without an error, when the request cannot be made | source | `TestLoadURLWithHeaders` |
| Windows: a refused download is reported as completed without success | source | `TestNativeDownload` |
| Windows: entering with dragged files does not free their list, dropping them does | source | `TestDrops` |
| Linux: the callback of a script that waits for the first page is never called | wry | `TestEvalWaitsForThePage`, scenario `eval` |
| Linux: the download handlers of a web view belong to its web context. They get the downloads of every web view of it, also after their own was closed; the first one decides where a file goes, and all are told that it is done | wry | `TestDownloads`, `TestRecordedDownloads`, scenario `download` |
| Linux: the number for a download whose name is taken goes before the first dot, so `a.tar.gz` becomes `a (1).tar.gz` | wry | `TestDownloadDestination`, scenario `download` |
| Linux: a scheme belongs to the web context. Its handler serves every web view of it, with the id of the one that asked, and goes on after the web view that brought it was closed | wry | `TestSharedContext`, `TestRecordedIDs`, scenario `shared` |
| Linux: of several request headers with one name only the last reaches the scheme handler | source | `TestSchemeRequest` |
| Linux: a second window that a page opens with `Allow` takes the place of the first: the first loses its web view and stays open empty, and closing it drops the web view of the second | wry | `TestNewWindow`, `TestRecordedWindows`, scenario `window` |
| Linux: a web view with a related one shares its settings, so the settings of a popup change those of the opener | source | `TestNewWindow` |
| Linux: closing a web view that fills an X11 window destroys the window of the application | source | `TestX11` |
| Linux: in an X11 window the bounds are physical pixels that are called logical. In a container the position is always 0, 0 | wry | `TestX11`, `TestBounds`, scenarios `x11` and `bounds` |
| Linux: in a `GtkFixed`, `set_bounds` lasts until GTK lays the window out again. After hiding and showing, the web view has the place and size it was made with | wry | scenario `bounds` |
| Linux: a child web view in an X11 window is 200 by 200 at first, whatever bounds it was made with, because GTK resizes the window. `set_bounds` works | wry | scenario `x11` |
| Linux: `set_bounds` does nothing for a web view that did not begin in a `GtkFixed`, and goes on working for one that has left it | source | `TestReparent`, `TestBounds` |
| Linux: `clear_all_browsing_data` clears the data of the whole web context | source | `TestCloseInsideOfEveryOperation` |
| Linux: when a page asks for microphone and camera, the answer for the camera decides. A microphone that is left to WebKit is allowed together with the camera | source | `TestPermissions` |
| Linux: what a drag handler returns counts for a drop only, so it cannot refuse a drag. The host of a `file:` address stays in front of the path | source | `TestDragAndDrop` |
| Linux: a drag that has just left is reported also when the web view was closed in between | source | `TestDragLeaveAfterClose` |
| Windows: a `window.ipc` message of a frame does not reach the application | source | `TestNativeMessageSources` |
| Windows: a page load counts as finished also when the navigation failed or was refused, with the address of the page that stays | source | `TestSimpleEvents`, `TestNativePageEvents` |
| Windows: a custom protocol is asked for an address that the navigation handler refuses | source | `TestNativePageEvents` |
| Windows: when a custom protocol request cannot be read, the page gets a 400 whose headers are the text of the error | source | `TestProtocolRequestFailures` |
| Windows: with the clipboard enabled, every page may read it, but the permission handler is asked too and its answer is the last one | source | `TestPermissions` |
| Windows: the result of a script that throws is an empty string, and there is no answer at all when the script could not be run | source | `TestEval`, `TestNativeEval` |
| Windows: loading an address with headers does nothing, without an error, when the request cannot be made | source | `TestLoadURLWithHeaders` |
| Windows: a refused download is reported as completed without success | source | `TestNativeDownload` |
| Windows and Linux: refusing a download in the download handler still emits `DownloadEventFinished` with success false and no path (WebKitGTK calls `download.cancel()`; WebView2 calls `SetCancel(true)` after attaching `StateChanged`). macOS and iOS send no finished event (WKWebView calls the completion handler with `nil`). As in Tauri 2.12.7, the adapter forwards what the engine reports without swallowing it | source | `TestAdapterDownloadsCancelled` |
| Windows: entering with dragged files does not free their list, dropping them does | source | `TestDrops` |
| A direct `i128` or `u128` command argument fails before key lookup. An optional or nested value goes through the JSON value visitor instead | tauri `ipc/command.rs`, serde `de/mod.rs` | `TestCommandItemInteger128`, `TestInteger128CommandBoundary` |
| The readable `CString` visitor accepts a string but serializes bytes. `OsString` uses a platform-specific newtype variant | serde `de/impls.rs` and `ser/impls.rs` | `TestCStringAndOSString`, `TestByteStringCollections` |
| A typed URL, UUID or IP address receives a normalized value even when used as a JSON object key | url and uuid Serde visitors, serde `de/impls.rs` | `TestScalarVisitors`, `TestScalarDiagnostics`, `TestUUIDVisitorFromLockedMember` |
| A tagged DPI value accepts a positional payload and replies with named fields. An unset constraint replies with null | dpi serde derives, tauri-runtime `window.rs` | `TestCommandWindowRoundTrip`, `TestDPIResultTag`, `TestCommandWindowTypeErrors` |
| Native types imported through application modules keep their visitors, even in nested records. Local declarations take precedence over a glob | tauri `lib.rs`, tauri-utils `config.rs` | `TestNativeBindingReexports`, `TestNativeBindingGlobAndShadow`, `TestMigratedInvokeWebview` |
| Compiled plugin values retain the source object's key order when the build and app both enable it. An updater snapshot keeps fields outside the typed installer options | tauri-utils `config.rs`, `PluginConfig::serialize` and `generate_context!` | `TestCargoResolverJSONFeatures`, `TestGeneratedContextUpdater`, `TestPluginKeyOrder`, `TestGeneratedContextPluginOrder` |
| A Config argument checks aliases, enum tags and field defaults for the locked tauri-utils release. It never resolves a version path from a WebView | tauri-utils `config.rs` (`Config` and `PackageVersion`) | `TestConfigCommandInput`, `TestConfigArgumentVersionIsData`, `TestConfigArgumentErrors`, `TestConfigCommandsAcrossReleases`, `TestConfigSections`, `TestConfigPluginOrder`, `echo_config` and `read_security` in `pkg/migrate/testdata/invoke` |
| A desktop command returning the generated configuration preserves source paths and release defaults without changing the asset server or ACL | tauri-utils `config.rs` (`ToTokens`), tauri `lib.rs` (`Manager::config`) | `TestGeneratedContextSettings`, `TestGeneratedContextReleases`, `TestConfigResultBindings`, `read_config` in `pkg/migrate/testdata/invoke` |
| Monitor results from application commands query the calling window, omit workArea before 2.6 and keep the separate position and size pixel types | tauri `window/mod.rs` and tauri-runtime `dpi.rs` | `TestMonitorResultBindings`, `TestMonitorAndRectResults`, `current_screen` in `pkg/migrate/testdata/invoke` |
| A command resolves an image with the invoking webview's resource table and enabled formats. Resource pixels stay isolated when the command edits its result | tauri `image/mod.rs` (`JsImage::into_img`) and `image/plugin.rs` | `TestJSImageResolve`, `TestResolveImageAfterNavigation`, `read_icon` in `pkg/migrate/testdata/invoke` |
| JsImage selects a path, byte vector, resource ID or RGBA record before loading it. The progress and window effects visitors check their own field names and integer ranges | tauri `image/mod.rs` and `window/mod.rs`, tauri-utils `config.rs` | `TestJSImageCommand`, `TestVisualCommandBindings`, `TestProgressAndWindowEffectsCommand` |
| A WindowConfig argument preserves field defaults on return. tauri-utils 2.11 includes both browserAcceleratorKeys and onNewWindow even at their defaults | tauri-utils `config.rs`, tauri `window/plugin.rs` | `TestWindowConfigCommandVersions`, `TestWindowConfigCommandErrors`, `TestWindowConfigBufferedColors`, `TestVersionedWindowConfigArgument` |
| Tauri matches a command denial by origin alone, even when the window and webview labels differ | source | `TestDeniedOnOrigin` |
| Tauri caches a global scope by object type across plugins until a new global scope arrives | source | `TestAddCapabilityAssignsFreshScopeIDs` |
| The isolation message path turns decrypted bytes into a JSON array. The custom protocol keeps them as bytes | source | `TestMessageHandler`, `TestParseInvokeRequestIsolation` |
| `ContextMenu::as_submenu_unchecked` of muda looks for a menu, not a submenu | source | `TestMenuIdentifiersAndCasts` |
| `remove_at` of a menu sends a change event also when the position holds no item | source | `TestInsertionOrder` |
| An accelerator the platform refuses stays set on the item, and a menu item builder drops the error | source | `TestSetters`, `TestBuilders` |
| Windows: for an item that is in a menu and in a submenu of it, changes reach the row in the submenu only, and removing it from the menu can leave its row there | muda | `TestQuirkItemInMenuAndSubmenu`, `TestLeftoverRowOfASubmenu`, scenario "one item in several places" |
| Windows: two root menus on one window share its subclass. The items of the first do nothing any more, a theme goes to the second, and removing either ends the messages of both | muda | `TestQuirkTwoMenusOnOneWindow`, scenario "two menus on one window" |
| Windows: when the window does not take the subclass with the menu, the menu is shown without an error and its items do nothing | source | `TestQuirkRefusedSubclass` |
| Windows: a click brings back 16 bits of the command ID, so after 65536 items the wrong item or none is found | source | `TestQuirkCommandIDsHave16Bits` |
| Windows: an item disabled before it is added is grayed, one disabled later has `MF_DISABLED` without `MF_GRAYED` | muda | `TestTextAndState`, scenario "enabled and checked" |
| Windows: when a window is destroyed, its menu bar is too. The menu can be put on another window without an error, but nothing is shown there, and its submenus open nothing in the context menu | muda | `TestWindowDestroyedFirst`, scenarios "the only window is destroyed first", "one menu on two windows" and "the last window lets the bar go" |
| Windows: muda asks for high contrast with `cbSize` 0 | source | `TestDarkMenuBar` |
| Windows 8 and older: `hwnd_dpi` keeps the device context it takes | source | `TestHwndDPI` |
| Windows: `set_tooltip` of a tray icon with a GUID does not send the GUID, so the shell looks for the icon by its window and number. The other calls send it | tray-icon | `TestQuirkTooltipWithoutTheGUID`, scenario "an icon with a GUID" |
| Windows: a tray tooltip of 128 UTF-16 units or more is copied without the zero at the end | tray-icon | `TestQuirkLongTooltip`, scenario "tooltips" |
| Windows: the first move over a tray icon sends Enter without starting the timer for Leave, and the timer uses up the position it looks at. A cursor that jumps off the icon after that sends no Leave, and the next visit begins with Move instead of Enter | tray-icon | `TestTimer`, `TestQuirkCursorCannotBeRead`, scenarios "the cursor leaves without a move on the icon" and "the timer looks once for each move" |
| Windows: `set_visible` of a tray icon returns no error when the shell refuses, and `new` returns an icon that the shell has refused. It is added when the taskbar starts again | tray-icon | scenarios "an icon that the shell refuses", "the shell refuses the icon at first" and "the taskbar is not there yet" |
| Windows: when the shell does not know the place of a tray icon, clicks and moves are lost and the menu does not open | tray-icon | scenario "the place of the icon" |
| macOS: removing the accelerator of a menu item leaves the shortcut of the native items that exist, and a later one has none | muda | `TestQuirkRemovedAcceleratorStays`, scripts |
| macOS: `remove_for_nsapp` removes the menu bar also when it is that of another menu | muda, not run yet | `TestMenusOfTheApplication` |
| macOS: a native icon changes the size of the image that everything in the process shares under that name | source | `TestIconCalls` |
| macOS: when a child of a submenu cannot be created, the instances of the children before it are never freed, and setters go on changing them | muda | `TestQuirkFailedChildLeaks`, scripts |
| macOS: a submenu that left the menu bar while it was the Windows or Help menu stays that menu of the application | muda, not run yet | `TestMenusOfTheApplication` |
| macOS: every instance of the services item brings a new services menu, and only the last one is that of the application | muda, not run yet | `TestServicesMenus` |
| macOS: taking an item out of a submenu ends the tracking of every menu of that submenu | source | `TestSubmenuCalls` |
| macOS: an item in several menus reports the text, state and check mark of one instance, which differ when a menu around it is disabled. Upstream takes the first that its `HashMap` gives, the port the one in the menu that was created first | muda | scripts |
| macOS: `set_icon` of a tray icon shows an icon that is no template, also after `set_icon_as_template(true)`. Hiding and showing the tray icon makes it a template again | tray-icon | `TestScriptsMatchUpstream`, script 3 |
| macOS: when the event handler closes or hides the tray icon during a click, the click goes on and opens the menu from the status item that was removed | tray-icon | `TestScriptsMatchUpstream` |
| macOS: a right click on a tray icon without a menu leaves the button highlighted, because only the release of the left button ends that | tray-icon | `TestScriptsMatchUpstream` |
| macOS 26: a status item made during startup sometimes misses the first click. The click arrives in screen coordinates without a preceding `mouseEntered` | Gouri and Tauri with the same page | Manual counts of first clicks lost in a large application: Gouri 25 of 200 at startup, 0 of 120 when made two seconds later, Tauri 2 of 40 at startup |
| The first window, web view and event listener have the ID 0, and the map from the IDs of tao to those of the runtime never loses an entry | source | `TestOneWindowFromInitToExit` |
| Each `run_iteration` ends with `RunEvent::Exit`, and except on macOS each begins with `RunEvent::Ready` | source | `TestRunIteration`, `TestReadyOfEveryIteration` |
| A window with its own web view gives out that web view with the label of the window, whatever label the web view was given. The events have the right one | source | `runtimetest`, rule `Create` |
| Only the first web context of a process can be automated, and that one is never dropped | source | `TestAutomation` |
| Linux: a web context registers a custom scheme once, so the handler of the first web view answers for later ones | source | `TestProtocolsOnLinux` |
| Windows: with several web views in a window, the focus goes to the one that had it last, and `is_focused` is true while the window has it or one of them | source | `TestFocusOnWindows` |

Not a quirk, though it looks like one: tao calls `GetWindowPlacement` with `length` 0. Windows fills the
structure in all the same and sets `length`, so the later `SetWindowPlacement` works. The probe checked it.

## Departures from upstream

Behaviour that differs from Tauri on purpose. Everything else that differs is a bug.

| Departure | What Tauri does, and how it was seen | Test |
|---|---|---|
| macOS: WebKit asks the user when a page of a Gouri application wants the camera or microphone and the application has given no handler | wry allows both when there is no handler, seen in the source. v0.5.0 of Gouri let WebKit ask | `TestAdapterMediaPrompt` |
| iOS WithWebview on a worker without a `dropped` function waits for a valid borrow or an error. With one it returns at once, and `dropped` reports a refused borrow | tauri plugin/mobile.rs waits for the closure's reply and unwraps the result. A dropped Rust closure disconnects the sender and leads to a panic. A dropped Go closure would leave the plugin waiting forever. | `TestIOSQueuedBorrow` |
| iOS rejects an empty WebKit borrow and retains the view controller through the callback | In tauri-runtime-wry lib.rs 3917–3929 Rust borrows the window while calling the handler. Go permits a reentrant close. Passing a zero or released pointer is unsafe. | `TestIOSBorrow` |
| iOS and macOS require evidence of the sending WebKit view and forward the native frame flag and address to the manager | lib.rs 5281 forwards the request. A URL supplied by the page cannot establish the sender for a privileged command. | `TestWebKitMessageSender` |
| macOS managed popups use their own IPC callbacks and protocol handlers on the shared WKWebView configuration. The last view removes the message delegate. | wry installs one handler per controller. Raw wry keeps the opener's handlers. For Tauri windows a shared handler must look up the live native view so that document announcements, scheme requests and permission checks agree on the recipient. WebKit supplies the frame for messages and the receiving view for protocol loads. A protocol load alone cannot establish a sender. | `TestSharedController`, `TestSharedViewHandlers`, `TestE2ENativeWebView` |
| One call of a page runs its command once. If the page loses the answer to its request on the custom scheme and sends the call again as a message, the message gets the answer of the first run. It waits while the command runs, and is rejected if the answer is no longer kept: answers stay for half a second to a second, 64 MiB for each document. If the message comes first, the request is dropped. A page that had to make a new document value between the two (status 412) counts as another document, so its command can run twice. A page that chooses its callback numbers itself and sends a new call with a used one, after a request has failed, has it taken for a repeat of the earlier call. The page script and what it sends are Tauri's | `ipc-protocol.js` 59–67 sends a call again after every failure and cannot know whether the command has run. `webview/mod.rs` 2005–2156 runs it again. Read in the source of 2.12.7, and the unchanged script sends both in Node | `TestACallRunsOnceWhenItsAnswerIsLost`, the tests in `internal/port/tauri/ipc/started_test.go` |
| Remote capability matching requires a tuple origin. A registered application scheme still uses Tauri's local branch. | Tauri can match a hosted custom scheme through a wildcard protocol (`*://example.org` with `custom://example.org/a`) or a literal scheme (`tauri://localhost`). Neither remote address has a stable origin tuple. Treating the URL text as a remote principal would equate distinct opaque origins. Ordinary hosted HTTP and HTTPS addresses follow Tauri. | `TestAuthorityOrigins`, `TestRegisteredSchemePublicPolicy`, `TestWebviewOrigins` |
| Windows icons pad short AND masks to the minimum Win32 row storage | tao hands CreateIcon one byte per pixel, which can be shorter than a WORD-aligned row at width one | `TestWinIconRecording` |
| Windows taskbar activation errors are reported and a destroyed HWND gets no further calls | tao unwraps COM activation and sends the value after the state even if the state call destroys the window | `TestShellLifetime` |
| Windows software paint rejects overflowing sizes and failed allocations, restores the selected bitmap, and defers disposal through a paint | softbuffer assumes a valid allocation and a Rust borrow lasting through presentation. A Go callback can reenter and close or resize while GDI still uses the pixels | `TestPaintLifetime`, `TestNoDC` |
| The app takes a snapshot of plugins and checks membership before each callback. A callback may remove a plugin or request that the app close after this iteration. | Rust holds the plugin lock across callbacks and borrows the app during a turn. Reentry can deadlock or release a runtime that is still executing in Go. | `TestIterationCloseAndPluginRemoval` |
| The app forwards device filtering through the handle during setup. | Rust unwraps a runtime already taken by the event loop and panics. | `TestAppRuntimeDuringSetup` |
| The development asset reader confines paths to the configured directory. | Upstream joins the supplied path and reads the result, which can expose unrelated files. | `TestDevAssetsStayInsideRoot` |
| macOS: a drag without files belongs to the page in the windows of a Gouri application, also while `dragDropEnabled` is true, and is not reported (`Extension.PageDrags`). The translated layers without that option do as Tauri | The handler of tauri-runtime-wry takes every drag, so drag and drop inside a page does not work until `dragDropEnabled` is false, as on Windows. `WindowOptions.DragDropEnabled` names only Windows for that, and v0.5.0 kept it. Seen in Gate 4, `TestDragBetweenLists` | `TestDeparturePageDrags` |
| Gouri's bridge keeps the aliases of v0.5.0, including `plugin:dialog\|ask` and `plugin:process\|relaunch`, under the corresponding Tauri permission (`compatCommandGates`). | With a translated plugin, Tauri calls use the upstream command names. The Gouri bridge can still call the aliases. Both bridges go through the same permission checks. | `TestBuildRuntimeAuthorityOfTheCompatCommands`, `TestTranslatedPluginKeepsGouriAliasesOnTheGouriBridge`, parity scenario `dialog` |
| macOS: a fullscreen toggle, a zoom or the delayed second try to start in fullscreen does nothing if its window is closed by the time it runs. Nothing changes for an open window, or in the order of events | The messages go to the closed window. AppKit brings it back on the screen in fullscreen, while Tauri says that it is closed; a zoomed one stays invisible. Seen with a real Tauri app on two hosted runners, with macOS 26.7.3 and macOS 15, scenarios `close-queued-fullscreen` and `close-queued-maximize`. The delayed second try was only read in the source | `TestDepartureQueuedCallsAfterClose`; the comparison with Tauri accepts exactly these lines, `TestDepartures` |
| macOS: a closed window keeps its address, which is its id, until the application has its `Destroyed` | The loop runs queued user events before `Destroyed`. If one of them makes a window, it can get the address of the closed one, and `Destroyed` then ends the new window: it is open and no longer found by its label. Read in the source of tao and tauri-runtime-wry, not seen with a Tauri app. Tao's view leaves before `Destroyed`. When a host such as Wry has installed its own content view, the view stays attached while `Destroyed` is queued to avoid a final resize on macOS 26. As the loop delivers the event it detaches the view so native children leave before the application's `Destroyed` callback. The loop also detaches the view if it discards the event. | `TestLoopDestroyedIsOfTheClosedWindow`, `TestHostedContentSurvivesUntilDestroyed` |
| macOS: a reopen, opened addresses or an activity that come while the handler of the event loop runs wait until it returns, and the loop delivers them without waiting for something else | tao locks its handler a second time on the same thread and hangs. Read in the source | `TestLoopDelegateWakesTheLoop` |
| macOS: `applicationShouldTerminate:` asks a function of the application, if it has one | tao does not implement the method, so nobody can refuse Command-Q, the Dock or a logout. The public contract of `OnExitRequested` does. Without a function the answer is that of AppKit | `TestShouldTerminate`, `TestDarwinTerminateHonoursExitRequested` |
| macOS: the handler can ask AppKit to terminate the process. It does not get `LoopDestroyed` then | tao hangs, for the same reason. Read in the source | `TestLoopTerminateInsideTheHandler` |
| macOS: a panic in the event loop, after which AppKit terminates the process, gives the exit code 2 | For a panic that an observer has caught, the process ends with 0. Read in the source. A panic inside `LoopDestroyed` itself goes through AppKit in tao, and what comes of it is not known yet | `TestLoopPanicWhileTerminating` |
| macOS: after a panic the loop can run again | The lock of the handler is poisoned, so tao cannot. Read in the source | `TestLoopPanicAndRestart` |
| A webview that is moved to a window that is gone gets `FailedToReceiveMessageError` from `Reparent` | tauri-runtime-wry drops the sender of the answer, and the caller panics (`rx.recv().unwrap()`). Read in the source | `runtimetest`, rules `WebviewIdentity` and `ClosedWindow` |
| macOS: `Window.NSWindow` is `ErrKindInvalidWindowHandle` for a view that is in no window | It panics (`expect("view to be installed in window")`). Read in the source | `TestWindowParentGatingAndMenuRollbackAndHandles` |
| Windows: a click on a check item that is being changed at that moment, because a window handles a message inside of the change, does nothing and is logged: no toggle, no event. A click on another item sends its event as always | It panics in the window procedure and the process ends. For another item that happens too, if the busy item comes before it in the menu, as the search for the clicked item borrows each one. Read in the source (`find_by_id` in muda) | `TestClickOnABusyCheckItem` |
| Windows: a press on the edge of a window without a frame posts its coordinates to the window | tauri-runtime-wry posts the address of a `POINTS` on its stack, which is gone when the message arrives. Read in the source | `TestResizingMatchesUpstream`, `TestResizingLive` |
| Windows: when the drag window ended during `attach_resize_handler` or a change of size, its number is not used any more | The calls go on with the number, which Windows can have given to another window. Without that the calls are the same | `TestResizingInterruptedAnywhere` |
| macOS: clearing liquid glass away from the main thread is an error | The effect is removed on the wrong thread; its caller has to be on the main one. Read in the source of window-vibrancy | `TestLiquidGlassAwayFromTheMainThread` |
| macOS and iOS, with the build tag `macos_proxy`: a web view whose proxy cannot be used is not made, and the error says why. That is a system before macOS 14 or iOS 17, one without the functions of Network or the property of the data store, or an address that gives no endpoint. The port does not call Network on iOS yet, so there it is always an error | wry has no check of the system and panics without an endpoint. Read in the source | `TestProxyErrors`, `TestProxyWithoutNetwork` |
| The endpoint and the configuration of a proxy are released after use | Both are leaked. Read in the source | `TestProxy` |
| macOS: a build on the wrong thread is refused before the builder gives up its web view configuration. The builder can be used or closed on the main thread after that | The builder is dropped with the error, on the thread that called it. Read in the source | `TestBuilderAwayFromTheMainThread` |
| Windows: the data for the subclass of the parent is released when a second attach replaces it or the system refuses the subclass | It is leaked. Read in the source | `TestResizingInterruptedAnywhere`, `TestNativeResizing` |
| iOS (`tauricli/mobile/ios`): in Go build mode (`BuildPhaseGoCArchive`), `project.yml` omits `fileGroups: [../../src]` when `<root>/src` does not exist; when `<root>/src` exists (and always in `BuildPhaseUpstreamRust`), `fileGroups` is emitted verbatim | `tauri-cli` unconditionally emits `fileGroups: [{{join file-groups}}]` pointing at `<root>/src`. Go projects without a `src/` directory fail XcodeGen 2.49.1 validation (`Spec validation error: Invalid file group "../../src"`), seen in PR #229 run `51344772032`. XcodeGen `fileGroups` is a flat list of paths with no `excludes` filter, so emitting `../..` would expose build output, `gen/`, `node_modules/`, and secrets; `go-sources.xcfilelist` lists the Go build inputs instead | `TestDepartureMissingSrcFileGroups` |
| A call into the runtime from inside a native call goes through | Mostly a panic, because the windows are borrowed, or a deadlock; see "RefCell in the runtime". Read in the source | `TestCallsFromInsideNativeCalls`, `TestWebviewClosedInsideItsOwnCall`, `TestReparentOffTheMainThread` |
| The process plugin requests a restart even with a pre-2.2.1 plugin. | With Tauri 2.7.0 on Linux, `app.restart()` stalled before the new process started with plugin 2.0.0, 2.0.1 and 2.2.0. Starting with 2.2.1 the plugin uses `request_restart()`. | `TestAdapterRestart` and a two-launch comparison with a pending store write |
| `Run` of `pkg/runtime` returns after an exit with the code zero and after a restart. With another code it ends the process, after the last event and the cleanup | `run` never returns: tao ends the process with every code (`process::exit(exit_code)`), and `process::restart` does too. Applications of Gouri check a result after `Run`; see "Exit code" and "Restart" in ADOPTION.md. Read in the source | `TestPortOwner`, `TestAdapterRestart` |
| When the loop has ended, the runtime closes its windows, and every later call fails | The windows live as long as any handle or dispatcher, and calls on the main thread go on to them. Go has no such count. Read in the source | `TestDropOrderAtTheEnd`, `TestOneWindowFromInitToExit` |
| `NewWindowResponse::Create` with a window that is gone or has no web view denies the new page | tauri-runtime-wry panics in the callback of the system. Read in the source | `TestWebviewHandlers` |
| The environment and the configuration of the opener can be cloned only while the handler of the new window runs, and on its thread. Later the clone is empty | The application can keep the opener, which owns its objects, and clone it at any time. Read in the source | `TestOpenerOnlyInsideTheCall`, `TestOpenerForALaterWindow` |
| A plugin that is added during an event gets the next one | The list of plugins is locked during the event, so the thread waits for itself. Read in the source | `TestPluginAddedDuringAnEvent` |
| Windows: closing the event loop calls `OleUninitialize` once for each `OleInitialize` that its windows with drag and drop made | tao never calls it. If the thread ends, Windows closes OLE while the thread ends and releases drop targets, for which Go cannot run any more, and the process crashes. While the loop exists nothing differs. Read in the source; the crash was seen in the old backend | `TestOleEndsWithTheLoop`, `TestNativeProcedure` |
| Windows: the event loop switches the priority boost of the process on, once, before its first message | Nothing: Windows has it on in every new process, and nobody in a Rust program switches it off. The Go runtime does so when it starts, for all threads of the process, those of WebView2 included. The call brings back the state that Tauri runs in. Measured on windows-2022 with 4 busy processes on 4 processors, 40 runs each, from the evaluation of a script on the main thread to the message of the page: Tauri 0.7 ms (median) and 0.9 ms (90th percentile), Gouri with the call 0.5 ms and 16 ms, with a boost for the main thread only 90 ms and 189 ms. An error of the call is ignored | `TestNewEventLoop`, `TestPriorityBoostOnlyOnce`, `TestNativePriorityBoost` |
| CLI (`internal/mobilecli`): `gouri android open` and `gouri ios open` exist as standalone subcommands with their own option parser (`openArgs`: `--help`, `--ci`, `-c`/`--config`) | Upstream `tauri-cli 2.12.6` has no `open` subcommand (`src/mobile/android/mod.rs:100-107`, `src/mobile/ios/mod.rs:94-101`); opening the IDE is only available via `--open`/`-o` on `dev`, `build`, and `run` | `TestOpenArgsAndSubcommandHelp` |
| CLI (`internal/port/tauricli/info`): `CheckMismatchedPackages` compares resolved `@tauri-apps/api` against the pinned `tauri` version in `port/upstream.json` (`2.12.7`) and plugins against their documented Go counterpart version (skipping plugins without one). Warns only on a different major or newer npm minor version (older minors are silent), never stops a build, and `--ignore-version-mismatches` silences it | Upstream `tauri-cli 2.12.6 src/info/plugins.rs:145` compares Cargo crates against npm packages on major/minor equality and errors in `build::setup` unless `--ignore-version-mismatches` is set; Go projects have no Cargo crates | `TestCheckMismatchedPackagesDeparture` |
| CLI (`internal/port/tauricli/builtin_dev_server.go`): `readFileScoped` rejects non-regular files (`!info.Mode().IsRegular()`), refusing Unix FIFOs and Windows device names (`CON`, `NUL`, `COM1`, etc.) | Upstream `src/dev/builtin_dev_server.rs::fs_read_scoped` calls `std::fs::read` directly without checking file type, which can open/block on special files for a LAN-reachable dev server | `TestBuiltinDevServerRejectsFIFO` |
| Linux: the web view that WebKit gets for an automation session has a reference of its own | The webkit2gtk crate hands out an address without one, and WebKit gives back a reference that nobody added. Read in the source | `TestAutomation` |
| Linux: a child web view in an X11 window is at least 1 by 1 | A width or height of 0 is refused by the X server, and GDK ends the process for that. Read in the source | `TestX11` |
| Linux: an X11 window that does not exist is `ErrNoWindow` | The attributes of the window are read though they were never filled, or a null pointer is used. Read in the source | `TestX11Errors` |
| Linux: `Allow` for a new window opens nothing and is logged, if the web view is not in a `GtkApplicationWindow` of an application, for instance because the handler has closed it | It panics in the callback and the process ends. Read in the source | `TestNewWindow`, `TestCloseInHandlers` |
| Linux: if the application destroys the window that `Allow` has made before its web view is ready, the web view is closed and WebKit gets none | Upstream keeps the web view of a window that is gone, and hands it to WebKit. Read in the source | `TestNewWindowDestroyedMeanwhile` |
| Linux: the page load handler gets an empty address if WebKit has none | It panics in the callback and the process ends. Read in the source | `TestHandlerAnswers` |
| Linux: a scheme request that nobody has answered is given back when its web view is closed, and an answer after that does nothing. If the web view was only destroyed with its parent, an answer still goes to WebKit, as upstream | The responder owns the request and gives it back when it is dropped, which Go does not see. An answer goes to a request that nobody waits for. Read in the source | `TestSchemeAnswers`, `TestAnswerAfterTheWidgetHasGone`, scenario `scheme` |
| Linux: a cookie that expires outside of the years 1 to 9999 is `ErrCookieDateNotValid`, and a web view without a cookie manager `ErrNoCookieManager` | It panics for the first and waits for ever for the second. Read in the source | `TestCookies` |
| Linux: a handler of a web view that panics is logged and answered with a refusal: no navigation, no permission, no new window, no download, an error for a scheme request | The panic ends the process at the C boundary | `TestPanicIsARefusal`, `TestCloseInHandlers`, `TestSchemeHandlerPanics`, `TestDownloads` |
| The HTTP client of the plugins (`internal/port/reqwest`): `Authorization`, `Cookie`, `Cookie2`, `Proxy-Authorization` and `WWW-Authenticate` stay away after a redirect has left their server | reqwest compares only the last two addresses, so a server that redirects once more, to itself, gets the headers again. Read in the source of tower-http and reqwest | `TestRedirects`, `TestRedirectsKeepSecretsAtTheirOrigin` |
| The HTTP client of the plugins: a POST, PUT or PATCH without a body sends `Content-Length: 0` | reqwest sends no such header. net/http writes it, and servers take both. Read in the source | `TestWhatIsSent` |
| updater: `dangerousAcceptInvalidHostnames` alone accepts a certificate for another name | The plugin builds its client with rustls, which has no such option, and each check fails with `builder error`. Read in the source | `TestInvalidCertificates` |
| Linux updater in native Go programs without a bundle marker: the payload selects the installer | Other packaging tools can omit the marker. Migrated apps keep the locked plugin’s selection rules, including the AppImage fallback without a marker in 2.10 and later | `TestInstallPackage`, `TestLinuxInstaller`, `TestMigratedAppWithoutBundleMarker` |
| updater: the options that Go code gives to `tauriplugin.Updater` count for every check, and arguments for the installer also without `plugins.updater.windows` | `Builder` has fewer options, and forgets `installer_args` when the configuration has no section `windows`. Read in the source | `TestUpdate` |
| macOS: a dialog that Go code opens with `pkg/plugin` on the main thread is a window of its own, modal to the application, also when it has a parent. The dialogs of a page are sheets as in Tauri | rfd puts it on the parent as a sheet and runs it modally at the same time, and shows a message without a parent as an alert of the system. Read in the source | none: it needs a person |
| websocket: a server with TLS is checked with the certificates of the system, or with those of `tauriplugin.WebSocketTLS` | The plugin brings the list of Mozilla with it, so a certificate that only the system trusts is refused. The names in the errors for a certificate are those of rustls where both know the fault, else those of Go | `TestSecureConnection` |
| http: a server with TLS is checked with the certificates of the system | The plugin brings the list of Mozilla with it | none |
| http over TLS, a proxy or a custom transport: `Pragma: no-cache` can add `Cache-Control` and `Trailer` or `Connection: close` can disappear from the headers | The plugin exposes the server's fields. Direct HTTP/1 restores them after net/http parses the response | `TestDirectHTTPResponseFields`, `TestDirectHTTPFieldsAcrossReads` |
| http: a raw Zstandard block after a compressed block may wait until complete. The last bytes before a decoder error can vary | tower-http uses async-compression. Gouri streams gzip and deflate across packet boundaries and lets the Zstandard decoder check a leading sequence of raw blocks as each completes | `TestDecodedFragments`, `TestDecodedAcrossBuffers`, `TestFragmentInflater`, `TestFragmentFooter`, `TestRawBlocks`, `TestAvailableFrames`, `TestDecodedCloseDuringRead` |
| http: the file of the cookies belongs to the person alone (mode 0600), and a late write never takes the place of a newer one | It has the mode of the umask, and two writes at the same time may mix. Read in the source | `TestCookies` |
| http: a request that was cancelled before it was sent always answers `Request canceled` | For a `data:` address, tokio takes one of the two answers at random. Read in the source | `TestCancel` |
| cli: the subcommands in the help are in the order of their names | It has them in a `HashMap`, so each start of the program shows another order. Seen in the running crate | `TestMatches` |
| cli: an argument with `multiple` and without `takesValue` is an error when it is used | clap panics in the command, and the page waits for ever. Seen in the running crate | `TestFlagWithValues` |
| cli: a configuration that clap refuses with a panic in a debug build, such as two arguments with one name, is used as it is | A release build of Tauri uses it too. With one name twice the texts of a few errors differ | none |
| sql: the SQLite is that of the system, or the one that `tauriplugin.SQLLibrary` names | The crate `libsqlite3-sys` has SQLite 3.46.0 in it. An older or newer one has fewer or more functions, and other words in a few errors | `TestLibrary` |
| sql: a connection is back in the pool before the page gets its answer, so a page that waits for each answer always has the same one, also for `BEGIN` and `COMMIT` | It goes back in a task of its own, and a query that follows at once may get another connection. Seen in the running plugin: 24 of 3602 queries | `TestTransactionOfAPage` |
| sql: a query that was used before sees a column that `ALTER TABLE` has added, renamed or dropped since | sqlx keeps the old names of the columns. The rows are missing, have old names, or the page waits for ever. Seen in the running plugin | `TestTableChangesUnderAPreparedStatement` |
| sql: `$0` in a query is an error, and a query ends at a zero | sqlx panics and gives no rows for the first, and asks SQLite without end for the second. The first was seen in the running plugin, the second read in the source | `TestTableChangesUnderAPreparedStatement` |
| sql: a connection that finds a shared cache locked asks again for five seconds, where SQLite was built without `sqlite3_unlock_notify`, as on macOS | It waits until SQLite tells it, with its own SQLite | `TestSharedCache` |
| sql: a config folder that cannot be made is an error | The plugin panics. Read in the source | none |
| The hashes and nonces of `app.security.csp` are made while the application runs, and only with `app.security.dangerousDisableAssetCspModification` in the configuration | tauri-codegen puts them into the program when it embeds the pages, unless the setting says otherwise. An application that began with Gouri may rely on the policy that it has written | `TestPolicyNamesTheScriptsOfThePage` |
| persisted-scope: the state of the asset protocol is kept only if the configuration turns the protocol on | The feature `protocol-asset` decides alone. A scope that nothing asks is saved then too | `TestWithoutScopes` |
| persisted-scope: a missing plugin fs is reported in every program | Only a debug build of Tauri says it | `TestWithoutScopes` |
| localhost: the server is that of net/http. A request without `Host` gets 400, and `TE` and a `Content-Length` of `on_request` have no effect | tiny_http answers without `Host`, picks the encoding by `TE`, and sends the wrong length. Read in the source | `TestAnswers` |
| localhost: the server ends with the application, and a port that is taken is written to the log | The thread of the server ends with the process, and panics if the port is taken | `TestServerEndsWithTheApplication`, `TestPortIsTaken` |
| With a WebSocket plugin older than 2.2.1 Gouri keeps the default message and frame limits when a configuration omits them | In these versions Rust drops both limits when given a configuration with neither field. Explicit limits and the shape of the old arguments are preserved | `TestOriginalConnectionConfig` |
| websocket: a `maxWriteBufferSize` that is not above `writeBufferSize` is an error for the page | tungstenite panics in the task of the command, and the page waits for ever. Read in the source | `TestPlugin` |
| Application responses and messages retain `http.ParseHeaderValue`. For text input the HTTP, upload, updater and WebSocket clients default to visible ASCII and tabs when migration cannot resolve the dependency. | `http` through 1.5 permits non-ASCII bytes in a string. Since 1.6 these bytes require a byte-oriented constructor. Each plugin follows its own locked version. WebKitGTK delivered the same non-ASCII invoke headers to an application command with 1.4.1 and 1.6.0. | `TestPluginHeaderDependencies`, `TestLockedHeaderText`, `TestPluginHeaderTextAndByteStrings` |
| Linux: a message with a percent sign is shown as it is | rfd gives the text to `gtk_message_dialog_format_secondary_text` as the format, which then reads arguments that nobody has passed. Read in the source | `TestGTKMessageIsNoFormat` |
| Linux: cursor position is read on the event loop even for old guests | With tauri 2.0.6 and tauri-runtime-wry 2.1.2, the command called GDK from a Tokio worker. Both `cursorPosition()` and the direct command timed out after that thread panicked in gdk 0.18.2. Seen with WebKitGTK on X11. | `TestWindowGetters`, `TestWrongThreadAndNilArguments` |
| Linux: a zero in the title of a dialog ends the title | rfd unwraps the refusal of `CString::new` and the thread of the dialog panics. Read in the source | none |
| Linux: a chosen file without a path on this computer counts as no choice | rfd reads the name behind a null pointer. Read in the source | `TestGTKRejectsNonUTF8Filename` |

## What stayed and what went

The swap is done: the public packages run on the port, see [ADOPTION.md](ADOPTION.md).

| Gouri v0.5.0 | Decision |
|---|---|
| `pkg/core`, `pkg/ipc`, `pkg/plugin` command names and payloads | stay; they are the public API |
| `pkg/runtime/darwin/objc` (moved to `internal/port/sys/objc`); COM and WebView2 bindings (moved from `com_layout.go`, `com_windows.go`) | stay in `internal/port/sys` (`internal/port/sys/objc`, `internal/port/sys/win32`, `internal/port/sys/webview2`) |
| `pkg/runtime/<os>` `App` and `Window` types and exported methods | stay as adapters |
| window, event loop and frame code inside them | replaced by the tao port |
| web view creation, handlers and custom schemes | replaced by the wry port |
| menus and tray in `pkg/runtime` and `pkg/plugin/{menu,tray}` | replaced by one muda and one tray-icon port behind the same plugins |
| direct IPC and binary responses | stay; upstream has no equivalent |
| Linux web view media loopback | stays, in `internal/desktopapp`: WebKitGTK plays no media from a custom scheme |

### Swapping one module

1. **Translate.** New files under `internal/port`, upstream tests, call-order tests. Nothing uses them.
   Rows become `translated`, with a note that the runtime does not call them yet. The evidence is
   `unit` only where a test runs that function, which CI checks, and `read` otherwise.
2. **Swap.** The adapter creates the translated object and forwards to it, and the code it replaces is
   deleted in the same pull request. There is no switch between old and new: two owners of one
   native state is exactly the kind of bug the port removes. All writers of a state move together (in
   the first slice: style bits, show state and fullscreen). Rows stay `translated`.
3. **Prove.** Run a real Tauri app through the operations of the slice on a runner, record what the
   operating system reports, and hold Gouri to the record (`port/reference`). Only then does the
   evidence become `live`.
4. **Check.** Someone who did not translate it compares each function with upstream. Only that makes a
   row `ported`, with the name of the checker.

Small slices do the first three at once. A swap that breaks a Gate 4 test is reverted, not patched.

Shared files make swaps collide, translations do not. So any number of translation slices can run at
once, but only one swap per system and crate at a time.

### Checklist for a slice

Copy it into the pull request and answer every line.

- [ ] **Translated from**: crate, version and files; which functions are left out and why.
- [ ] **Upstream tests** in those files: carried over, or the reason each one is not.
- [ ] **Reentrancy points**: every native call that can send a message, call a delegate or run a nested
      loop, what is held across it and what is checked after it; the test that closes the window there.
- [ ] **Retained pointers**: everything native keeps after a call, as an ID or a pinned address, and who
      releases it. New callbacks, one per behaviour.
- [ ] **Quirks matched**: rows added to Upstream quirks, each with a test. Departures listed
      with their reason and a test.
- [ ] **Evidence**: what was run against real Tauri and where, what was only unit tested or read, and
      what stays unproven.
- [ ] **Ledger**: no row `ported` by its own translator; notes name every known difference; removed
      exported names listed as breaking.

## Slices

All of these are done. The list says in which order, and which pull requests belong together.

`T` translates, `S` also swaps. One row is one pull request.

| # | Slice | Upstream | Needs |
|---|---|---|---|
| 0 | **done here:** window state, styles, fullscreen, placement (S) | tao windows `window_state`, parts of `window`, `event_loop` | |
| 1 | Split `pkg/runtime/windows` into window, web view and adapter files; move COM and WebView2 bindings to `sys` (moves only) | | 0 |
| 2 | The same for `pkg/runtime/darwin`, with `!ios` tags | | |
| 3 | tao shared types: `event`, `event_loop`, `window` attributes, `monitor`, `icon`, `error` (T) | tao `src/*.rs` | |
| 4 | wry shared types, `permissions`, `custom_protocol_workaround` (T) | wry `src/*.rs` | |
| W1 | Window creation, size limits, position, monitors, DPI, undecorated shadow (S) | tao windows `window`, `monitor`, `dpi`, `util` | 1, 3 |
| W2 | Event queue, exit, session end, taskbar restart, focus, theme, nested frame refreshes (retain marker) (S) | tao windows `event_loop`, `runner`, `dark_mode` | W1 |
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
| `regex-automata` 10 MiB NFA size and `regex-syntax` nesting limits in `globset` | Go does not link `regex-automata` | `internal/port/gitignore` enforces nesting depth `<= 248` and a conservative estimated NFA budget `<= 10 MiB` (280 bytes/class, 32 bytes/other instruction), failing closed at `Builder.Build()` with an empty matcher; Go may refuse earlier than Rust, never later |
| `Path::components().collect::<PathBuf>()` / `PathBuf::push` on Windows verbatim paths (`\\?\...`) | `tauri/src/scope/fs.rs` is not in `port/upstream.json` yet; behavior depends on Rust's standard library | `internal/port/tauri/scope` (`collectPathComponents`) reproduces `rust-lang/rust` 1.100.1 (`20ddd0171`, `library/std/src/path.rs:1370-1408,710-775`, `library/std/src/sys/path/windows_prefix.rs:62-120`; identical `_push` logic in 1.98.1): verbatim prefixes (`Verbatim`, `VerbatimDisk`, `VerbatimUNC`) remove `.` and pop the preceding `Normal` component on `..` (dropping `..` at root), and because `_push` re-parses each chunk without a verbatim prefix, `/` inside a chunk also splits and triggers `.`/`..`/root; non-verbatim paths keep `..`. Re-verify when upgrading the compared Rust version. |
