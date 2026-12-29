//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"context"
	"errors"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

// Monitor describes one display in physical coordinates.
// Before Tauri 2.6 WorkArea is nil and omitted from the command response.
type Monitor = tauricmd.Monitor

// PhysicalPositionF64 is a point in physical pixels, including fractional offsets.
type PhysicalPositionF64 = dpi.PhysicalPositionF64

// ActivationPolicy selects a macOS app's Dock and menu bar behavior.
type ActivationPolicy = rt.ActivationPolicy

const (
	ActivationPolicyRegular    = rt.ActivationPolicyRegular
	ActivationPolicyAccessory  = rt.ActivationPolicyAccessory
	ActivationPolicyProhibited = rt.ActivationPolicyProhibited
)

// DeviceEventFilter controls the runtime's device event filter.
// Unfocused is Tauri's default. Always filters out all device events.
type DeviceEventFilter = rt.DeviceEventFilter

const (
	DeviceEventFilterAlways    = rt.DeviceEventFilterAlways
	DeviceEventFilterUnfocused = rt.DeviceEventFilterUnfocused
	DeviceEventFilterNever     = rt.DeviceEventFilterNever
)

// AppHandle is the live desktop application of a command, window or
// webview. Its lifetime is independent of the invoking document. Each
// collection is a snapshot keyed by label. Editing it does not change
// the application. The handles in it refer to the original native objects.
type AppHandle interface {
	Events
	Path() PathResolver
	AssetResolver() AssetResolver
	SupportsMultipleWindows() bool
	// FetchProfileIdentifiers lists the app's webview profiles on macOS
	// and Windows. The callback may run before the method returns. Never
	// wait for it on the main thread. A successful empty list is non-nil.
	FetchProfileIdentifiers(done func([][16]byte, error)) error
	// RemoveProfile removes the profile after every view using it closes.
	// As with fetch, handle both dispatch errors and completion errors.
	RemoveProfile(id [16]byte, done func(error)) error
	// FetchDataStoreIdentifiers lists the app's WebKit data stores on macOS.
	// Deprecated: Use FetchProfileIdentifiers for Tauri 2.13 and later.
	FetchDataStoreIdentifiers(done func([][16]byte, error)) error
	// RemoveDataStore removes one of the app's WebKit data stores on macOS.
	// Deprecated: Use RemoveProfile for Tauri 2.13 and later.
	RemoveDataStore(id [16]byte, done func(error)) error
	DefaultWindowIcon() *Image
	// Menu retains the installed menu, or returns nil. Close the handle
	// when done. SetMenu and RemoveMenu transfer any previous menu to
	// the caller, even if updating a native window returned an error.
	Menu() *Menu
	SetMenu(menu *Menu) (*Menu, error)
	RemoveMenu() (*Menu, error)
	HideMenu() error
	ShowMenu() error
	OnMenuEvent(MenuEventHandler)
	OnTrayIconEvent(TrayIconEventHandler)
	// Close the returned tray handle after use. Removal also drops the
	// application's registration without invalidating other handles.
	TrayByID(id string) (*TrayIcon, bool)
	RemoveTrayByID(id string) (*TrayIcon, bool)
	PackageInfo() PackageInfo
	// Env clones the managed launch environment. As in Manager::env it
	// panics if Env was explicitly removed. Use EnvFor for a checked read.
	Env() Env
	// AddCapability applies a trusted definition from the application.
	AddCapability(RuntimeCapability) error
	// Config returns an independent snapshot in the source Tauri schema.
	Config() (tauricmd.Config, error)
	GetWindow(label string) (Window, bool)
	GetFocusedWindow() (Window, bool)
	GetWebview(label string) (Webview, bool)
	GetWebviewWindow(label string) (WebviewWindow, bool)
	Windows() map[string]Window
	Webviews() map[string]Webview
	WebviewWindows() map[string]WebviewWindow
	RunOnMainThread(func()) error
	PrimaryMonitor() (*Monitor, error)
	MonitorFromPoint(x, y float64) (*Monitor, error)
	AvailableMonitors() ([]Monitor, error)
	CursorPosition() (PhysicalPositionF64, error)
	SetTheme(*WindowTheme)
	SetDeviceEventFilter(DeviceEventFilter)
	SetActivationPolicy(ActivationPolicy) error
	SetDockVisibility(bool) error
	Show() error
	Hide() error
	Exit(code int32) error
	RequestRestart() error
	// Restart ends a standalone desktop process. From the UI thread it
	// cleans up and relaunches immediately, skipping exit events. From
	// another goroutine it waits for the event loop to finish. Use
	// RequestRestart if the calling goroutine needs to continue.
	Restart() error
	// CleanupBeforeExit releases native resources before an immediate
	// process exit. Do not call more desktop APIs after it returns. Normal
	// shutdown through Exit or RequestRestart already performs cleanup.
	CleanupBeforeExit()
}

type appHandle struct{ *tauri.AppHandle }

// AppHandleFor corresponds to Manager::app_handle. Use it in or after
// setup with the running application, or with a native desktop handle.
func AppHandleFor(source any) (AppHandle, error) {
	m := desktopManager(source)
	if m == nil || m.AppHandle() == nil {
		return nil, errors.New("app handle: application is not running")
	}
	return appHandle{m.AppHandle()}, nil
}

// RequestRestart queues a restart from a running application or a native
// callback such as MenuApp or TrayApp. As with AppHandle.RequestRestart,
// the exit events and cleanup run on the event loop before the next launch.
func RequestRestart(source any) error {
	h, err := AppHandleFor(source)
	if err != nil {
		return err
	}
	return h.RequestRestart()
}

// Restart is the non-returning counterpart of RequestRestart for native
// callbacks. It returns an error for a missing application.
func Restart(source any) error {
	h, err := AppHandleFor(source)
	if err != nil {
		return err
	}
	return h.Restart()
}

// AppHandleFromContext resolves a tauri::AppHandle argument using the
// invoking document. A payload field or window label cannot select it.
func AppHandleFromContext(ctx context.Context) (AppHandle, error) {
	d, err := invokingDocument(ctx)
	if err != nil {
		return nil, err
	}
	v, err := d.CommandWebview()
	if err != nil {
		return nil, err
	}
	return AppHandleFor(v)
}

func (a appHandle) PrimaryMonitor() (*Monitor, error) { return tauricmd.PrimaryMonitorFor(a) }
func (a appHandle) MonitorFromPoint(x, y float64) (*Monitor, error) {
	return tauricmd.MonitorFromPointFor(a, x, y)
}
func (a appHandle) AvailableMonitors() ([]Monitor, error) { return tauricmd.AvailableMonitorsFor(a) }

// Keep the adapter usable with state, tray and event helpers.
func (a appHandle) TauriHandle() any { return a.AppHandle }

// GetWindow includes native windows without a paired webview.
func GetWindow(source any, label string) (Window, bool) {
	a, err := AppHandleFor(source)
	if err != nil {
		return nil, false
	}
	return a.GetWindow(label)
}

// GetWebview includes child webviews whose labels differ from their parent.
func GetWebview(source any, label string) (Webview, bool) {
	a, err := AppHandleFor(source)
	if err != nil {
		return nil, false
	}
	return a.GetWebview(label)
}

func (a appHandle) GetWindow(label string) (Window, bool) {
	if w := a.AppHandle.GetWindow(label); w != nil {
		return windowHandle(w), true
	}
	return nil, false
}

func (a appHandle) GetFocusedWindow() (Window, bool) {
	if w := a.AppHandle.GetFocusedWindow(); w != nil {
		return windowHandle(w), true
	}
	return nil, false
}

func (a appHandle) GetWebview(label string) (Webview, bool) {
	if v := a.AppHandle.GetWebview(label); v != nil {
		return commandWebview{v}, true
	}
	return nil, false
}

func (a appHandle) GetWebviewWindow(label string) (WebviewWindow, bool) {
	if w := a.AppHandle.GetWebviewWindow(label); w != nil {
		return &desktopadapter.ManagedWebviewWindow{WebviewWindow: w}, true
	}
	return nil, false
}

func (a appHandle) Windows() map[string]Window {
	windows := a.AppHandle.Windows()
	out := make(map[string]Window, len(windows))
	for label, window := range windows {
		out[label] = windowHandle(window)
	}
	return out
}

func (a appHandle) Webviews() map[string]Webview {
	views := a.AppHandle.Webviews()
	out := make(map[string]Webview, len(views))
	for label, view := range views {
		out[label] = commandWebview{view}
	}
	return out
}

func (a appHandle) WebviewWindows() map[string]WebviewWindow {
	pairs := a.AppHandle.WebviewWindows()
	out := make(map[string]WebviewWindow, len(pairs))
	for label, pair := range pairs {
		out[label] = &desktopadapter.ManagedWebviewWindow{WebviewWindow: pair}
	}
	return out
}
