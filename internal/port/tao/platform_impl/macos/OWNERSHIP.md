# Who owns what in the macOS window

Read from tao 0.37.3, `src/platform_impl/macos/{window,window_delegate,monitor,view}.rs` and `util`, before the
translation was written. "Main" is the main thread.

| Object | Retained by | Released by | Thread |
|---|---|---|---|
| **Delegate** (`TaoWindowDelegate`) | `Window.delegate`, a `Retained` in a `MainThreadBound`; in Go a cell that copies of a `Window` share | `Drop for Window`: first `close`, then the field | main, handed over if the caller is elsewhere |
| | each block queued by `toggle_full_screen_async` and `set_maximized_async` | the block, after it has run | main |
| | `performSelectorOnMainThread:` between the two halves of the theme change | Foundation, after the call | main |
| | **not** by the window: `NSWindow.delegate` is weak, and `windowWillClose:` sets it to nil | | |
| | **not** by the notification centre, which watches for the theme | | |
| **Window** (`TaoWindow`) | `State.ns_window`. `setReleasedWhenClosed(false)`, so `close` does not release it | the state, when the delegate is deallocated | main |
| | AppKit, while it is on screen or in a transition | AppKit | main |
| | `performSelector:withObject:afterDelay:`, after a failed start in fullscreen | Foundation, after the call, or `windowWillClose:`, which cancels it | main |
| | every queued `DpiChangedProxy`, and the queued `Destroyed` | whoever takes the event from the queue | main |
| **View** (`TaoView`) | `State.ns_view`, and the window as its content view | the state; the window when it is deallocated | main |
| | **not** its window: `ViewState.ns_window` is a `Weak` | | |
| **Marked text** | Tao copies the attributed string. Go keeps only its UTF-16 length, the only field read. | replaced on each interpreted key, mark or unmark, dropped with the view | main |
| **Input event** | AppKit for the callback, plus the array passed to `interpretKeyEvents:`. The current event for cancel is retained separately. | callback pool and caller. The queue gets only Go values. | main |
| **Text input arguments** | caller. The view copies characters before queuing anything. | caller | main |
| **Tracking rectangle** | NSView. Its numeric tag belongs to the view state. | removed before adding another, or with the view | main |
| **Cursor state** | the view, in an `Arc` | the view | main |
| | the delegate only in a `Weak`; when the view is gone, setting the cursor does nothing | | |
| **Input context** | `State.input_context`, an `IdRef` from `alloc`/`init` | the state | main |
| **View input context** | the getter in `unmarkText` takes a temporary reference through `discardMarkedText` | same callback, including a nested close | main |
| **Shared state** (`State`, `ViewState`, `WindowState`) | the Objective-C object, as its ivars | `dealloc`, fields in order of declaration | main |
| **Display** (`MonitorHandle`) | nobody: it is a number, and the display can go away at any time | | any |
| **Screen** (`NSScreen`) | the function that asked for it | the same function, on return | main; `MonitorHandle` hands its question over if the caller is elsewhere |
| **Display mode** (`CGDisplayMode`) | each `NativeDisplayMode`; `Clone` retains | `Drop` of each | any |
| | `State.fullscreen` and `State.target_fullscreen`, inside `Fullscreen::Exclusive` | when the field is replaced, and with the state | main |
| **Buttons, screens, colours, strings, events** | the function that asked for them (`Retained` from a getter) | the same function, on return | main |

## How that is written in Go

- **Every getter of the `appkit` interface returns a reference the caller owns**, or 0. The caller releases
  it, as `Retained` does, and `defer sys.Release` stands where Rust drops the value.
- **The state lives in Go and is found from `self`.** It is removed in `dealloc`, which runs the drops in
  upstream's order and then calls `super`. Until then it is there, whoever holds the last reference.
- **One rule keeps everything alive during a call.** `Window.onMain` holds a reference to the delegate for as
  long as the method runs, and `enterDelegate`, `enterWindow` and `enterView` do so for every callback. The
  delegate owns the state, and the state owns the window, the view and the input context, so nothing a method
  uses can go away under it. Rust needs no such reference: there an application cannot drop the window from
  inside a method, because events are buffered while one runs.
- **`WindowState.closed` says the window has been closed**, by the application or by AppKit, for the window,
  its delegate and its view. `windowWillClose:` sets it just before `Destroyed`. A window can be closed before
  it has a delegate; then `close` sets it, which the class overrides for that. After that no method of `Window`
  runs, no callback of the delegate or the view does anything, and `Window.Close` only gives back the delegate.
  A method that goes on after a native call looks at it before it shows, moves or attaches anything. A held
  reference is safe to call, but may be to a closed window.
- **A reference that a Go value can be copied with is in a cell** (`ownedRef`) that the copies share: the
  delegate in `Window`, the window in `DpiChangedProxy` and in `Destroyed`. The first release empties it for all of them.
- **A queued block owns a reference** and gives it back when it has run. If it could not be queued, the
  reference is released at once.
- **`Fullscreen` follows the rule for closable handles.** The caller keeps the one it passes in,
  `SetFullscreen` clones it, and checks for an empty handle after cloning.

## What an application can do from inside

AppKit calls the delegate from inside `setFrame:`, `setStyleMask:`, `makeKeyAndOrderFront:`, `close` and
others. Upstream collects the events and runs the application later. `AppState` may do the same or call it at
once, so each operation has to stand three things:

- **The window is closed.** What the operation does after that must not show the window again, capture a display
  or queue anything. What the operation that was cut short has taken is given back: a display it captured, and
  the presentation options. A fullscreen session that was complete before stays as upstream leaves it.
- **The same operation is called again.** `setFullscreen` keeps the later wish and applies it when the first is
  done, and so do the size limits with a later limit. A size that is asked for inside a limit or simple
  fullscreen stays; both limits are set all the same. Simple fullscreen stops, and leaves the later call its
  result. In all cases the outcome is that of upstream, where the later call runs after the first.
- **Another window does the same.** The presentation options belong to the application. `presentation.go` keeps
  the changes that are in force, in order. If one is cut short and another window has changed the options since,
  that window takes over what was saved, and restores it when it leaves; else they come back at once. Two windows
  that both entered completely each restore what they found, as upstream does.
- **It panics.** The panic is logged and does not pass through AppKit.

`Destroyed` is the last event of a window, also when it is closed inside the callback that made another.

## Departures from upstream

- A block that waits in the main queue does nothing if the window was closed before it ran, and closing cancels
  a delayed `toggleFullScreen:`. Upstream sends these messages to the closed window,
  which puts it back on the screen in fullscreen. See Departures in port/ARCHITECTURE.md.
- The queued `Destroyed` holds its window. The id of a window is its address, and upstream can give both to
  a new window first, which then gets the `Destroyed` of the closed one.
- A failed system call is an error, not a panic, and changes no state: a display that was captured is given
  back, a window that was moved to it is moved back, and the call can be made again. The queued toggle comes
  first for that, which nobody can see, since it never runs at once.
- `SetSimpleFullscreen` returns false for a window that is on no screen, before it changes anything.
- `VideoModes` leaves out a mode whose pixel encoding it does not know. Upstream panics.

## Application and event loop

Create the loop on the locked initial thread before creating windows. The
application singleton and registered Objective-C classes belong to the process.
The loop owns the delegate. The delegate property on the application is weak.
Only the current main-thread loop receives callbacks. Setting the delegate does
not change the existing window delegate or view ownership.

* Each call to RunReturn holds a handler until LoopDestroyed or a panic.
  Every panic is logged with its place where it happens. The first one stops the
  application and posts a dummy event. It resumes in Go after the native run
  call returns, or at the start of the next RunReturn if no run was on. AppKit
  does not return from terminate:, so applicationWillTerminate: ends the process
  with code 2 if there is a panic. A second RunReturn replaces the handler
  but keeps the control flow, including a previous exit code, as in tao.
* The owner closes the loop explicitly after its last run. Copies share the
  same state. A close inside a callback requests a stop and delays disposal
  until the native call returns. Disposal disconnects senders, detaches the
  delegate if still installed, releases it, invalidates and releases the timer
  and observers, and closes undelivered wrappers on the main thread.
* Each proxy clone creates a separate source. A plain copy shares that source.
  Proxy.Close and loop disposal serialize with SendEvent. Invalidation removes
  the run loop's reference before releasing the creator's reference. No CF
  context contains a Go pointer. Proxies are the only cross-thread API.
* QueueEvent transfers the wrapper. A DPI proxy keeps its own window reference
  through delivery. A callback can close the window, in which case the loop
  discards any resize reply. An interrupted batch drops every remaining proxy.
  Redraw requests contain only the ID.
* A call of the delegate while the handler runs waits in the queue. If it came
  too late for the pass, the loop is woken after the handler has returned; the
  loop of a dialog would use up an earlier wake. Window and user events that
  come during a dialog in the last events of a pass have no such wake, as in
  tao: under Wait they stay until something else happens. Without a handler, between two runs, user
  events stay in their queue and all other events are dropped, as in tao.
* One loop per process is what is tested. After the first loop is closed another
  one can be created, but nothing shows that AppKit reports the launch again,
  without which it does not start.
* The Dock tile owns its content view, which retains the progress indicator.
  Its state is removed at dealloc. An asynchronous update copies the progress
  and state before it is queued. It draws for the loop that is current then, and
  does nothing without one; tao needs no loop for this.

The view supplies drawRect through HandleRedraw and queues its other events
in order. Text input, pointer and drag events from the view belong to M5.
