//go:build ios

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// UIKit calls from tauri-runtime-wry 2.12.5, src/lib.rs.
package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/ios"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
	wk "github.com/choism4/gouri/internal/port/wry/wkwebview"
	o "github.com/ebitengine/purego/objc"
)

// NativeSystem takes the single loop prepared by the mobile entry point.
// The loop also implements the window backend. UIKit owns the main thread.
func NativeSystem(loop *ios.EventLoop) System { return &systemIOS{loop: loop} }

type systemIOS struct {
	systemDarwin
	loop  *ios.EventLoop
	taken bool
}

func (*systemIOS) OS() OS { return OSIOS }
func (s *systemIOS) NewEventLoop(EventLoopOptions) (tao.EventLoop, error) {
	if !objc.IsMainThread() {
		return tao.EventLoop{}, rt.WrongThreadError{}
	}
	if s.taken || s.loop == nil {
		return tao.EventLoop{}, rt.AlreadyUsedError{What: "iOS event loop"}
	}
	s.taken = true
	return tao.NewEventLoopFromPlatform(s.loop), nil
}
func (*systemIOS) RunReturn(l tao.EventLoop, h tao.EventHandler) (int32, error) {
	l.Run(h) // UIApplicationMain never returns.
	return 0, nil
}
func (s *systemIOS) Windows() tao.PlatformWindowBackend { return s.loop }
func (*systemIOS) BuilderAttributes(a PlatformAttributes) tao.PlatformSpecificWindowBuilderAttributes {
	return platform.WindowBuilderIOS{RequestingSceneIdentifier: a.RequestingSceneIdentifier}
}
func iosWindow(w *tao.Window) *ios.Window { return w.Inner().(*ios.Window) }
func (*systemIOS) WindowHandle(w *tao.Window) (any, error) {
	return wk.UIKitWindowHandle{UIView: wk.ID(iosWindow(w).UIView())}, nil
}

type uiKitDisplayHandle struct{}

func (*systemIOS) DisplayHandle(tao.EventLoopWindowTarget) (any, error) {
	return uiKitDisplayHandle{}, nil
}
func (*systemIOS) WorkArea(m tao.MonitorHandle) PhysicalRect { return MobileWorkArea(m) }
func (*systemIOS) SetEnabled(*tao.Window, bool)              {}
func (*systemIOS) IsEnabled(*tao.Window) bool                { return true }
func (*systemIOS) Center(*tao.Window)                        {}
func (*systemIOS) SceneIdentifier(w *tao.Window) string      { return iosWindow(w).SceneIdentifier() }
func (*systemIOS) SetBadgeCount(w *tao.Window, n *int64, _ *string) {
	var count int32
	if n != nil {
		count = int32(*n)
	} // clamped in handleWindowMessage
	iosWindow(w).SetBadgeCount(count)
}
func (*systemIOS) Webview(w *tao.Window, v *wry.WebView) (any, func()) {
	native := v.Inner().(wry.WebViewExtIOS)
	view := native.RawWebView().(wk.Owned)
	manager := native.Manager().(wk.Owned)
	// A callback can close its own window. Keep the controller alive too.
	controller := objc.Retain(o.ID(iosWindow(w).UIViewController()))
	return borrowIOS(WebviewIOS{uintptr(view.Get()), uintptr(manager.Get()), uintptr(controller)}, view.Release, manager.Release, func() { objc.Release(controller) })
}
