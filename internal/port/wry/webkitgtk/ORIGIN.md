# Who sent a message or a request

What WebKitGTK 4.1 says about the sender, and what wry 0.57.4 and this package make of it.

| What comes in | What the handler gets as sender | Where it is from |
|---|---|---|
| A message to `window.ipc` | the address of the request | `webkit_web_view_get_uri`, the address of the page in the top frame when the message is handled |
| A request to a custom scheme | the id of the web view | `webkit_uri_scheme_request_get_web_view`, compared with the web views that are open |
| | the address, the method, the body | the engine |
| | the headers, `Origin` with them | the engine, but a page can leave out or choose most of them |

| Both | `CommittedPage`, an extension of the request that wry does not have | `webkit_web_view_get_uri` at the last `WEBKIT_LOAD_COMMITTED` of the web view |

## What an application may build on

- **`CommittedPage` has the address of the page that was committed**, not of one that is only asked for, the number
  of the commit, and says on every thread whether the web view still shows that page. It is missing before the first
  commit. It names no frame, and it does not say that the initialization scripts have run. A change of the address
  without a commit, as with `history.pushState`, is not in it. The request for a page itself comes before its commit,
  so it has the page before.

- **The address of a message is that of the web view, not of the frame.** The signal
  `script-message-received` has only the value. `window.ipc` is made in the top frame alone, but
  `window.webkit.messageHandlers.ipc` is there in every frame. So a page in an `iframe`, also one from another
  origin, can send a message, and it comes in with the address of the page around it. An application that
  shows foreign frames cannot tell them apart by this address. wry has the same, and WebKitGTK 4.1 offers
  nothing better.
- **A message that was on its way during a navigation** comes in with the address the web view has then.
- **`Origin` is missing on requests that a page makes to its own origin**, `POST` and `PUT` too, and on the
  request for a page. A missing header proves nothing. A `POST` to another origin has it, from one custom scheme to
  another as well, and there it names the origin of the frame that asks, not of the page around it. Scenarios
  `scheme` and `order`, WebKitGTK 2.52.6.
- **Messages and commits come in order there.** The first message of a page came after its commit, one that was
  sent while it was left before the next commit, and none for the wrong page in forty navigations with messages in
  flight. Scenarios `order` and `flight`. It is a measurement of one version, not a promise of WebKit. The process
  swap between sites was off, as wry leaves it; `WebContextImpl.SwapsProcesses` reads it.
- **An empty id** means that the request belongs to no web view that is open here: its web view is closed, or WebKit
  has made the request without one.

The package makes no decision with any of this. It passes on what the engine says, and never takes the sender out
of the content of a message.

The origin of the page itself, and what happens to stored data when it changes, is in
[../wkwebview/ORIGIN.md](../wkwebview/ORIGIN.md).
