# iOS runtime adapter

The entry point supplies the tao loop once, on the UIKit main thread,
to `tauriruntimewry.NativeSystem(loop)`. The same loop creates windows.
RunReturn uses Run on iOS. There is one UIApplicationMain and no
second application delegate. The shared runtime supplies the requested
scene ID, badge clamping, app-bound navigation, input accessory callback,
link preview, data store and content process termination handling.

| Value | Owner and validity |
| --- | --- |
| Scene and connection options | tao retains the pair while delivering EventSceneRequested. The runtime passes the borrowed pair to the application for that call only. The first scene and scenes requested for existing windows stay with tao. |
| UIView and controller | The tao window owns both. The UIKit handle lends the root view to WebKit. WithWebview takes a temporary retain on the controller because Go permits a callback to close its window. |
| WKWebView and WKUserContentController | RawWebView and Manager each return an Owned. WithWebview lends both pointers and the controller to the plugin, then releases the controller, manager and view, also on panic. A missing pointer cancels the callback. The owner runs inline. A worker waits for a valid borrow or an error if the borrow fails, the window disappears or shutdown drops the message. The worker gets the acknowledgement before the callback runs. |
| New window | The shared Darwin backend hands the owned WebKit reference to the new-window response. It is independent of WithWebview. |
| Message sender | The WKFrameInfo snapshot must identify this web view. The runtime forwards its address, main-frame flag and configured label to the manager on both Apple systems. The manager refuses subframes. A missing or foreign sender is logged and dropped. A custom protocol request receives no such attestation. |

The tauri side consumes `WebviewIOS.IOSWebviewHandles()` in its plugin
bridge. It must finish using the pointers before returning. A plugin that
needs to keep an object takes its own retain. No UIKit object goes into
the message queue as a bare pointer for a later callback.

The GitHub simulator comparison installs a runtime variant of the
scene sample using the same executable. It uses the runtime to open a
window, borrows all three handles, loads the embedded page from the
tauri scheme and delivers commands through WebKit messages. It compares
the page response, event and lifecycle across rotation and a trip to the
home screen with the pinned Tauri app. The earlier direct WebKit
comparisons remain separate.

The arm64 build and Swift link cannot prove launch, rendering or UIKit
lifetime. The headless tests cover reentrant close, rejected incomplete
borrows, event routing and the message boundary. The runtime variant does
not exercise live plugins or multiple simultaneous scenes.

A fifth copy of the executable runs the application of
`port/reference/runtime-window/document` with the whole manager on the
real web view. It checks that the page gets large channel answers once,
and that a subframe with the invoke key, a request without the value of
its document and one with the value of the last document are refused. It
also checks that the address of each commit is the one the document has
at its start. Each step writes PASS or FAIL. This copy has no counterpart
with Tauri here; the macOS comparison has one.
