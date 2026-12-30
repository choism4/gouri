# Who owns what in the WKWebView backend

Read from wry 0.57.4, `src/wkwebview/mod.rs` and the classes in `src/wkwebview/class`, before the translation
was written. Everything here belongs to the main thread, except where the last column says otherwise.

| Object | Retained by | Released by | Thread |
|---|---|---|---|
| **Web view** (`WryWebView`) | `InnerWebView.webview` | `Drop for InnerWebView`, after `removeFromSuperview` | main |
| | the view it is in: the container, or the parent of a child web view | `removeFromSuperview` | main |
| | the title observer (`object`) | the observer, when it is deallocated | main |
| | the navigation delegate, only if there is a page load handler | the delegate, when it is deallocated | main |
| | a responder that has not been called yet | the responder: when it has answered, or when the application drops it | any |
| **Configuration** | the caller, for a popup or an application that brings its own; else the function that makes the web view | that function, when it returns, also with an error | main |
| | **not** by the web view, which copies it. A copy shares the store, the scheme handlers, and the controller and the preferences if they had been read before | | |
| **Content controller** | `InnerWebView.manager` | `Drop` | main |
| | the configuration, and every web view made from it | WebKit | main |
| | the message delegate (`controller`) | the delegate, when it is deallocated | main |
| **Data store** | `InnerWebView.data_store`, the configuration, WebKit | `Drop` | main |
| **Proxy endpoint, proxy configuration** | the function that made them; the data store has its own reference to the configuration | that function, on return. Upstream gives neither back | main |
| **Preferences, web page preferences** | the function that asked for them | the same function, on return | main |
| **Message delegate** (`WryWebViewDelegate`) | `InnerWebView.ipc_handler_delegate`, only of the web view that added it | `Drop` | main |
| | the controller, under the name `ipc`. With the line above for the controller this is a cycle | `removeScriptMessageHandlerForName`, by the last web view on the controller, if that is the one that added it | main |
| **Title observer** | `InnerWebView.document_title_changed_observer` | `Drop`; `dealloc` removes the observation first | main |
| | **not** by the observed web view | | |
| **Navigation, UI and download delegate** | `InnerWebView` | `Drop` | main |
| | **not** by the web view: `navigationDelegate` and `UIDelegate` are weak | | |
| | the download delegate also by the navigation delegate | the navigation delegate | main |
| **Download, its request, navigation actions and responses** | WebKit; a callback only borrows them | WebKit | main |
| **Window WebKit asked for** (`NewWindow`): window, web view and window delegate | the list `new_windows`, one reference each | `windowWillClose:`, which removes the entry | main |
| | the window keeps its content view, and **not** its delegate, which is weak | the window | main |
| **The list `new_windows`** | the UI delegate, and the delegate of every window in it. The second is a cycle | the last window that closes | main |
| **Web view returned for a new window** | WebKit, which gets it autoreleased | WebKit | main |
| **Opener and configuration given to the new window handler** | the callback, which lends them | the callback, on return. An application that keeps one uses `Owned.Clone` | main |
| **Decision and completion handlers** | WebKit; each is called exactly once before the callback returns | WebKit | main |
| **Scheme handler**, one per scheme | the configuration and its copies | WebKit | main |
| | the reference of `new`, which upstream never gives back | nobody | |
| **Protocol functions** | `WEBVIEW_STATE`, under the id of the web view | `Drop`, as its first step | any |
| **Scheme task** | WebKit, until it is finished or stopped | WebKit | main |
| | a responder that has not been called yet | the responder, see the web view | any |
| **Container** (`WryWebViewParent`) | `InnerWebView.parent_view` | `Drop` | main |
| | the window, as its content view. `Drop` leaves it there, empty | the window | main |
| **Parent view** (`ns_view`) | `InnerWebView.ns_view`; the caller only lends it | `Drop` | main |
| **Window** | nobody here: it is asked of the view each time, and can be missing | | main |
| **Pending scripts** | `InnerWebView` and the navigation delegate, in an `Arc` | the delegate empties it on the first commit | main |
| **Blocks** (script result, cookies, stores) | WebKit, which copies them, and the function that made them | the function on return; WebKit after the call | main |
| **Input accessory view** (iOS) | the application, if it keeps one. The builder returns an `Owned`, whose reference is used up | the autorelease pool of UIKit's call | main |
| **Sender of a request** (`WKFrameInfo`) | WebKit; read once and copied. Its web view is weak | WebKit | main |
| **Requests, URLs, strings, colours, cookies** | the function that made them or asked for them | the same function, on return | main |

`Drop` runs in this order: forget the protocol functions of the id; count the controller down; if this was the
last web view on it, remove `ipc`; take the web view out of its view; then drop the fields in the order of their
declaration: web view, controller, store, parent view, message delegate, title observer, navigation, download and
UI delegate, container. The two `retain` calls at the end of `Drop` do not leak anything: in objc2 0.6 `retain`
returns a `Retained`, which is dropped at once.

## How that is written in Go

- **Every getter of the native interfaces returns a reference the caller owns**, or 0, and `defer sys.Release`
  stands where Rust drops the value.
- **The state of an object lives in Go and is found from `self`**, and is removed in `dealloc`.
- **One rule keeps everything alive during a call.** `InnerWebView.enter` holds the web view while a method
  runs, and `enterObject` holds the object while one of its callbacks runs. So the application may close the web view
  from inside any of them, and the last reference is given back on the way out.
- **Go values can be copied, a `Retained` cannot.** So `InnerWebView` has one private pointer to everything it owns,
  as `Owned` has. All copies are the same web view, and `Close` on any of them closes it for all.
- **There is one `Close`.** It is the only place that gives back what `InnerWebView` holds, it is also what a
  constructor calls that fails half way, and only its first call does anything.
- **A pending responder owns nothing native.** The main-thread registry holds the task and its URL while
  the application has the responder. Stopping the task or closing its web view removes it and cancels its
  request. If the application is already sending its one response, it has claimed those references with
  an atomic state transition. It gives them back on the main thread after the last call returns. If that
  cleanup cannot be queued, the next protocol callback on the main thread performs it.
- **The task is in the registry before anything is asked of it**, so a stop is noticed while the request is
  still being read.
- **A scheme handler belongs to the configuration alone.** The reference of `new` is given back.

- **The web view is allocated before the preferences are read**, as upstream, and initialized after the configuration is
  complete. WebKit crashes if a web view is released in between. So a constructor that fails there initializes it first.

## Exceptions

An Objective-C exception cannot be unwound through a Go frame, and `recover` does not see it. `objc.Try` is the
boundary: it runs the message in an `NSInvocationOperation`, which catches the exception in Foundation and keeps it. It is
used where upstream calls `objc2::exception::catch`:

| Message | When WebKit raises | What happens then, as upstream |
|---|---|---|
| `setURLSchemeHandler:forURLScheme:` | invalid scheme, one of its own, or one with a handler | the constructor returns `URLSchemeRegisterError` |
| `addScriptMessageHandler:name:` | the controller has a handler `ipc`, also one that the application added | the old handler stays, the new web view gets no messages |
| `didReceiveResponse:`, `didReceiveData:`, `didFinish` | the task was stopped | the answer ends there |

There is no way to ask a controller whether it has a handler of some name, so this cannot be refused before the message.
`evaluateJavaScript:` has a result that `NSJSONSerialization` may raise for; that is asked before, with
`isValidJSONObject:`.

## An answer that comes late

Upstream keeps a map from the address of the task to a UUID and compares the UUID, because the address of a stopped
task can be used again for a new one. In Go the registry maps the address to a `*schemeTask`, and the responder has
that pointer. A new task at the same address is another pointer.

| When the answer comes | Upstream | Here |
|---|---|---|
| after `webView:stopURLSchemeTask:` | dropped, the UUID is gone | dropped, the pointer is gone |
| after the web view was closed | dropped, the id is gone from `WEBVIEW_STATE` | dropped, and the task is released on closing |
| after a new task got the address | dropped, the UUID is another one | dropped, the pointer is another one |
| stopped between the response, the data and the end | checked before each message | checked before each message |
| on another thread | sent on that thread, with an exception boundary for each WebKit message | same, using an autorelease pool on the responding thread |

Only the main thread accesses the registry and the web view. A response checks its own atomic state
before each message. WebKit can stop the task during a message, including while the caller waits for the
main thread. The task and URL stay alive, and `objc.Try` catches any exception from that message.
An earlier response finishing at a reused address cannot remove the new entry.

## Windows that a page opens

The list of windows is shared with the delegates of the windows in it, as upstream's `Rc`. So a popup stays open after
the web view that opened it was closed. Each entry owns one window, web view and delegate. Both the NSWindow
delegate and the WKWebView UI delegate are weak references to that same object.

Installing the UI delegate also changes two permission defaults for allowed popups. This is a reading of
[WebKit main][setter], not a measurement on a shipping macOS version. For requests that reach the
[default UI client][defaults], WebKit silently grants storage access and refuses device orientation and motion
access. The popup delegate implements neither permission method, so the Cocoa UI client instead prompts for
[storage access][storage] and, when enabled, [device orientation and motion][motion].

[setter]: https://github.com/WebKit/WebKit/blob/717218dfd56d132a020e98f6e99066b0dfaec56e/Source/WebKit/UIProcess/API/Cocoa/WKWebView.mm#L1081-L1088
[defaults]: https://github.com/WebKit/WebKit/blob/717218dfd56d132a020e98f6e99066b0dfaec56e/Source/WebKit/UIProcess/API/APIUIClient.h#L171-L214
[storage]: https://github.com/WebKit/WebKit/blob/717218dfd56d132a020e98f6e99066b0dfaec56e/Source/WebKit/UIProcess/Cocoa/UIDelegate.mm#L574-L579
[motion]: https://github.com/WebKit/WebKit/blob/717218dfd56d132a020e98f6e99066b0dfaec56e/Source/WebKit/UIProcess/Cocoa/UIDelegate.mm#L1309-L1320

Unlike wry 0.57.4, the popup delegate handles `webViewDidClose:`. It asks AppKit to close only its own window
and keeps the sending web view alive through WebKit’s call. AppKit termination and runtime shutdown also
request a close. Repeated requests during a close do nothing. The title bar and all these paths converge on
`windowWillClose:`, which removes the entry before releasing its objects. The application’s `NewWindowCreate`
web view keeps its own delegate. Closing its page does not close the managed native window.

`windowWillClose:` gives up what can be the last references to the window that is just closing. The window is kept until
the autorelease pool of the caller ends.

A window can also be closed while it is still being opened. Upstream attaches the delegate after the web view was
made and adds the window to the list after it was shown, so such a window is shown again or never leaves the list. Here
the delegate is made first and attached as the first thing that happens to the window, and the window is in the list from
then on. After each further call the function asks whether the window was closed. If it was, nothing more is done with
it, its references are given back, and WebKit gets no web view. This is a departure.

An application can answer with a web view of its own. In Rust its type is `Retained<WKWebView>`. Here every native object
travels in an `Owned`, so the class of the object is asked, and anything else is refused. The reference is used up in both
cases.

## iOS

One implementation serves both systems, also for the real calls in `webkit_darwin.go`. What differs is behind the interface in
`half.go`, and `uikit_ios.go` has the calls to UIKit. On iOS there is no container: the web view is a subview of the view of
the application, which only lends it. When the scene goes, tao destroys the window; the application closes the web view, before or
after that, and makes a new one for the next window. The colour of the background is set on a view that a call before it
may have made the application close, so the function has a reference to it of its own; the first test run found this missing.

## Every question gets an answer

WebKit raises an exception when a decision handler is dropped without a call, and a page waits for ever for a file panel
that never answers. Where upstream panics or an application handler panics, the callback logs it and gives the answer that
allows nothing: the navigation, the download, the permission or the panel is refused.

A page load handler that panics does not keep the scripts back: they run as if it had returned.

## Where the application can run inside a call

`setContentView:`, `addSubview:`, `makeFirstResponder:`, `activate`, `removeFromSuperview`, `setFrame:` and
`setHidden:` can call the window delegate. The cookie functions run the main run loop until WebKit answers. After each
of these:

- the constructor asks whether the window is still there, before it attaches or shows anything, and gives everything
  back if it is not;
- a method uses only the references it took before.

Every handler of the application can also close the web view it is called for: navigation, page load, downloads,
permission, new window, drag and drop. The object that called it stays alive until its callback returns. The file panel
runs the main run loop until the user answers.
