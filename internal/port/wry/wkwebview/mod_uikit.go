// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/mod.rs, iOS branches.
// Common creation, scripts, protocols, cookies and destruction stay in M3.
package wkwebview

import (
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/internal/port/wry/wkwebview/ios"
)

// The archive implements the native interface, including the common selectors.
// Aliases let the host marshal cookies without another conversion layer.
type NativeCookie = nativeCookie
type CookieProperty = cookieProperty
type UIKitHost interface {
	webkit
	SetLimitsNavigationsToAppBoundDomains(ID)
	Color(*wry.RGBA) ID // retained, nil requests systemBackgroundColor
	SetOpaque(ID, bool)
	SetViewBackground(ID, ID)
	ScrollView(ID) ID // retained
	SetBounces(ID, bool)
	BecomeFirstResponder(ID)
}

type UIKitWindowHandle struct{ UIView ID }
type uiParent struct{ wry.HasWindowHandle }

// The shared constructor uses the NSView alias for both platforms.
func (p uiParent) WindowHandle() (any, error) {
	if p.HasWindowHandle == nil {
		return nil, nil
	}
	raw, err := p.HasWindowHandle.WindowHandle()
	if err != nil {
		return nil, err
	}
	h, ok := raw.(UIKitWindowHandle)
	if !ok {
		return nil, nil
	}
	return AppKitWindowHandle{NSView: h.UIView}, nil
}

type UIKitBackend struct{ Backend }

// InstallUIKit binds the process host once on the application thread.
func InstallUIKit(host UIKitHost) {
	if !host.IsMainThread() || sys != nil {
		panic("invalid UIKit WebKit installation")
	}
	sys, half = host, uiKit{host}
}
func (b UIKitBackend) New(window wry.HasWindowHandle, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return b.build(window, a, p, false)
}
func (b UIKitBackend) NewAsChild(window wry.HasWindowHandle, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return b.build(window, a, p, true)
}
func (b UIKitBackend) build(window wry.HasWindowHandle, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes, child bool) (wry.InnerWebView, error) {
	platform := *p
	platform.WebViewConfiguration = nil
	return result(newWithHandle(b.Delegates, uiParent{window}, a, &platform, child))
}

type uiKit struct{ host UIKitHost }

func (uiKit) firstWithDataStores() int { return 17 }
func (uiKit) hasElementFullscreen(major, minor int) bool {
	return major > 15 || major == 15 && minor >= 4
}
func (u uiKit) configure(c *creation) {
	if c.platform.LimitNavigationsToAppBoundDomains && c.osMajor >= 14 {
		u.host.SetLimitsNavigationsToAppBoundDomains(c.config)
	}
}
func (uiKit) afterJavaScript(c *creation) {
	sys.SetBoolForKey(c.config, "allowsInlineMediaPlayback", true)
}
func (u uiKit) newWebView(c *creation, ivars *WryWebViewIvars) (ID, error) {
	if err := c.open(); err != nil {
		return 0, err
	}
	ivars.delegates = accessoryState{ivars.delegates, c.platform.InputAccessoryViewBuilder}
	frame := sys.ViewFrame(c.nsView)
	view := newObject(webviews, ivars, sys.AllocWryWebView, func(id ID) ID { return sys.InitWryWebView(id, frame, c.config) }, func() {})
	if view == 0 {
		return 0, ErrNativeObject
	}
	color := u.host.Color(c.attributes.BackgroundColor)
	if color == 0 {
		sys.Release(view)
		return 0, ErrNativeObject
	}
	defer sys.Release(color)
	u.host.SetOpaque(view, false)
	if !c.isChild {
		u.host.SetViewBackground(c.nsView, color)
	}
	u.host.SetViewBackground(view, color)
	return view, nil
}
func (u uiKit) arrange(_ *creation, view, _ ID) {
	sys.ViewSetAutoresizingMask(view, uint(ios.FlexibleWidth|ios.FlexibleHeight))
	scroll := u.host.ScrollView(view)
	defer sys.Release(scroll)
	u.host.SetBounces(scroll, false)
}
func (uiKit) prepareWindow(c *creation) error { return c.open() }
func (uiKit) inject(c *creation, w *InnerWebView) error {
	if err := c.open(); err != nil {
		return err
	}
	sys.ViewAddSubview(c.nsView, w.webview)
	return nil
}
func (u uiKit) setBackgroundColor(w *InnerWebView, view ID, rgba wry.RGBA) {
	color := u.host.Color(&rgba)
	defer sys.Release(color)
	if !w.isChild {
		u.host.SetViewBackground(w.nsView, color)
	}
	if !w.closed {
		u.host.SetViewBackground(view, color)
	}
}

// Preserve wry's non-flipped bounds calculation even on UIKit. SetBounds,
// Focus, printing and inspector calls have no iOS implementation.
func (uiKit) isFlipped(ID) bool                           { return false }
func (uiKit) setBounds(*InnerWebView, ID, wry.Rect) error { return nil }
func (uiKit) focus(ID) error                              { return nil }
func (u uiKit) focusParent(window, _ ID)                  { u.host.BecomeFirstResponder(window) }
func (uiKit) print(ID, *wry.PrintOptions) error           { return nil }
func (uiKit) inspector(ID, func(ID))                      {}
