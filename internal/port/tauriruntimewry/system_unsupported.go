// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Not in tauri-runtime-wry: the methods of System that a system does not have.

package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

// UnsupportedSystem has every method of System that is not there on all systems. A System embeds it and has
// its own for what it supports.
type UnsupportedSystem struct{}

func (UnsupportedSystem) Reparent(*wry.WebView, *tao.Window) error {
	return tauriruntime.UnsupportedError{}
}
func (UnsupportedSystem) NewWindowWebview(*wry.WebView) (any, error) {
	return nil, tauriruntime.UnsupportedError{}
}
func (UnsupportedSystem) LendOpener(opener wry.NewWindowOpener, _ *Lending) tauriruntime.NewWindowOpener {
	return opener
}
func (UnsupportedSystem) SetBadgeCount(*tao.Window, *int64, *string) {}
func (UnsupportedSystem) SetSkipTaskbar(*tao.Window, bool) error {
	return tauriruntime.UnsupportedError{}
}

// For macOS.

func (UnsupportedSystem) SetActivationPolicy(tao.EventLoop, tauriruntime.ActivationPolicy) {}
func (UnsupportedSystem) SetActivationPolicyAtRuntime(tao.EventLoopWindowTarget, tauriruntime.ActivationPolicy) {
}
func (UnsupportedSystem) SetActivateIgnoringOtherApps(tao.EventLoop, bool)           {}
func (UnsupportedSystem) SetDockVisibility(tao.EventLoop, bool)                      {}
func (UnsupportedSystem) SetDockVisibilityAtRuntime(tao.EventLoopWindowTarget, bool) {}
func (UnsupportedSystem) ShowApplication(tao.EventLoopWindowTarget)                  {}
func (UnsupportedSystem) HideApplication(tao.EventLoopWindowTarget)                  {}
func (UnsupportedSystem) SetBadgeLabel(*tao.Window, *string)                         {}
func (UnsupportedSystem) SetSimpleFullscreen(*tao.Window, bool)                      {}
func (UnsupportedSystem) SetTrafficLightInset(*tao.Window, dpi.Position)             {}
func (UnsupportedSystem) SetTitlebarTransparent(*tao.Window, bool)                   {}
func (UnsupportedSystem) SetFullsizeContentView(*tao.Window, bool)                   {}
func (UnsupportedSystem) SetShadow(*tao.Window, bool)                                {}
func (UnsupportedSystem) WebviewFrameSize(*wry.WebView) dpi.LogicalSize              { return dpi.LogicalSize{} }

// For Windows.

func (UnsupportedSystem) SetOverlayIcon(*tao.Window, *tao.Icon) {}
func (UnsupportedSystem) SetWebviewTheme(*wry.WebView, wry.Theme) error {
	return tauriruntime.UnsupportedError{}
}
func (UnsupportedSystem) NewSurface(*tao.Window) (Surface, error) {
	return nil, tauriruntime.UnsupportedError{}
}
func (UnsupportedSystem) AdjustWindowRect() (left, top, right int32, ok bool) { return 0, 0, 0, false }
func (UnsupportedSystem) AddFocusListeners(*wry.WebView, func(), func()) (gotErr, lostErr error) {
	return tauriruntime.UnsupportedError{}, tauriruntime.UnsupportedError{}
}
func (UnsupportedSystem) AddFullscreenListener(*wry.WebView, func(bool)) error {
	return tauriruntime.UnsupportedError{}
}
func (UnsupportedSystem) WebviewRuntimeMissing(string) {}

// For Linux.

func (UnsupportedSystem) GTKWindow(*tao.Window) any   { return nil }
func (UnsupportedSystem) DefaultVBox(*tao.Window) any { return nil }

// For mobile.

func (UnsupportedSystem) CreationContext(any) tauriruntime.CreationContext {
	return tauriruntime.CreationContext{}
}
func (UnsupportedSystem) ActivityName(*tao.Window) string    { return "" }
func (UnsupportedSystem) SceneIdentifier(*tao.Window) string { return "" }
func (UnsupportedSystem) FindClass(any, any, string) (any, error) {
	return nil, tauriruntime.UnsupportedError{}
}
func (UnsupportedSystem) RunOnAndroidContext(_ func(env, activity, webview any), dropped func()) {
	dropped()
}

func (UnsupportedSystem) ResizeHandler() ResizeHandler { return nil }
