//go:build windows

package windows

// comObject is a COM interface pointer of this package.
type comObject interface {
	comparable
	AddRef() uint32
	Release() uint32
}

// hold returns the COM object in *field, one of w's fields, with a reference the
// caller must release, or nil when the window is closed or has none.
//
// Win32 and WebView2 calls made on the main thread can deliver messages before
// they return, a message can run an application hook, and a hook can close the
// window, which releases its COM objects on the spot. So a pointer copied out of
// the window may only be used while it is held, and after such a call the window
// has to be asked again (hold, open) instead of trusting earlier copies.
func hold[T comObject](w *Window, field *T) T {
	var none T
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || *field == none {
		return none
	}
	(*field).AddRef()
	return *field
}

// withController runs f with the web view controller held. It does nothing when
// the window is closed or its controller is not ready yet.
func (w *Window) withController(f func(ctrl *ICoreWebView2Controller)) {
	if ctrl := hold(w, &w.controller); ctrl != nil {
		defer ctrl.Release()
		f(ctrl)
	}
}

// withWebView runs f with the web view held, like withController.
func (w *Window) withWebView(f func(wv *ICoreWebView2)) {
	if wv := hold(w, &w.webView); wv != nil {
		defer wv.Release()
		f(wv)
	}
}
