// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream: what stands for cfg(target_os = "macos") and cfg(target_os = "ios") in
// src/wkwebview/mod.rs. mod_appkit.go and mod_uikit.go have the two translations.

package wkwebview

import "github.com/choism4/gouri/internal/port/wry"

// platformHalf is the part of new_ns_view and of the methods that macOS and iOS do not share.
type platformHalf interface {
	// viewOf is the view in a raw window handle of the platform, borrowed, or 0 for any other handle.
	viewOf(handle any) ID
	// firstWithDataStores is the major version that brought custom data stores, their proxies and
	// inactiveSchedulingPolicy: macOS 14, iOS 17.
	firstWithDataStores() int
	hasElementFullscreen(major, minor int) bool
	// configure and afterJavaScript are what only iOS sets on the configuration.
	configure(c *creation)
	afterJavaScript(c *creation)
	// newWebView initializes the web view, with creation.initWebView, and sets its background. The caller
	// owns it.
	newWebView(c *creation) (ID, error)
	arrange(c *creation, webview, preferences ID)
	prepareWindow(c *creation) error
	inject(c *creation, w *InnerWebView) error
	setBackgroundColor(w *InnerWebView, webview ID, color wry.RGBA)
	isFlipped(view ID) bool
	setBounds(w *InnerWebView, webview ID, bounds wry.Rect) error
	focus(webview ID) error
	focusParent(window, nsView ID)
	print(webview ID, options *wry.PrintOptions) error
	inspector(webview ID, use func(ID))
}

// half is replaced in tests.
var half = nativeHalf()
