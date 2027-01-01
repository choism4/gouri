# Window and event commands on the desktop port

Set `Options.WindowEvents.Commands` to the binder that has the other public commands (step 8 of
port/ADOPTION.md). The adapter then registers the two public plugins there, once. They keep their
options, argument names, defaults, error codes and aliases. The application still has one list of windows
(window.go), and the manager of the port still has the only table of listeners. The port stays opt-in.

Files: plugin_window.go has the window commands, window_events.go registers the plugins and has `Emit`
and `EmitTo`, page_events.go tells a page about its window. The Go callbacks and the answer to a close
request belong to step 9 (events.go).

## Threads

A window command runs as one turn of the owner thread, so the window that has the label at its start is
the one that it changes. The request may have been cancelled while it waited; then nothing runs. Creating
a window does not hold the owner thread, because it waits for the loop if the label has just become free.
`Emit` and `EmitTo` work on every goroutine, before `Run` too, and wait for nobody. A controller or an
emitter that the application brings itself runs where it is called, as today.

## One event, two surfaces

A page can listen in two ways. The public scripts listen to DOM events named `gouri://<event>`. Tauri's
own commands (`plugin:event|listen` of the port) register a callback ID with the manager. An event goes
once to each surface; a page that listens on both has two subscriptions.

The order of `EmitTo` is: the DOM event in every page, then the callback IDs, then the Go listeners. An
event that a Go listener sends therefore comes after the one it answers, everywhere. A page that goes
meanwhile is no error. The Tauri side refuses names outside its grammar; those reach the DOM only.

Events of a window (`tauri://resize`, `move`, `focus`, `blur`, `scale-change`, `theme-changed`, `drag-*`,
`close-requested`) reach the callback IDs, then the DOM of that window, then the Go callbacks. Except for
`close-requested`, both come to a page in one script, because every script costs time while the window
changes. So promises that a callback resolves go on after the DOM event.
An error inside a page is only logged. If a page of the window takes no script at all, that is logged too,
and the other pages and the Go listeners still get the event. If it is the page of another window that
listens to this one, the other pages still get it, but the Go listeners do not, as in Tauri.
For `close-requested` this holds for every page.
`tauri://destroyed` reaches the DOM of all remaining windows, once, after the Go callback.

## Differences

Where the public plugins and Tauri 2.12.7 agree, the port does the same. Elsewhere the public commands stay
as they are, and Tauri's own commands stay as Tauri has them:

| Subject | Public commands and DOM events | Tauri 2.12.7 |
| --- | --- | --- |
| create | Flat arguments. The answer is an object with the label. | Takes `options`, answers nothing (window/plugin.rs). |
| exists, list | Extensions. Labels come in the order of creation, also from `get_all_windows`. | Only `get_all_windows`, in no particular order. |
| Setters | Take the public field names and `value`. | `value` only. |
| `internal_toggle_maximize` | The same as `toggle_maximize`. | Checks first whether the window is resizable and maximizable. |
| Target of an event | An object is reduced to its label. Empty and `*` mean all. An unknown label is `ERR_NOT_FOUND`. | Typed targets. No matching listener is no error. |
| Payload | `null` for nil, an empty list for a nil slice. | As serialized. |
| `focus`, `blur` | `true`, `false` | `null` |
| `destroyed` | `{"label"}` to all remaining windows | `null` to listeners of that window |
| `close-requested` | Also when the application has refused, then with `{"blocked":true}` (needs step 9). | `null` |
| `resize` | Not for a size of zero, for example of a minimized window. | Also zero. |
| JavaScript listener that decides about closing | A flag per window, set by `set_close_listener`. | The presence of a listener. |
| New document | Its callbacks and the flag are cleared. | Stay until the webview closes. |

Differences between the port and the current backends that this step cannot take away:

* The position of a drag is physical on every system, as in Tauri. The current macOS backend sends points.
* `scale-change` always has `size`. The current Windows and Linux backends send only `scaleFactor`.
* A window flag that a system cannot change is no error, as in Tauri. The current backends answer
  `ERR_UNSUPPORTED`.
* A window that ends gets no `destroyed` itself. The current backends still start that script in its page
  while they take it down.
* Before `Run`, and with a goroutine that the main thread waits for, `Emit` no longer waits for the main
  thread.

## A new document

Callback IDs belong to one document. With the sender rule (`Webview.OnDocumentEnd`) they go when the port
sees the end of the document. Without it, on the base of this change, they go at the start of the next
page. A cleanup for a webview that has been replaced does nothing, and a registration that a navigation
overtakes fails instead of putting an old callback into the new page.

## Not shown

The tests run the real application, manager and runtime on windows in memory. They do not press a native
close button, drag a file or load a page. Without step 9 `set_close_listener` answers with an error.
