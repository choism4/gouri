package runtime

// TrayApp exposes the app handle passed to a global tray listener or
// returned by tray.app_handle() for an icon-specific listener.
type TrayApp = MenuApp

// TrayIconEventHandler runs synchronously on the desktop event loop.
type TrayIconEventHandler func(TrayApp, TrayIconEvent)

// WithOnTrayIconEvent adds a Tauri Builder::on_tray_icon_event listener.
// App listeners receive events from all icons in registration order,
// followed by the listener for that icon.
func WithOnTrayIconEvent(fn TrayIconEventHandler) AppOption {
	return func(o *AppOptions) {
		if fn != nil {
			o.TrayIconEvents = append(o.TrayIconEvents, fn)
		}
	}
}
