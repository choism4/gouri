# Who owns what in the WebKitGTK backend

Read from wry 0.57.4, `src/webkitgtk`, and the crates gtk 0.18.2, glib 0.18.5 and webkit2gtk 2.0.2. Everything
belongs to the thread of GTK, except where it says otherwise.

| Object | Reference held by | Given back by |
|---|---|---|
| **Web view** | `InnerWebView.webview` | `Close`, after `gtk_widget_destroy` |
| | the container it is in | GTK, when the web view is destroyed or taken out |
| | a method while it runs (`InnerWebView.enter`) | the same method |
| | a script that is running, a signal that is being sent | WebKit, GObject |
| | WebKit, for one that is returned from `create`: a reference of its own | WebKit |
| | the first web view of a context with automation: `WebContextImpl.automationView` | `WebContextImpl.Close` |
| **Web context** | `WebContextImpl.context` | `WebContextImpl.Close` |
| | every web view made with it | WebKit |
| **Website data manager** | the web context; `Factory.New` until it returns | WebKit; `Factory.New` |
| **Settings, content manager, inspector, cookie and security manager** | the web view or its context. Here they are only borrowed for one call | WebKit |
| **Scheme request** | `schemeRequests`, from the call of the handler to the answer | the answer, or `Close` of the web view. If the web view is only destroyed with its parent, the request stays, and an answer goes to WebKit |
| **Navigation action, policy decision, permission request, download, drag data** | WebKit or GTK. A callback borrows them | WebKit or GTK |
| **Opener that a new window handler gets** | the callback, which lends it. An application that keeps it uses `Owned.Clone` | the callback, on return |
| **Web view in `NewWindowResponseCreate`** | the `Owned` of the application, which is empty after the callback | WebKit |
| **Window for a page that opens one with `Allow`** | GTK, until it is destroyed | GTK |
| **Its web view** | the map `related` of the opener's `create` handler | the `destroy` handler of the window, or the next web view for the same window |
| **GTK window of an X11 web view** | `x11Data.gtkWindow` | `x11Data.close` |
| **X11 window of a child** | `x11Data.x11Window` | `x11Data.close` |
| **GDK window for an X11 window** | `createGTKWindow` until it returns, then the GTK window | GTK |

## Handlers

A Go function that was given to a signal is found through a number. The entry is removed by the destroy notify of
the closure, so it lives exactly as long as GObject can call it. `gtk_widget_destroy` takes every handler off the
web view. The handlers on the content manager, on the web context and on a download live as long as these.

- A handler on the web view cannot run after `Close`. One that is running goes on, and the web view stays alive
  until it has returned.
- The message handler is on the content manager. It does not hold the web view, and does nothing once that is gone.
- The scheme and download handlers are on the web context, so they run for the other web views of it as long as
  one is open.
- `CommittedPage` holds no object of WebKit, only a counter in Go. The entry in `pages` goes with `Close`, or when the web
  view is destroyed with its parent.
- An idle function runs once, also after `Close`. Each of them checks what it needs.

## Threads

Only `RequestAsyncResponder.Respond` and `CommittedPage.IsCurrent` may be called on every thread. The first moves to the thread of GTK with an idle
function. All other methods return `wry.NotMainThreadError` elsewhere.
