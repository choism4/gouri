//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopapp"
)

// AppMetadata holds the package and the source configuration used at startup.
// ProductName and Version can be nil even when PackageInfo contains defaults.
type AppMetadata = desktopadapter.AppMetadata

// WithAppMetadata mirrors edits to Context::package_info_mut and the
// corresponding configuration fields. Configure calls the last registered
// edit on a private copy before creating windows or starting plugins.
func WithAppMetadata(edit func(*AppMetadata)) AppOption {
	return func(o *AppOptions) { o.EditMetadata = edit }
}

// DesktopStartup collects native Tauri builder options applied before setup.
type DesktopStartup = desktopapp.Startup

// WithInvokeSystem replaces Tauri's invoke initialization script, including
// earlier appends. A custom transport supplies its own message handler.
// An empty string is an explicit replacement. Use WithInvokeInitializationScript
// to keep Tauri's default message handler.
func WithInvokeSystem(source string) AppOption {
	return func(o *AppOptions) {
		o.Startup.InvokeSystem = &source
		o.Startup.InvokeInitializationScript = ""
	}
}

// WithInvokeInitializationScript appends to Tauri's invoke initialization
// script. Calls concatenate verbatim, without separators. Use WithInitScript
// for code that needs the initialized public API.
func WithInvokeInitializationScript(source string) AppOption {
	return func(o *AppOptions) { o.Startup.InvokeInitializationScript += source }
}

// WithAnyThread lets Run or RunReturn start the event loop on a worker
// thread on Windows and Linux. macOS still requires the process main thread.
// If creating windows before Run, lock the goroutine to the same OS thread
// for NewApp, window creation and Run.
func WithAnyThread() AppOption {
	return func(o *AppOptions) { o.Startup.AnyThread = true }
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
