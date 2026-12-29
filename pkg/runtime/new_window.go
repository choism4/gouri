//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// NewWindowFeatures carries the requested size, position and native opener.
// Pass it to WindowFeatures while the callback owns the opener.
type NewWindowFeatures = rt.NewWindowFeatures

// NewWindowHandler decides whether to use the platform default, cancel
// or open a managed webview window.
type NewWindowHandler = desktopadapter.NewWindowHandler
type NewWindowResponse = desktopadapter.NewWindowResponse
type NewWindowAllow = desktopadapter.NewWindowAllow
type NewWindowDeny = desktopadapter.NewWindowDeny
type NewWindowCreate = desktopadapter.NewWindowCreate

// OnNewWindow handles window.open and new-window links in a child webview.
func (b *WebviewBuilder) OnNewWindow(fn NewWindowHandler) *WebviewBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewBuilder) *tauri.WebviewBuilder {
		return w.OnNewWindow(desktopadapter.NewWindowPolicy(fn))
	})
}

// NewWindowOpener is the native relationship borrowed from an
// OnNewWindow callback. Pass features.Opener() to WithOpener.
type NewWindowOpener = rt.NewWindowOpener

// WithOpener associates the child with the requesting webview. Build the
// child inside OnNewWindow. Its bounds still come from Build.
func (b *WebviewBuilder) WithOpener(opener NewWindowOpener) *WebviewBuilder {
	b.opener = &opener
	return b
}
