package runtime

import (
	"errors"

	"github.com/choism4/gouri/pkg/core"
)

// MenuApp is the application that received a native menu event. Emit uses
// Tauri's listener registry. WebviewWindow returns nil for an unknown label
// or for a window that does not have its own single webview.
type MenuApp interface {
	Emit(name string, payload any) error
	WebviewWindow(label string) EventWindow
	Exit(code int32) error
}

// MenuEventHandler runs on the event loop with the original menu item ID.
type MenuEventHandler func(app MenuApp, id string)

// WithOnMenuEvent adds a Tauri Builder::on_menu_event handler. Handlers
// run in registration order for the entire app, including page-created
// menus and tray menus. A predefined item performs its native action.
func WithOnMenuEvent(fn MenuEventHandler) AppOption {
	return func(o *AppOptions) {
		if fn != nil {
			o.MenuEvents = append(o.MenuEvents, fn)
		}
	}
}

// OnMenuEvent adds a listener to an already running desktop application.
// When called from WithSetup it runs after every WithOnMenuEvent listener,
// even when the builder registered those listeners after WithSetup.
func OnMenuEvent(app core.App, fn MenuEventHandler) error {
	if fn == nil {
		return errors.New("menu event: missing handler")
	}
	return onMenuEvent(app, fn)
}
