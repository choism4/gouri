# The origin of the page

The origin decides which stored data a page sees, and what `window.location.origin` and the `Origin` header say.
Read from `tauri` 2.12.7 (`src/protocol/mod.rs`, `origin`) and wry 0.57.4; the Gouri column is the runtime of today.

| System | Tauri | Gouri today |
|---|---|---|
| macOS, iOS | `tauri://localhost` | `gouri://localhost` (macOS) |
| Linux | `tauri://localhost` | `gouri://localhost` |
| Windows | `http://tauri.localhost`, or `https://` with `useHttpsScheme` | `gouri://localhost` |
| Android | the same as Windows | none |

The other schemes follow the same rule: `asset://localhost` and `ipc://localhost` on macOS, iOS and Linux,
`http(s)://asset.localhost` and `http(s)://ipc.localhost` on Windows and Android. During development both use the
address of the development server, so nothing changes there.

## What this slice does

The web view backend does not choose an origin. It loads the address it is given, registers the schemes it is given,
and passes the address of a request on as WebKit has it. `tauri://localhost/x` arrives as `tauri://localhost/x`: the
rewriting for Windows and Android (`custom_protocol_workaround`) has no part on macOS and iOS. So the origin equals
Tauri's as soon as the caller passes `tauri`.

## Who sent a request

The address, the `Origin` header and the text of a message come from the page. So each message also has a
`wry.RequestSender` in its extensions, which upstream does not have. WebKit fills it from `WKScriptMessage.frameInfo`: the
address of the document in the frame that sends, whether the frame is in the web view that the handler belongs to, and
whether it is the main frame there. It is read when the message arrives, before any code of the application. A window that a page opened shares
the handlers of its opener; its frames do not count as the opener's, also
after the opener is closed.

A request to a custom protocol has no `wry.RequestSender`. WebKit names its frame only in the private `_frame` of the
task. wry does not read that, and neither does this package. A caller that needs the sender must refuse the request or
have another proof.

wry accepts what `-[WKWebViewConfiguration setURLSchemeHandler:forURLScheme:]` accepts. WebKit raises an exception for a
scheme it handles itself (`http`, `https`, `file`, `about`, `data`, `blob`, `ws`, `ftp`, `javascript` and others), for one
that does not match `[A-Za-z][A-Za-z0-9+.-]*`, and for one that has a handler; case does not count. wry catches it and
returns `UrlSchemeRegisterError`, and so does this package, see OWNERSHIP.md.

## What an application with stored data notices if Gouri changes its origin

WebKit and WebView2 store all of this by origin. A new origin starts empty. Nothing is deleted: the old data stays on the
disk under the old origin, where the page can no longer reach it.

| Data | After the change |
|---|---|
| `localStorage`, `sessionStorage` | empty |
| IndexedDB, Cache Storage, OPFS | empty |
| Service workers | not registered. They need a secure `http(s)` origin, so on macOS and Linux there are none now either |
| Cookies set by the page | by host, not by origin. `localhost` stays the host on macOS and Linux. On Windows the host changes from `localhost` to `tauri.localhost`. Whether an engine keeps cookies for a page on a custom scheme at all was not measured |
| Permissions the user gave the page (camera, microphone) | asked again where the web view remembers them |

It also notices what is not storage:

| Rule | After the change |
|---|---|
| A server that allows `Origin: gouri://localhost` | refuses the page until it allows the new origin |
| A CSP or a page that names `gouri:` | does not match. The configuration of a Tauri application already names the Tauri forms |
| Code that compares `location.origin` or `location.protocol` | code written for Gouri fails, code written for Tauri starts to work |
| Mixed content on Windows | with `http://tauri.localhost` requests to `http:` addresses are allowed, with `https://` they are not |

An application that moves from Tauri to Gouri has the opposite problem today: its data is under Tauri's origin, and Gouri
does not look there. The same origin is needed to find it, but it is not enough. The data store has to be the same too: on
macOS the default store belongs to the bundle identifier, on Windows it is the user data folder.

Whether to move the data of existing Gouri applications, or to let them keep the old origin with an option, is a decision
for the swap. It is not made here.

## Not proven

The Tauri column is read from the source and seen in recordings of a Tauri application on macOS and Windows. The storage
table follows from the origin rules of the web platform; no migration of a real profile has been tried.
