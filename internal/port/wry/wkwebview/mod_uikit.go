// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/mod.rs: what is behind cfg(target_os = "ios"). Every system builds it
// for the tests.

package wkwebview

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/wry"
)

type uiKit struct{}

func (uiKit) viewOf(handle any) ID {
	h, _ := handle.(UIKitWindowHandle)
	return h.UIView
}

func (uiKit) firstWithDataStores() int { return 17 }

func (uiKit) hasElementFullscreen(major, minor int) bool {
	return major > 15 || (major == 15 && minor >= 4)
}

func (uiKit) configure(c *creation) {
	// <https://developer.apple.com/documentation/webkit/wkwebviewconfiguration/limitsnavigationstoappbounddomains>
	// Available: macOS 11+, iOS 14+
	if c.platform.LimitNavigationsToAppBoundDomains && c.osMajor >= 14 {
		ui.ConfigurationSetLimitsNavigationsToAppBoundDomains(c.config, true)
	}
}

func (uiKit) afterJavaScript(c *creation) {
	sys.SetBoolForKey(c.config, "allowsInlineMediaPlayback", true)
}

func (uiKit) newWebView(c *creation) (ID, error) {
	webview := c.initWebView(sys.ViewFrame(c.nsView))
	if webview == 0 {
		return 0, fmt.Errorf("%w: WryWebView", ErrNativeObject)
	}
	// Without a background color the webview stays opaque and white, flashing before the
	// page paints, so fall back to the system background to follow the current appearance.
	var color ID
	if rgba := c.attributes.BackgroundColor; rgba != nil {
		color = uiColor(*rgba)
	} else {
		color = ui.SystemBackgroundColor()
	}
	defer sys.Release(color)
	ui.ViewSetOpaque(webview, false)
	if !c.isChild {
		ui.ViewSetBackgroundColor(c.nsView, color)
	}
	ui.ViewSetBackgroundColor(webview, color)
	return webview, nil
}

func uiColor(c wry.RGBA) ID {
	return ui.ColorWithRGBA(float64(c.R)/255, float64(c.G)/255, float64(c.B)/255, float64(c.A)/255)
}

func (uiKit) arrange(_ *creation, webview, _ ID) {
	sys.ViewSetAutoresizingMask(webview, uiViewFlexibleWidth|uiViewFlexibleHeight)

	// disable scroll bounce by default
	scrollView := ui.WebViewScrollView(webview)
	defer sys.Release(scrollView)
	ui.ScrollViewSetBounces(scrollView, false)
}

func (uiKit) prepareWindow(*creation) error { return nil }

func (uiKit) inject(c *creation, w *InnerWebView) error {
	sys.ViewAddSubview(c.nsView, w.webview)
	return nil
}

func (uiKit) setBackgroundColor(w *InnerWebView, webview ID, rgba wry.RGBA) {
	nsView := sys.Retain(w.nsView)
	defer sys.Release(nsView)
	color := uiColor(rgba)
	defer sys.Release(color)
	if !w.isChild {
		ui.ViewSetBackgroundColor(nsView, color)
	}
	ui.ViewSetBackgroundColor(webview, color)
}

// isFlipped is false, although the origin of a UIView is its top left corner.
//
// Upstream quirk: bounds turns y around on iOS, so it is wrong for a web view that does not fill its parent.
func (uiKit) isFlipped(ID) bool { return false }

// These do nothing on iOS, as upstream.
func (uiKit) setBounds(*InnerWebView, ID, wry.Rect) error { return nil }
func (uiKit) focus(ID) error                              { return nil }
func (uiKit) print(ID, *wry.PrintOptions) error           { return nil }
func (uiKit) inspector(ID, func(ID))                      {}

func (uiKit) focusParent(window, _ ID) { ui.WindowBecomeFirstResponder(window) }

var _ wry.WebViewExtIOS = (*InnerWebView)(nil)
