//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import "github.com/choism4/gouri/internal/desktopadapter"

// PlatformWebview borrows native objects only during the WithWebview callback.
// Linux provides the WebKitWebView in Inner. On macOS Inner is a WKWebView,
// Controller is a WKUserContentController and NSWindow is its native window.
// Windows provides the WebView2 Controller and Environment. Fields without
// a corresponding platform object are zero.
type PlatformWebview = desktopadapter.PlatformWebview

// NativeWebview runs a callback on the UI thread for the selected webview.
// The callback can run before WithWebview returns. Use the native objects
// only inside that callback. Do not release them or send them to the page.
// If the callback cannot run, the optional dropped functions are called.
// Handle dispatch errors too. Never wait for completion on the UI thread.
type NativeWebview interface {
	WithWebview(fn func(PlatformWebview), dropped ...func()) error
}

func (v commandWebview) WithWebview(fn func(PlatformWebview), dropped ...func()) error {
	return desktopadapter.WithWebview(v.Webview, fn, dropped...)
}
