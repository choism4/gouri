// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5: what src/lib.rs, src/window/macos.rs and src/monitor/macos.rs
// call on macOS.

//go:build darwin && !ios

package tauriruntimewry

import (
	"log/slog"
	"os"

	o "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/internal/port/wry/wkwebview"
)

// NativeSystem is the System of macOS.
func NativeSystem() System { return systemMacOS{} }

type systemMacOS struct{ UnsupportedSystem }

// The tests need these types without the package of the real windows.
type (
	screenID         = macos.ID // an NSScreen, retained for the caller
	windowAttributes = macos.PlatformSpecificWindowBuilderAttributes
)

func (systemMacOS) OS() OS { return OSMacOS }

// CurrentThread tells the main thread from the others, which is all that the runtime asks.
func (systemMacOS) CurrentThread() uint64 {
	if objc.IsMainThread() {
		return 1
	}
	return 0
}

func (systemMacOS) NewEventLoop(EventLoopOptions) (tao.EventLoop, error) {
	return tao.NewEventLoop(macos.Backend{})
}

func (systemMacOS) RunReturn(loop tao.EventLoop, handler tao.EventHandler) (int32, error) {
	return loop.Platform().(*macos.EventLoop).RunReturn(handler), nil
}

func (systemMacOS) Exit(code int32) { os.Exit(int(code)) }

func (systemMacOS) Icons() tao.IconBackend             { return noIcons{} }
func (systemMacOS) Windows() tao.PlatformWindowBackend { return macos.Backend{} }
func (systemMacOS) Webviews() wry.WebViewBackend       { return wkwebview.Backend{} }
func (systemMacOS) WebContexts() wry.WebContextFactory { return nil }

func (systemMacOS) BuilderAttributes(a PlatformAttributes) tao.PlatformSpecificWindowBuilderAttributes {
	out := macos.DefaultPlatformSpecificWindowBuilderAttributes()
	out.Parent = macos.ID(a.ParentWindow)
	out.TitlebarTransparent = a.TitlebarTransparent
	out.TitleHidden = a.TitleHidden
	out.FullsizeContentView = a.FullsizeContentView
	out.HasShadow = a.HasShadow
	out.TrafficLightInset = a.TrafficLightInset
	out.AutomaticTabbing = a.AutomaticTabbing
	out.TabbingIdentifier = a.TabbingIdentifier
	return out
}

func macWindow(w *tao.Window) *macos.Window { return w.Inner().(*macos.Window) }
func macTarget(t tao.EventLoopWindowTarget) *macos.EventLoopWindowTarget {
	return t.Platform().(*macos.EventLoopWindowTarget)
}
func macWebview(w *wry.WebView) wry.WebViewExtMacOS { return w.Inner().(wry.WebViewExtMacOS) }

func (systemMacOS) WindowHandle(w *tao.Window) (any, error) {
	return appKitHandle(uintptr(macWindow(w).NSView())), nil
}

func appKitHandle(view uintptr) any { return wkwebview.AppKitWindowHandle{NSView: wkwebview.ID(view)} }

func (systemMacOS) DisplayHandle(target tao.EventLoopWindowTarget) (any, error) {
	return macTarget(target).RawDisplayHandleRWH06()
}

func (systemMacOS) RawWindow(*tao.Window) tauriruntime.RawWindow { return tauriruntime.RawWindow{} }

func (systemMacOS) WorkArea(m tao.MonitorHandle) PhysicalRect {
	inner, ok := m.Inner().(interface{ NSScreen() (screenID, bool) })
	if !ok {
		return MonitorWorkAreaMacOS(nil, m)
	}
	screen, ok := inner.NSScreen()
	if !ok {
		return MonitorWorkAreaMacOS(nil, m)
	}
	// tao gives a reference away (into_raw), and upstream never releases it.
	defer objc.Release(o.ID(screen))
	return MonitorWorkAreaMacOS(&NSScreenInfo{
		Frame:        rectF64(objc.SendRect(o.ID(screen), objc.Sel("frame"))),
		VisibleFrame: rectF64(objc.SendRect(o.ID(screen), objc.Sel("visibleFrame"))),
	}, m)
}

func rectF64(r objc.NSRect) NSRectF64 {
	return NSRectF64{X: r.Origin.X, Y: r.Origin.Y, Width: r.Size.Width, Height: r.Size.Height}
}

func (systemMacOS) SetEnabled(w *tao.Window, enabled bool) {
	if err := WindowSetEnabledMacOS(cocoaWindow{}, uintptr(macWindow(w).NSWindow()), enabled); err != nil {
		slog.Error("tauri-runtime-wry: set_enabled", "err", err)
	}
}

func (systemMacOS) IsEnabled(w *tao.Window) bool {
	return WindowIsEnabledMacOS(cocoaWindow{}, uintptr(macWindow(w).NSWindow()))
}

func (systemMacOS) Center(w *tao.Window) {
	WindowCenterMacOS(cocoaWindow{}, uintptr(macWindow(w).NSWindow()))
}

func (systemMacOS) Webview(_ *tao.Window, w *wry.WebView) (any, func()) {
	native := macWebview(w)
	webview, manager, window := native.RawWebView().(wkwebview.Owned), native.Manager().(wkwebview.Owned), native.NSWindow().(wkwebview.Owned)
	return WebviewMacOS{uintptr(webview.Get()), uintptr(manager.Get()), uintptr(window.Get())}, func() {
		window.Release()
		manager.Release()
		webview.Release()
	}
}

func (systemMacOS) NewWindowWebview(w *wry.WebView) (any, error) {
	return macWebview(w).RawWebView(), nil
}

func (systemMacOS) Reparent(w *wry.WebView, window *tao.Window) error {
	return macWebview(w).ReparentNSWindow(wkwebview.ID(macWindow(window).NSWindow()))
}

// taoActivationPolicy is tao_activation_policy.
func taoActivationPolicy(policy tauriruntime.ActivationPolicy) macos.ActivationPolicy {
	switch policy {
	case tauriruntime.ActivationPolicyAccessory:
		return macos.Accessory
	case tauriruntime.ActivationPolicyProhibited:
		return macos.Prohibited
	default:
		return macos.Regular
	}
}

func (systemMacOS) SetActivationPolicy(loop tao.EventLoop, policy tauriruntime.ActivationPolicy) {
	loop.Platform().(*macos.EventLoop).SetActivationPolicy(taoActivationPolicy(policy))
}

func (systemMacOS) SetActivationPolicyAtRuntime(target tao.EventLoopWindowTarget, policy tauriruntime.ActivationPolicy) {
	macTarget(target).SetActivationPolicyAtRuntime(taoActivationPolicy(policy))
}

func (systemMacOS) SetActivateIgnoringOtherApps(loop tao.EventLoop, ignore bool) {
	loop.Platform().(*macos.EventLoop).SetActivateIgnoringOtherApps(ignore)
}

func (systemMacOS) SetDockVisibility(loop tao.EventLoop, visible bool) {
	loop.Platform().(*macos.EventLoop).SetDockVisibility(visible)
}

func (systemMacOS) SetDockVisibilityAtRuntime(target tao.EventLoopWindowTarget, visible bool) {
	macTarget(target).SetDockVisibility(visible)
}

func (systemMacOS) ShowApplication(target tao.EventLoopWindowTarget) {
	macTarget(target).ShowApplication()
}

func (systemMacOS) HideApplication(target tao.EventLoopWindowTarget) {
	macTarget(target).HideApplication()
}

func (systemMacOS) SetBadgeLabel(w *tao.Window, label *string) { macWindow(w).SetBadgeLabel(label) }

func (systemMacOS) SetSimpleFullscreen(w *tao.Window, enable bool) {
	macWindow(w).SetSimpleFullscreen(enable)
}

func (systemMacOS) SetTrafficLightInset(w *tao.Window, position dpi.Position) {
	macWindow(w).SetTrafficLightInset(position)
}

func (systemMacOS) SetTitlebarTransparent(w *tao.Window, transparent bool) {
	macWindow(w).SetTitlebarTransparent(transparent)
}

func (systemMacOS) SetFullsizeContentView(w *tao.Window, fullsize bool) {
	macWindow(w).SetFullsizeContentView(fullsize)
}

func (systemMacOS) SetShadow(w *tao.Window, enable bool) { macWindow(w).SetHasShadow(enable) }

func (systemMacOS) WebviewFrameSize(w *wry.WebView) dpi.LogicalSize {
	webview := macWebview(w).RawWebView().(wkwebview.Owned)
	defer webview.Release()
	if webview.Get() == 0 {
		return dpi.LogicalSize{}
	}
	frame := objc.SendRect(o.ID(webview.Get()), objc.Sel("frame"))
	return dpi.LogicalSize{Width: frame.Size.Width, Height: frame.Size.Height}
}

// noIcons makes the icons of tao for systems that have none (platform_impl::NoIcon). tao checks the
// dimensions there too.
type noIcons struct{}

func (noIcons) IconFromRGBA(rgba []byte, width, height uint32) (tao.PlatformIcon, tao.BadIcon) {
	if _, err := tao.NewNoIconFromRGBA(rgba, width, height); err != nil {
		return nil, err
	}
	return noIcon{}, nil
}

type noIcon struct{}

func (noIcon) String() string { return "NoIcon" }
func (noIcon) Close()         {}

// cocoaWindow is WindowMacSys.
type cocoaWindow struct{}

func (cocoaWindow) IsMainThread() bool { return objc.IsMainThread() }

func (cocoaWindow) Frame(nsWindow uintptr) NSRectF64 {
	return rectF64(objc.SendRect(o.ID(nsWindow), objc.Sel("frame")))
}

func (cocoaWindow) InitSheetWindow(frame NSRectF64) uintptr {
	const titled, buffered = uint(1), uint(2)
	return uintptr(o.ID(objc.Class("NSWindow")).Send(objc.Sel("alloc")).Send(
		objc.Sel("initWithContentRect:styleMask:backing:defer:"),
		objc.NSMakeRect(frame.X, frame.Y, frame.Width, frame.Height), titled, buffered, false))
}

func (cocoaWindow) SetAlphaValue(nsWindow uintptr, alpha float64) {
	objc.SendVoidWithFloat64(o.ID(nsWindow), objc.Sel("setAlphaValue:"), alpha)
}

func (cocoaWindow) BeginSheet(nsWindow, sheet uintptr) {
	o.ID(nsWindow).Send(objc.Sel("beginSheet:completionHandler:"), o.ID(sheet), o.ID(0))
}

func (cocoaWindow) Release(obj uintptr) { objc.Release(o.ID(obj)) }

func (cocoaWindow) AttachedSheet(nsWindow uintptr) uintptr {
	return uintptr(o.ID(nsWindow).Send(objc.Sel("attachedSheet")))
}

func (cocoaWindow) EndSheet(nsWindow, sheet uintptr) {
	o.ID(nsWindow).Send(objc.Sel("endSheet:"), o.ID(sheet))
}

func (cocoaWindow) Center(nsWindow uintptr) { o.ID(nsWindow).Send(objc.Sel("center")) }

func (systemMacOS) LendOpener(opener wry.NewWindowOpener, lending *Lending) tauriruntime.NewWindowOpener {
	if configuration, ok := opener.TargetConfiguration.(wkwebview.Owned); ok {
		opener.TargetConfiguration = lentConfiguration{configuration, lending}
	}
	return opener
}

// lentConfiguration is the WKWebViewConfiguration for a new window. wkwebview takes it back after the handler.
type lentConfiguration struct {
	wkwebview.Owned
	lending *Lending
}

// CloneNativeRef is Retained::clone.
func (c lentConfiguration) CloneNativeRef() tauriruntime.NativeRef {
	return c.lending.Clone(func() (any, func()) {
		if c.Get() == 0 {
			return nil, nil
		}
		clone := c.Clone()
		return clone, clone.Release
	})
}

// The test needs these without the package of the real web views.
type nativeObject = wkwebview.Owned

func newNativeObject(id uintptr) nativeObject { return wkwebview.NewOwned(wkwebview.ID(id)) }
