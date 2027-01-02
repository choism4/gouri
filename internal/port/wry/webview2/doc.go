// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

// Package webview2 is the translation of src/webview2 of wry 0.57.4: mod.rs, util.rs and
// drag_drop.rs.
//
// The package does not import pkg/. Every native call goes through Sys, so tests on any
// system see the exact calls. NativeSys, for Windows only, is the real one. The runtime does
// not use this package yet.
//
// # Threads
//
// Every function, method and callback here runs on one user interface thread, like
// the !Send InnerWebView of upstream: a single-threaded apartment that the caller has
// locked with runtime.LockOSThread and that pumps messages. The container belongs to
// it, normally the parent too. The one exception is a RequestAsyncResponder, which any
// thread may use. The state of a web view therefore has no lock. Only the
// process-wide tables do (windows, boxes of the parent subclass and, in NativeSys, the
// callbacks, the options objects and the drop targets), as two such threads may exist.
// Reentrancy on the one thread is what the rules below are about.
//
// The thread lives as long as the process, or its owner closes its apartment before it ends:
// one CoUninitialize for each web view made (New initializes COM and, as upstream, never
// undoes it) and one OleUninitialize for each OleInitialize. Otherwise Windows closes the
// apartment while the thread ends, and releases objects of this package that COM still holds,
// such as the drop target of a window that WebView2 took out of the container. Rust can
// run there. Go cannot, and the process crashes without a message.
//
// The process needs the priority boost of Windows, which the Go runtime switches off and the
// event loop of tao switches on again. Without it a popup that the page opens can lose the
// filters of its custom protocols, and its request goes to the network. wry loses them as
// often in a process without the boost.
//
// # Ownership
//
// Line numbers are those of mod.rs. "Pin" is a reference held for one operation.
//
// Environment. Owned by InnerWebView (field env, 72). Either a clone of
// pl_attrs.environment (145) or the reference taken by the completion handler (392).
// pl_attrs owns its own reference, which New takes over and releases before it
// returns, on success and on failure, as the move in Rust does. WebView2 keeps
// private references of its own. Released last of the three fields of Drop.
//
// Environment options (373). Belong to the binding: made and released inside the
// statement that creates the environment, before the pump. WebView2 may keep a
// reference longer.
//
// Controller. Owned by InnerWebView (field controller, 70) from the completion
// handler on (428). A second reference is owned by the subclass of the parent (1444),
// for web views that fill it. Drop calls Close (84) and gives the field back after
// the window is gone; the subclass gives its reference back on WM_DESTROY or
// PARENT_DESTROY_MESSAGE of the parent (1421), whichever is first. When creation
// fails nobody calls Close: the last Release closes it.
//
// WebView. Owned by InnerWebView (field webview, 71) from CoreWebView2 on (486).
//
// Environment10, controller options and options3 (442). Local, released before the
// pump. Settings and Settings2 to 9 (680), Controller2 (2041), WebView13 and Profile
// (2055), WebView19 (1962). Local to one function.
//
// Completion handlers (392, 428). The COM object is owned by WebView2 once the
// create call returns, so it can outlive the wait, the function and the window, for as
// long as WebView2 keeps its reference. The
// receiving end is owned by the function. The object passed to Invoke is borrowed
// for the call; the handler takes a reference and either hands it to the receiver,
// or gives it back and answers E_UNEXPECTED if the receiver is gone. A second Invoke
// does nothing. See completion.
//
// Container window. A child of the parent window, so the parent destroys it. The
// InnerWebView owns it too if it is a child web view, and destroys it in Drop (86). It
// can die earlier: with its parent, or through window.close() in the page (732). A
// container that fills its parent outlives its web view, and so does the container
// of a web view whose creation failed.
//
// Parent subclass. Owned by the parent window. There is one slot per window (the ID
// and procedure are fixed), so a second web view that fills the same parent takes it
// over. The box it displaces is released, with its controller reference, when the slot
// is emptied, not when it is displaced. The reference data is a number, not an address;
// see parent_subclass.go.
//
// Drag and drop controller (74). Shared by InnerWebView and the subclass of the container
// (177). Whoever drops first takes it out of the shared cell. See DragDropCell.
//
// # Ownership: events
//
// The list has the owner, what it holds, the thread and when that is released. "UI" is
// the thread of the web view.
//
// Event handlers (558, 578, 730-914, 1006, 1085). WebView2 owns each COM object, the only
// reference after the add call returns, and with it the closure and the function of the
// application. WebView2 calls and releases it on UI: with the web view, after
// Controller.Close or the last Release. No token is kept, as upstream uses
// the same variable for all, so no handler is ever removed.
//
// What the closures hold. NewWindowRequested and WebResourceRequested have a reference to
// the environment (815, 1081), given back when WebView2 drops the handler. WindowCloseRequested,
// NewWindowRequested and WebResourceRequested have the container as a window with a life, not
// as a number. The others hold only the function.
//
// Sender and arguments of an event. Borrowed for the call. Each handler pins what it uses,
// because the function of the application can close the web view, and with it the last
// reference of WebView2. Two events keep the arguments longer, both below.
//
// New window request (817). The posted function owns the arguments, the deferral, and a
// reference to the opener and to the environment. All of it runs on UI, in a message of the
// container, after the event has returned, since a web view cannot be made inside an event.
// The four are released when the function has run. If the window ends before, the
// dispatcher releases them, and the function never runs. The opener in NewWindowFeatures
// is borrowed: Retain it to keep it. NewWindowResponseCreate moves one reference to the
// new web view to the function, which releases it after SetNewWindow.
//
// Web resource request (1085). The request, its headers, iterator, body and stream belong to
// the event. The arguments, the deferral and a reference to the environment outlive it, for
// the answer (1121). Upstream the responder owns them; here the dispatcher does, and
// the responder only has a key to them. So a responder may be used on any thread, or
// forgotten, and never releases a COM object on the wrong thread. They are released by
// the answer, or when the window ends. An answer on UI is given at once, inside the event if
// the application is that quick. An answer of another thread becomes a message.
//
//   - Used twice: the second answer finds nothing, as the first took the request out.
//   - Never used: the objects stay until the window ends. Upstream releases them, without
//     completing the deferral, when Rust drops the responder. Go has no such moment.
//   - Used after Close: a web view that fills its parent still has its container. The calls
//     fail then, which is ignored, and everything is released. As upstream.
//   - Used after the container ended: nothing happens.
//   - The message cannot be posted: the answer is lost, as upstream, and the objects stay
//     until the window ends.
//
// Response and its body (1239). The stream belongs to the response, which is released
// after SetResponse. SHCreateMemStream copies the bytes.
//
// Deferrals. Each is completed at most once, by the function that takes it out of the
// request, and not at all if the window ends first: there is no page left to wait. A
// panic of the new window function completes it with a refusal.
//
// Download operation (905). Released with the event. WebView2 owns the StateChanged
// handler with the completed function, for as long as the operation exists.
//
// Dispatcher. Belongs to the life of the container. It has the posted functions, the
// requests without an answer and one half of the drag and drop cell. The message has
// the number of a function, not its address, so a message that somebody else sends runs
// nothing. The queue of the window can lose a message, the dispatcher cannot lose its function.
// WM_NCDESTROY ends it: what has not run is released on UI, and later posts do nothing.
//
// Completion handlers of scripts (1462, 1477), cookies (1851), extensions (1549) and
// clearing data (1939). Owned by WebView2. The first and the third kind of wait
// have a receiver, like those above; see reply. The function of Eval is released after its
// one call, which can come after Close.
//
// Cookie manager, cookies and lists (1739-1913), Profile2, Profile7, Environment9, the
// request of LoadURLWithHeaders (1998). Local to one function.
//
// Drop targets (drag_drop.rs, 85). OLE owns a reference for each window, the controller
// another. The controller gives both back on UI: with Drop, or in WM_DESTROY of the
// container, while the windows below it exist. As upstream it does not revoke the target of
// a window that has ended, or that WebView2 has taken out of the container while closing.
// OLE keeps such a target, for the second kind until the apartment closes (see Threads).
// So a target reaches the function of the application only through dragDropListener, which is
// emptied then. The data object is borrowed for the call. The
// HDROP of DragEnter is not freed, as upstream; Drop frees its own.
//
// # Who sent it
//
// What upstream passes on about the sender. Permissions will be decided on it later.
//
//   - Message (1006): the address of the document, from Source of the arguments, as the
//     address of the request. No origin and no frame. A message whose address http does
//     not accept is dropped. After history.pushState, Source can refer to either the
//     document path or the new path. Forward what WebView2 supplies. The messages of
//     frames, of the same origin or not, go to an event of their frame object, which
//     upstream does not listen to: they never arrive.
//   - Custom protocol (1085): address, method, headers and body of the request. An Origin
//     or Referer is there only if the browser sent it. WebView2 also knows the kind of source,
//     document or worker, and of resource, which upstream does not read. No frame.
//   - Permission (558, 578): the kind only. WebView2 also has the address of who asks and
//     whether the user did something. The clipboard is allowed to everybody.
//   - New window (817): the address, size, position, and the web view of the opener. Not
//     whether the user did something, nor the name or the frame.
//   - Navigation (790): the address. Only of the top document; frames are not asked. Not
//     whether it is a redirect or the user did something. A custom protocol is asked for the
//     address before the refusal counts.
//   - Page load (762, 774) and title (738): what the web view says at that moment, not the
//     event. A navigation that failed counts as finished.
//   - Download (914): the address and the path. Not the page.
//
// # Windows that are gone
//
// Windows gives the number of a destroyed window to another one. So whether a handle may
// be used is a question of its own, apart from whether the web view is closed and its
// references are released. Each window has one windowLife for that, from the first
// use here to WM_NCDESTROY. The container and the parent of a web view are both such
// lives, and Reparent changes the second. The slot of the parent subclass belongs to the
// life, not to the number.
//
// CreateWindowExW returns 0 if the window is destroyed inside it, and Windows does not give
// the number out again before it returns. So the number it returns is that of the window
// it made. TestNativeWindowEndsInsideItsCreation shows this for the messages of the creation.
//
// The end of a container is reported by its class. A container whose class belongs to
// another module, and every parent, reports it through a small subclass with a procedure of
// its own. If the system refuses that for a container, creation fails with
// ErrContainerClass. It refuses it for a parent of another thread, and the slot too. Such
// a parent is used as long as the container is its child; its thread can destroy it at
// any moment, which no check here can prevent. The container ends a little later then,
// when this thread gets to its messages.
//
// Operations on a web view whose container is gone return ErrWebViewClosed instead
// of using the handle. Close still releases everything. HWND keeps returning the number.
//
// # Drop
//
// Drop runs once however many copies of the InnerWebView are closed, and in this
// order: revoke the drop targets, close the controller, destroy the container or
// detach from the parent, release controller, web view and environment.
//
// # Reentrancy
//
// A native call may dispatch messages, and in Gouri a handler may then close the web
// view or its window, which upstream excludes by queueing events. So an operation
// pins the objects it uses. It looks again whether the web view is open and the window
// exists before it uses a handle, and gives way if a handler has made the same change
// with a newer value. It does not look again between calls that only use pinned objects: the
// settings run as one batch, and SetPreferredColorScheme follows Profile. On a closed
// web view those return an error of WebView2.
//
// While a web view is made there is no InnerWebView to close. Host.IsClosed and the
// destruction of the container say that it is not wanted anymore. Creation then ends
// with ErrWebViewClosed and, unlike a failure, takes everything back it has made.
package webview2
