package runtime

// WebviewPageLoadHandler is Tauri's Builder::on_page_load. The webview
// argument identifies the document host, even for a child sharing its
// parent window with other views. Event.WindowLabel is its current parent.
type WebviewPageLoadHandler func(Webview, PageLoadEvent)

// WithOnWebviewPageLoad receives the native Started and Finished notifications
// before plugin and per-window page handlers. As in Tauri, a second
// registration replaces the first. WithOnPageLoad stays independent and
// provides the portable load observer, including failure notifications.
func WithOnWebviewPageLoad(fn WebviewPageLoadHandler) AppOption {
	return func(o *AppOptions) { o.OnWebviewPageLoad = fn }
}

// WithOnWebviewProcessTerminate handles the termination of a web content
// process on macOS. The callback receives the affected webview, including
// a child view. It replaces the default reload and any earlier registration.
// Call view.Reload() in the callback to reload the document. The portable
// WithOnWebContentProcessTerminate window observer remains independent.
func WithOnWebviewProcessTerminate(fn func(Webview)) AppOption {
	return func(o *AppOptions) { o.OnWebviewProcessTerminate = fn }
}

// WebviewEventHandler receives a native event on one document host.
type WebviewEventHandler func(Webview, WebviewEvent)

// WithOnWebviewEvent appends a handler like Builder::on_webview_event.
// The manager delivers the corresponding frontend event first.
func WithOnWebviewEvent(fn WebviewEventHandler) AppOption {
	return func(o *AppOptions) {
		if fn != nil {
			o.WebviewEvents = append(o.WebviewEvents, fn)
		}
	}
}
