package runtime

import "github.com/choism4/gouri/pkg/core"

// EventWindow is the native window that raised the event.
type EventWindow = core.EventWindow

// MenuWindow receives a native menu event for its window label.
type MenuWindow = core.MenuWindow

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
