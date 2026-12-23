# Who owns what in the WKWebView backend

Read from wry 0.57.4, `src/wkwebview/mod.rs` and the classes in `src/wkwebview/class`, before the translation
was written. Everything here belongs to the main thread, except where the last column says otherwise.

| Object | Retained by | Released by | Thread |
|---|---|---|---|
| **Web view** (`WryWebView`) | `InnerWebView.webview` | `Drop for InnerWebView`, after `removeFromSuperview` | main |
| | the view it is in: the container, or the parent of a child web view | `removeFromSuperview` | main |
| | the title observer (`object`) | the observer, when it is deallocated | main |
| | the navigation delegate, in the closures it makes of the handlers (slice M4) | the delegate, when it is deallocated | main |
| | a responder that has not been called yet | the responder: when it has answered, or when the application drops it | any |
| **Configuration** | the caller, for a popup or an application that brings its own; else the function that makes the web view | that function, when it returns, also with an error | main |
| | **not** by the web view, which copies it. A copy shares the store, the scheme handlers, and the controller and the preferences if they had been read before | | |
| **Content controller** | `InnerWebView.manager` | `Drop` | main |
| | the configuration, and every web view made from it | WebKit | main |
| | the message delegate (`controller`) | the delegate, when it is deallocated | main |
| **Data store** | `InnerWebView.data_store`, the configuration, WebKit | `Drop` | main |
| **Preferences, web page preferences** | the function that asked for them | the same function, on return | main |
| **Message delegate** (`WryWebViewDelegate`) | `InnerWebView.ipc_handler_delegate`, only of the web view that added it | `Drop` | main |
| | the controller, under the name `ipc`. With the line above for the controller this is a cycle | `removeScriptMessageHandlerForName`, by the last web view on the controller, if that is the one that added it | main |
| **Title observer** | `InnerWebView.document_title_changed_observer` | `Drop`; `dealloc` removes the observation first | main |
| | **not** by the observed web view | | |
| **Navigation, UI and download delegate** (slice M4) | `InnerWebView` | `Drop` | main |
| | **not** by the web view: `navigationDelegate` and `UIDelegate` are weak | | |
| | the download delegate also by the navigation delegate | the navigation delegate | main |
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
- **There is one `Close`.** It is the only place that gives back what `InnerWebView` holds, it is also what a
  constructor calls that fails half way, and only its first call does anything.
- **A responder owns nothing native.** Go cannot see that an application has dropped one, so what it holds
  upstream would never come back. The task is held by a registry on the main thread instead. It leaves the registry
  when it is answered, when WebKit stops it, and when its web view is closed; after that, a responder finds nothing
  and does nothing.
- **A scheme handler belongs to the configuration alone.** The reference of `new` is given back.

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
| on another thread | sent on that thread; an exception from WebKit is caught | handed to the main thread and checked there |

The last line is a departure. A Go program without cgo cannot catch an Objective-C exception, and WebKit raises one
for a message to a stopped task. Stopping happens on the main thread, so there the check and the message cannot be
separated. The application sees one difference: `Respond` returns before the answer is sent if it is called on
another thread.

## Where the application can run inside a call

`setContentView:`, `addSubview:`, `makeFirstResponder:`, `activate`, `removeFromSuperview`, `setFrame:` and
`setHidden:` can call the window delegate. The cookie functions run the main run loop until WebKit answers. After each
of these:

- the constructor asks whether the window is still there, before it attaches or shows anything, and gives everything
  back if it is not;
- a method uses only the references it took before.
