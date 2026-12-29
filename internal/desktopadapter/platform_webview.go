//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import "github.com/choism4/gouri/internal/port/tauri"

// PlatformWebview contains native objects borrowed for one UI callback.
type PlatformWebview struct {
	Inner       uintptr
	Controller  uintptr
	Environment uintptr
	NSWindow    uintptr
}

// WithWebview translates inside the native borrow. Forward the drop signal
// so callers can stop waiting when the view closes before dispatch.
func WithWebview(view *tauri.Webview, fn func(PlatformWebview), dropped ...func()) error {
	if fn == nil {
		return view.WithWebview(nil, dropped...)
	}
	return view.WithWebview(func(p tauri.PlatformWebview) {
		fn(platformWebview(p))
	}, dropped...)
}

func (w *ManagedWebviewWindow) WithWebview(fn func(PlatformWebview), dropped ...func()) error {
	return WithWebview(w.WebviewWindow.Webview, fn, dropped...)
}
