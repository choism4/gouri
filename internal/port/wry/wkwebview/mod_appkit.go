// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/mod.rs: what is behind cfg(target_os = "macos"), or
// written twice, for macOS and for iOS.

package wkwebview

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

// platformHalf is the part of new_ns_view and of the methods that macOS and iOS do not share.
type platformHalf interface {
	// firstWithDataStores is the major version that brought custom data stores and
	// inactiveSchedulingPolicy: macOS 14, iOS 17.
	firstWithDataStores() int
	hasElementFullscreen(major, minor int) bool
	// configure is what only iOS sets on the configuration.
	configure(c *creation)
	// newWebView makes the web view with its frame and background. The caller owns it.
	newWebView(c *creation, ivars *WryWebViewIvars) (ID, error)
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

// half is replaced on iOS by slice I4.
var half platformHalf = macOS{}

type macOS struct{}

func (macOS) firstWithDataStores() int { return 14 }

func (macOS) hasElementFullscreen(major, minor int) bool {
	return major > 12 || (major == 12 && minor >= 3)
}

func (macOS) configure(*creation) {}

func (macOS) newWebView(c *creation, ivars *WryWebViewIvars) (ID, error) {
	window, err := c.nsWindow()
	if err != nil {
		return 0, err
	}
	scaleFactor := mac.WindowBackingScaleFactor(window)
	sys.Release(window)

	var x, y int32
	var w, h uint32
	if bounds := c.attributes.Bounds; bounds != nil {
		position, err := toLogicalPosition(bounds.Position, scaleFactor)
		if err != nil {
			return 0, err
		}
		x, y = dpi.PixelI32(position.X), dpi.PixelI32(position.Y)
	}
	if c.isChild {
		if bounds := c.attributes.Bounds; bounds != nil {
			size, err := toLogicalSize(bounds.Size, scaleFactor)
			if err != nil {
				return 0, err
			}
			w, h = dpi.PixelU32(size.Width), dpi.PixelU32(size.Height)
		} else {
			frame := sys.ViewFrame(c.nsView)
			w, h = asU32(frame.Size.Width), asU32(frame.Size.Height)
		}
	}

	// Upstream quirk: the position is also used for a web view that fills the window. It moves the
	// web view inside its container.
	frame := NSRect{Size: NSSize{Width: float64(w), Height: float64(h)}}
	if c.isChild {
		frame.Origin = windowPosition(c.nsView, x, y, float64(h))
	} else {
		frame.Origin = NSPoint{X: float64(x), Y: -float64(y)}
	}
	webview := newObject(webviews, ivars, sys.AllocWryWebView,
		func(allocated ID) ID { return sys.InitWryWebView(allocated, frame, c.config) }, func() {})
	if webview == 0 {
		return 0, fmt.Errorf("%w: WryWebView", ErrNativeObject)
	}

	// Set the under-page background color for overscroll areas (public API, macOS 12+).
	// drawsBackground is already disabled on the config above, so the window background
	// shows through. This handles the color visible when scrolling past page bounds.
	if color := c.attributes.BackgroundColor; color != nil && c.osMajor >= 12 {
		setUnderPageBackgroundColor(webview, *color)
	}
	return webview, nil
}

func setUnderPageBackgroundColor(webview ID, c wry.RGBA) {
	mac.WebViewSetUnderPageBackgroundColor(webview,
		float64(c.R)/255, float64(c.G)/255, float64(c.B)/255, float64(c.A)/255)
}

func (macOS) arrange(c *creation, webview, preferences ID) {
	if c.isChild {
		// fixed element
		sys.ViewSetAutoresizingMask(webview, nsViewMinYMargin)
	} else {
		// Auto-resize
		sys.ViewSetAutoresizingMask(webview, nsViewHeightSizable|nsViewWidthSizable)
	}
	mac.WebViewSetAllowsBackForwardNavigationGestures(webview, c.attributes.BackForwardNavigationGesture)
	sys.SetBoolForKey(preferences, "tabFocusesLinks", true)
}

// prepareWindow removes the line under the title bar.
func (macOS) prepareWindow(c *creation) error {
	window, err := c.nsWindow()
	if err != nil {
		return err
	}
	defer sys.Release(window)
	if mac.WindowRespondsToSetTitlebarSeparatorStyle(window) {
		mac.WindowSetTitlebarSeparatorStyleNone(window)
	}
	return nil
}

func (macOS) inject(c *creation, w *InnerWebView) error {
	if err := c.open(); err != nil {
		return err
	}
	focused := c.attributes.Visible && c.attributes.Focused
	if c.isChild {
		sys.ViewAddSubview(c.nsView, w.webview)
	} else {
		// inject the webview into the window
		window, err := c.nsWindow()
		if err != nil {
			return err
		}
		defer sys.Release(window)

		if w.parentView = newWryWebViewParent(); w.parentView == 0 {
			return fmt.Errorf("%w: WryWebViewParent", ErrNativeObject)
		}
		if position := c.platform.TrafficLightInset; position != nil {
			if err := parentSetTrafficLightInset(w.parentView, window, position); err != nil {
				return err
			}
		}
		sys.ViewSetAutoresizingMask(w.parentView, nsViewHeightSizable|nsViewWidthSizable)
		sys.ViewAddSubview(w.parentView, w.webview)
		if err := c.open(); err != nil {
			return err
		}

		// Tell the webview receive keyboard events in the window.
		// See https://github.com/tauri-apps/wry/issues/739
		mac.WindowSetContentView(window, w.parentView)
		if focused {
			if err := c.open(); err != nil {
				return err
			}
			mac.WindowMakeFirstResponder(window, w.webview)
		}
	}

	// Hidden or unfocused webviews must not activate their containing application.
	if focused {
		if err := c.open(); err != nil {
			return err
		}
		if c.osMajor >= 14 {
			mac.AppActivate()
		} else {
			mac.AppActivateIgnoringOtherApps()
		}
	}
	return nil
}

func (macOS) setBackgroundColor(_ *InnerWebView, webview ID, color wry.RGBA) {
	// Disable the default white background using the same drawsBackground KVC key
	// as the transparent feature. On the webview instance (vs config) for runtime changes.
	// NOTE: Private API — drawsBackground is a private KVC key on WKWebView instance.
	sys.SetBoolForKey(webview, "drawsBackground", false)
	if major, _, _ := operatingSystemVersion(); major >= 12 {
		setUnderPageBackgroundColor(webview, color)
	}
}

func (macOS) isFlipped(view ID) bool { return mac.ViewIsFlipped(view) }

// setBounds does nothing for a web view that fills the window.
func (macOS) setBounds(w *InnerWebView, webview ID, bounds wry.Rect) error {
	if !w.isChild {
		return nil
	}
	window := sys.ViewWindow(webview)
	if window == 0 {
		return ErrWindowClosed
	}
	scaleFactor := mac.WindowBackingScaleFactor(window)
	sys.Release(window)
	position, err := toLogicalPosition(bounds.Position, scaleFactor)
	if err != nil {
		return err
	}
	size, err := toLogicalSize(bounds.Size, scaleFactor)
	if err != nil {
		return err
	}
	width, height := float64(dpi.PixelI32(size.Width)), float64(dpi.PixelI32(size.Height))

	parentView := sys.ViewSuperview(webview)
	if parentView == 0 {
		return ErrWindowClosed
	}
	defer sys.Release(parentView)
	mac.ViewSetFrame(webview, NSRect{
		Origin: windowPosition(parentView, dpi.PixelI32(position.X), dpi.PixelI32(position.Y), height),
		Size:   NSSize{Width: width, Height: height},
	})
	return nil
}

func (macOS) focus(webview ID) error {
	window := sys.ViewWindow(webview)
	if window == 0 {
		return ErrWindowClosed
	}
	defer sys.Release(window)
	mac.WindowMakeFirstResponder(window, webview)
	return nil
}

// focusParent gives the focus to the view of the window. A web view that fills the window has
// replaced that view, so then AppKit refuses, as upstream.
func (macOS) focusParent(window, nsView ID) { mac.WindowMakeFirstResponder(window, nsView) }

// print is print_with_options.
//
// Upstream quirk: the margins are written to the shared print settings of the application and stay there.
func (macOS) print(webview ID, options *wry.PrintOptions) error {
	if !mac.WebViewRespondsToPrintOperation(webview) {
		return nil
	}
	m := options.Margins
	mac.SharedPrintInfoSetMargins(float64(m.Top), float64(m.Right), float64(m.Bottom), float64(m.Left))
	window := sys.ViewWindow(webview)
	if window == 0 {
		return ErrWindowClosed
	}
	defer sys.Release(window)
	mac.WebViewRunPrintOperation(webview, window)
	return nil
}

// inspector is for the three devtools methods.
// taken from <https://github.com/WebKit/WebKit/blob/784f93cb80a386c29186c510bba910b67ce3adc1/Source/WebKit/UIProcess/API/Cocoa/WKWebView.mm#L1939>
func (macOS) inspector(webview ID, use func(ID)) {
	if tool := mac.WebViewInspector(webview); tool != 0 {
		defer sys.Release(tool)
		use(tool)
	}
}

// ReparentNSWindow is reparent. window is an ID.
//
// Upstream quirk: the web view keeps its frame, and the view and the container of the old window stay
// with InnerWebView, so FocusParent and SetTrafficLightInset work with the wrong ones.
func (w *InnerWebView) ReparentNSWindow(window any) error {
	nsWindow, ok := window.(ID)
	if !ok || nsWindow == 0 {
		return wry.UnsupportedWindowHandleError{}
	}
	return w.enter(func(webview ID) error {
		contentView := mac.WindowContentView(nsWindow)
		if contentView == 0 {
			return ErrWindowClosed
		}
		defer sys.Release(contentView)
		sys.ViewAddSubview(contentView, webview)
		return nil
	})
}

// SetTrafficLightInset is set_traffic_light_inset. It does nothing for a child web view.
func (w *InnerWebView) SetTrafficLightInset(position tao.Position) error {
	return w.enter(func(webview ID) error {
		if w.parentView == 0 {
			return nil
		}
		window := sys.ViewWindow(webview)
		if window == 0 {
			return ErrWindowClosed
		}
		defer sys.Release(window)
		parent := sys.Retain(w.parentView)
		defer sys.Release(parent)
		return parentSetTrafficLightInset(parent, window, position)
	})
}

// NSWindow is WebViewExtMacOS::ns_window. It returns an Owned, empty without a window.
func (w *InnerWebView) NSWindow() any {
	return w.owned(func(webview ID) ID { return sys.ViewWindow(webview) })
}

var _ wry.WebViewExtMacOS = (*InnerWebView)(nil)
