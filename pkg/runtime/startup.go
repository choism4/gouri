//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import "github.com/choism4/gouri/internal/desktopapp"

// DesktopStartup collects native Tauri builder options applied before setup.
type DesktopStartup = desktopapp.Startup

// WithInvokeInitializationScript appends to Tauri's invoke initialization
// script. Calls concatenate verbatim, without separators. Use WithInitScript
// for code that needs the initialized public API.
func WithInvokeInitializationScript(source string) AppOption {
	return func(o *AppOptions) { o.Startup.InvokeInitializationScript += source }
}

// WithDeviceEventFilter selects the initial device event filter. A setup
// handler can override it later with AppHandle.SetDeviceEventFilter.
func WithDeviceEventFilter(filter DeviceEventFilter) AppOption {
	return func(o *AppOptions) { o.Startup.DeviceEventFilter = &filter }
}

// WithMacOSDefaultMenu controls Tauri's default menu when an application
// did not provide a custom menu. This is enabled by default on macOS.
func WithMacOSDefaultMenu(enabled bool) AppOption {
	return func(o *AppOptions) { o.Startup.MacOSDefaultMenu = &enabled }
}

// WithActivateIgnoringOtherApps controls initial activation on macOS.
// This is enabled by default and does not affect later focus requests.
func WithActivateIgnoringOtherApps(enabled bool) AppOption {
	return func(o *AppOptions) { o.Startup.ActivateIgnoringOtherApps = &enabled }
}
