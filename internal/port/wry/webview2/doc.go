// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Package webview2 is the pure-Go translation of slice W3 (first half of
// wry 0.57.4, src/webview2/mod.rs, and src/webview2/util.rs): container window,
// WebView2 environment, controller, settings, theme, background color, memory
// usage level, DevTools, bounds, visibility, focus, reparent, and version.
//
// This package carries no build tags and does not import pkg/. All Win32 and
// WebView2 calls go through the Sys interface declared in win32.go so headless
// tests on any OS can verify call order, error cleanup, COM reference counts,
// and reentrant close handling. The real implementation on top of
// internal/port/sys/webview2 is deferred to the W3 swap slice.
//
// # Ownership, retained references, and release threads (wry 0.57.4)
//
//   - InnerWebView: owned by caller (WebView); single owner; Close() (Drop,
//     mod.rs:76-89) runs on the owning UI thread, guarded against double close
//     and close-during-reentrancy.
//   - Container HWND (WRY_WEBVIEW): owned by InnerWebView when isChild is true
//     (DestroyWindow in Close(), mod.rs:84-86); owned by the parent HWND when
//     isChild is false.
//   - env (Environment): owned by InnerWebView (cloned from pl_attrs.environment
//     or received from CreateCoreWebView2EnvironmentWithOptions). Environment()
//     returns an AddRef'd clone. Released in Close() or on error/close-during-pump
//     on the owning UI thread.
//   - controller (Controller): owned by InnerWebView; parent subclass holds a
//     second AddRef'd clone when !isChild (mod.rs:1444). Controller() returns an
//     AddRef'd clone. Close() invokes controller.Close() then Release() on the
//     owning UI thread; the subclass clone is released on WM_DESTROY or
//     PARENT_DESTROY_MESSAGE (mod.rs:1421-1427).
//   - webview (WebView2): owned by InnerWebView (from controller.CoreWebView2()).
//     WebView() returns an AddRef'd clone. Released in Close() or on error on
//     the owning UI thread.
//   - EnvironmentOptions, ControllerOptions, ControllerOptions3, Environment10,
//     Settings/Settings2..6/9, Controller2, WebView13, Profile, WebView19:
//     local to the calling function and released via defer before return on the
//     owning UI thread.
//   - Parent subclass (ParentSubclassID): attached to the parent HWND when
//     !isChild. dwRefData stores an opaque uint64 ID (never a Go pointer) looked
//     up in a mutex-guarded map holding the cloned Controller. Removed and
//     released once on WM_DESTROY or PARENT_DESTROY_MESSAGE on the owning UI
//     thread.
//   - W4 plug-ins (drag_drop_controller, event registration tokens, completion
//     handlers): deferred to W4; plug into W4Hooks.
//
// # W4 plug-in points (out of scope for W3)
//
//   - W4Hooks.AttachHandlers: attach_handlers, attach_ipc_handler,
//     attach_custom_protocol_handler, clipboard and permission_handler
//     (mod.rs:554-627, 721-1281).
//   - W4Hooks.AddInitScript: add_script_to_execute_on_document_created
//     (mod.rs:549-552, 1462-1473).
//   - W4Hooks.LoadURLWithHeaders: load_url_with_headers (mod.rs:638-640,
//     1607-1609, 1998-2027).
//   - W4Hooks.LoadExtensions: load_extensions (mod.rs:662-668, 1549-1568).
//   - W4Hooks.AttachDragDrop: SetAllowExternalDrop(false), DragDropController,
//     and main-thread dispatcher subclass (mod.rs:172-184, 1290-1362).
package webview2
