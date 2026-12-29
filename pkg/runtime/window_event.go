package runtime

// EventWindow is the native window that raised an event. An event for a
// destroyed window still has its original label, even if a different window
// now has that label. Window operations can fail after destruction.
type EventWindow interface {
	Label() string
	Title() (string, error)
	IsVisible() (bool, error)
	SetTitle(string) error
	Show() error
	Hide() error
	Center() error
	SetFocus() error
	Maximize() error
	Unmaximize() error
	Minimize() error
	Unminimize() error
	Close() error
	Destroy() error
	SetResizable(bool) error
	SetEnabled(bool) error
	SetDecorations(bool) error
	SetMaximizable(bool) error
	SetMinimizable(bool) error
	SetClosable(bool) error
	SetShadow(bool) error
	SetAlwaysOnTop(bool) error
	SetAlwaysOnBottom(bool) error
	SetVisibleOnAllWorkspaces(bool) error
	SetFullscreen(bool) error
	SetSkipTaskbar(bool) error
	SetContentProtected(bool) error
	SetFocusable(bool) error
	SetIgnoreCursorEvents(bool) error
	SetCursorVisible(bool) error
}

// WindowEventHandler runs synchronously on the desktop event loop.
type WindowEventHandler func(EventWindow, WindowEvent)

// WithOnWindowEvent appends a handler like Tauri's Builder::on_window_event.
// The manager dispatches the page event first. Calling PreventClose keeps
// the window open without changing the payload sent to JavaScript. Multiple
// handlers run in registration order.
func WithOnWindowEvent(fn WindowEventHandler) AppOption {
	return func(o *AppOptions) {
		if fn != nil {
			o.WindowEvents = append(o.WindowEvents, fn)
		}
	}
}
