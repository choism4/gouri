// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/webview.rs: what with_webview passes on. The type of each
// system has its own name here. On Linux it is the webkit2gtk::WebView and on Android the JniHandle, as
// wry gives them.

package tauriruntimewry

// WindowHandleMacOS is the raw handle of a window of macOS with borrowed pointers. The port of tauri
// and that of wry know it by its methods.
type WindowHandleMacOS struct{ View, Window uintptr }

func (h WindowHandleMacOS) NSView() uintptr   { return h.View }
func (h WindowHandleMacOS) NSWindow() uintptr { return h.Window }

// WebviewMacOS holds borrowed pointers to a WKWebView, its WKUserContentController and its NSWindow.
type WebviewMacOS struct{ Webview, Manager, NSWindow uintptr }

// MacOSWebviewHandles returns the three pointers, for packages that do not import this one.
func (w WebviewMacOS) MacOSWebviewHandles() (webview, manager, window uintptr) {
	return w.Webview, w.Manager, w.NSWindow
}

// WebviewIOS holds borrowed pointers to a WKWebView, its WKUserContentController and its UIViewController.
type WebviewIOS struct{ Webview, Manager, ViewController uintptr }

// IOSWebviewHandles returns the three pointers. The port of tauri does not import this package and knows
// the value by this method.
func (w WebviewIOS) IOSWebviewHandles() (view, manager, controller uintptr) {
	return w.Webview, w.Manager, w.ViewController
}

// WebviewWindows holds the ICoreWebView2Controller and the ICoreWebView2Environment, as wry has them.
type WebviewWindows struct{ Controller, Environment any }

// borrowIOS lends all three handles as a unit. A closed WebKit object
// cannot be passed to the plugin bridge, even as a null placeholder.
func borrowIOS(handles WebviewIOS, view, manager, controller func()) (any, func()) {
	release := func() { controller(); manager(); view() }
	if handles.Webview == 0 || handles.Manager == 0 || handles.ViewController == 0 {
		release()
		return invalidIOSBorrow{}, nil
	}
	return handles, release
}

type invalidIOSBorrow struct{}

func (invalidIOSBorrow) Error() string { return "iOS webview is unavailable" }
