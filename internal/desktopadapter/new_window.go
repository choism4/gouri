//go:build (darwin && !ios) || windows || (linux && !android)

package desktopadapter

import (
	"errors"
	"runtime"

	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
)

// NewWindowResponse controls what happens to a window.open or target=_blank request.
type NewWindowResponse interface {
	newWindowResponse() tauri.NewWindowResponse
}

// NewWindowAllow uses the browser's default behavior.
type NewWindowAllow struct{}

// NewWindowDeny cancels the request.
type NewWindowDeny struct{}

// NewWindowCreate directs the navigation to a managed webview window.
type NewWindowCreate struct{ Window WindowParent }

func (NewWindowAllow) newWindowResponse() tauri.NewWindowResponse { return tauri.NewWindowAllow{} }
func (NewWindowDeny) newWindowResponse() tauri.NewWindowResponse  { return tauri.NewWindowDeny{} }
func (r NewWindowCreate) newWindowResponse() tauri.NewWindowResponse {
	if r.Window == nil {
		return tauri.NewWindowDeny{}
	}
	w := r.Window.parentWindow()
	if w == nil || w.Window == nil || w.Webview == nil {
		return tauri.NewWindowDeny{}
	}
	// A window closed and reopened with the same label is a different target.
	live := w.Window.GetWebviewWindow(w.Label())
	if live == nil || live.Window != w.Window || live.Webview != w.Webview {
		return tauri.NewWindowDeny{}
	}
	return tauri.NewWindowCreate{Window: w}
}

// NewWindowHandler runs on the requesting webview's event thread.
type NewWindowHandler func(NavigationURL, rt.NewWindowFeatures) NewWindowResponse

func NewWindowPolicy(fn NewWindowHandler) func(*url.URL, rt.NewWindowFeatures) tauri.NewWindowResponse {
	return func(target *url.URL, features rt.NewWindowFeatures) (out tauri.NewWindowResponse) {
		out = tauri.NewWindowDeny{}
		defer GuardViewCallback("on_new_window_panic")
		if target == nil {
			return out
		}
		snapshot := *target
		if r := fn(&snapshot, features); r != nil {
			return r.newWindowResponse()
		}
		return out
	}
}

// OnNewWindow replaces the configured new-window policy for this webview.
func (b *WebviewWindowBuilder) OnNewWindow(fn NewWindowHandler) *WebviewWindowBuilder {
	if fn == nil {
		return b
	}
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder {
		return w.OnNewWindow(NewWindowPolicy(fn))
	})
}

// WindowFeatures applies the requested size, position and native opener
// relationship. Build the window before the new-window handler returns.
func (b *WebviewWindowBuilder) WindowFeatures(f rt.NewWindowFeatures) *WebviewWindowBuilder {
	return b.edit(func(w *tauri.WebviewWindowBuilder) *tauri.WebviewWindowBuilder { return w.WindowFeatures(f) })
}

// BuildManaged creates the native window and returns the exact managed pair
// that NewWindowCreate and Parent need.
func (b *WebviewWindowBuilder) BuildManaged() (*ManagedWebviewWindow, error) {
	window, err := b.Build()
	if err != nil {
		return nil, err
	}
	pair := WebviewWindowFor(window)
	if pair == nil {
		return nil, &tauri.Error{Kind: tauri.ErrKindWindowNotFound}
	}
	return pair, nil
}

// WithOpener shares the initiating native webview, environment or
// configuration. It leaves position and size unchanged. Use it inside
// OnNewWindow and build the new window before the callback returns.
func (b *WebviewWindowBuilder) WithOpener(opener rt.NewWindowOpener) *WebviewWindowBuilder {
	b.edits = append(b.edits, func(_ *tauri.AppHandle, w *tauri.WebviewWindowBuilder) (*tauri.WebviewWindowBuilder, error) {
		return ApplyOpener(w, opener)
	})
	return b
}

type openerBuilder[B any] interface {
	WithRelatedView(rt.NativeRef) B
	WithWebviewConfiguration(rt.NativeRef) B
	WithEnvironment(rt.NativeRef) B
}

// ApplyOpener transfers only a live native reference. A retained builder
// used after the callback must not create an unrelated browser session.
func ApplyOpener[B openerBuilder[B]](b B, opener rt.NewWindowOpener) (B, error) {
	object, attach := opener.WebView, b.WithRelatedView
	switch runtime.GOOS {
	case "windows":
		object, attach = opener.Environment, b.WithEnvironment
	case "darwin":
		object, attach = opener.TargetConfiguration, b.WithWebviewConfiguration
	}
	if source, ok := object.(interface{ CloneNativeRef() rt.NativeRef }); ok {
		ref := source.CloneNativeRef()
		if ref.Get() != nil {
			return attach(ref), nil
		}
		ref.Release()
	}
	return b, errors.New("webview: no live native opener on this thread")
}
