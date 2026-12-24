# Android runtime adapter

The generated host owns the JavaVM, lifecycle callbacks and two loopers.
The application passes the tao backend, its attached loop and the registered
wry pipe to `tauriruntimewry.NativeSystem`. The public application API is
still separate. No new native functions are required.

| Operation | Owner and lifetime |
| --- | --- |
| Start | The first activity registers with tao and wry. Start the runtime on the locked tao worker after registration of the UI pipe. The version query needs that pipe. Transfer the attached loop once. |
| Window | tao selects an available activity or launches the requested class from the named parent. Resolve its window manager in the consuming JNI frame. A configuration replacement keeps the lifetime. A recycled activity number fails the old lookup. |
| Webview | The shared builder forwards the HTTPS choice, attributes and handlers. Each creation callback borrows the current environment, activity and view. Return hook errors to wry, which logs them and continues as in main_pipe.rs. |
| Plugin | WithWebview passes a JniHandle on the runtime thread. Exec targets that logical view across rotation. RunOnAndroidContext uses wry's first activity and passes nil for an absent view. Without an activity, or when the pipe gives the call up, it calls dropped instead. FindClass returns a local class reference and clears Java failures through the host. No local reference survives the callback. |
| Exit | A configuration change leaves the logical window alive. The last terminal destroy requests exit. The sample mirrors the app plugin by preventing an immediate process exit and calling finishAffinity on the UI thread. The final destroy ends the loop. SceneRequested is iOS only. |

Registration can synchronously wait for its callback. To avoid deadlock,
UI-thread dispatch enters a nested local frame immediately. Workers use
the normal queue. Their plugin calls keep the logical activity across
configuration changes, including before a first view exists. A replacement
wakes them after registration and any rebuild. At most eight such calls
can wait per logical activity. An inline call can borrow the incoming
activity without the outgoing view while a rebuild is pending. A final
destroy invalidates the lifetime even when an ID is reused.
Admission failure, frame failure and shutdown complete
the callback once with nil arguments, outside the pipe lock.

For IPC the native AndroidX listener supplies the main-frame bit and
source origin. The current history entry supplies the committed address,
including the path, query and fragment. The runtime adds the configured
webview label as a typed CommittedSender extension. The page cannot set
the extension. Refuse uncertain deliveries as described in [A4](A4.md).
The native callback does not provide a per-document token. This cannot
distinguish two successive loads of the same URL or attest a later reply.
Custom scheme requests carry no main-frame IPC attestation.

The emulator comparison exercises the same page against pinned Tauri and
the Go runtime. The Go fixture supplies its own small command handler and
a stand-in for the app plugin. It checks class lookup, the JNI handle,
the committed sender, evaluation and a page event. Both traces must agree
through rotation and foregrounding. A VIEW intent then requests close and
each process must log one final exit before cleanup. Rotation in this
activity uses configChanges. The separate recreation probes and host tests
exercise replacement. These checks do not cover a physical device, a
production plugin or a complete Tauri command and capability stack.

On Back the AndroidX listener checks the frame, source origin and history
entry again for each message. A restored main document can send without
rerunning an initialization script. A subframe or mismatched source still
fails. The headless test supplies the provider observations for A, B and A
again. It cannot establish whether a particular WebView caches a page or
which messages the provider delivers during navigation.

Closing the runtime inside the window creation hook defers teardown until
the outer call returns. Android still owns the activity. The runtime must
release its window and any pending webview. If the UI thread has yet to
drain the queued creation, the subsequent close cancels that construction.
A panic in the window hook unwinds before the webview is queued. The shared
runtime retains historical IDs as upstream does. An ID alone owns no JNI
references and does not keep an entry in the live window store.

A VIEW intent for `https://example.org/document` starts the application
of `port/reference/runtime-window/document` instead, with the whole
manager on the web view of the emulator. The page gets large channel
answers once. A subframe with the invoke key, a request without the value
of its document and one with the value of the last document are refused.
The listener drops the message of the subframe without an answer, so the
page waits five seconds for none. WebView does not show the body of a
request, so these requests to the scheme carry nothing in theirs. Each
step writes PASS or FAIL. This run has no counterpart with Tauri here;
the macOS comparison has one.
