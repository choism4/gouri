// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

// Package webview2 is the translation of the first half of wry 0.57.4,
// src/webview2/mod.rs, and of src/webview2/util.rs: the container window, the
// WebView2 environment and controller, settings, theme, background color, memory
// usage level, DevTools, bounds, visibility, focus, reparenting and the version.
//
// The package does not import pkg/. Every native call goes through Sys, so tests on any
// system see the exact calls. NativeSys, for Windows only, is the real one. The second half
// (handlers, IPC, custom protocols, permissions, cookies, scripts, drag and drop,
// extensions) is slice W4 and plugs in through Handlers. The runtime does not use
// this package yet.
//
// # Threads
//
// Every function, method and callback here runs on one user interface thread, like
// the !Send InnerWebView of upstream: a single-threaded apartment that the caller has
// locked with runtime.LockOSThread and that pumps messages. The container belongs to
// it, normally the parent too. The state of a web view therefore has no lock. Only the
// process-wide tables do (windows, boxes of the parent subclass and, in NativeSys, the
// callbacks and the options objects), as two such threads may exist. Reentrancy on the
// one thread is what the rules below are about.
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
// Drag and drop controller (74). Shared by InnerWebView and, in W4, the subclass of
// the container. Whoever drops first takes it out of the shared cell. See
// DragDropCell.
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
