// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime 2.12.4, src/lib.rs. Its Error enum is in error.go.
//
// Changed in form, not in behaviour:
//   - The type parameter T of the user event is gone; an event is an any.
//   - The associated types of the traits are the interfaces themselves. What is called on a type and
//     not on a value (Runtime::new, WindowBuilder::new) is in RuntimeType.
//   - A method that upstream has on one system only is here on all of them. Elsewhere a command does
//     nothing, and a method that has to deliver a value fails with UnsupportedError.
//   - Methods of Runtime that cannot fail upstream because of its type return an error where Go
//     needs one (Run, RunReturn, RunIteration).

package tauriruntime

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
)

// Cookie is a cookie of the webview (upstream re-exports the cookie crate).
type Cookie = wry.Cookie

// CloneCookie gives each message its own optional attributes. Dispatch may
// return to the caller before the webview processes a write.
func CloneCookie(c Cookie) Cookie {
	c.Expires = clonePtr(c.Expires)
	c.MaxAge = clonePtr(c.MaxAge)
	c.Domain = clonePtr(c.Domain)
	c.Path = clonePtr(c.Path)
	c.Secure = clonePtr(c.Secure)
	c.HTTPOnly = clonePtr(c.HTTPOnly)
	c.SameSite = clonePtr(c.SameSite)
	c.Partitioned = clonePtr(c.Partitioned)
	return c
}

// WindowEventID identifies a listener of WindowDispatch.OnWindowEvent.
type WindowEventID = uint32

// WebviewEventID identifies a listener of WebviewDispatch.OnWebviewEvent.
type WebviewEventID = uint32

// UserEvent is what an application sends through an EventLoopProxy. Upstream asks for
// Debug + Clone + Send; here the value has to be safe to hand to another goroutine.
type UserEvent = any

// ProgressBarStatus is the status of a progress bar.
type ProgressBarStatus int

const (
	// ProgressBarStatusNone hides the progress bar.
	ProgressBarStatusNone ProgressBarStatus = iota
	// ProgressBarStatusNormal is the normal state.
	ProgressBarStatusNormal
	// ProgressBarStatusIndeterminate is treated as Normal on Linux and macOS.
	ProgressBarStatusIndeterminate
	// ProgressBarStatusPaused is treated as Normal on Linux.
	ProgressBarStatusPaused
	// ProgressBarStatusError is treated as Normal on Linux.
	ProgressBarStatusError
)

// UnmarshalJSON is the derived Deserialize.
func (s *ProgressBarStatus) UnmarshalJSON(data []byte) error {
	return decodeVariant(s, data, "none", "normal", "indeterminate", "paused", "error")
}

// ProgressBarState is the state of a progress bar.
type ProgressBarState struct {
	// Status is the status of the progress bar.
	Status *ProgressBarStatus
	// Progress ranges from 0 to 100.
	Progress *uint64
	// DesktopFilename is the .desktop file name with the Unity desktop window manager, for example
	// myapp.desktop (Linux only).
	DesktopFilename *string
}

// UnmarshalJSON is the derived Deserialize.
func (s *ProgressBarState) UnmarshalJSON(data []byte) error {
	var out ProgressBarState
	err := decodeStruct(data,
		structField{"status", option(&out.Status)},
		structField{"progress", option(&out.Progress)},
		structField{"desktopFilename", option(&out.DesktopFilename)})
	if err == nil {
		*s = out
	}
	return err
}

// UserAttentionType is the type of user attention requested on a window.
type UserAttentionType int

const (
	// UserAttentionTypeCritical bounces the dock icon (macOS), or flashes the window and the taskbar
	// button (Windows), until the application is in focus.
	UserAttentionTypeCritical UserAttentionType = iota
	// UserAttentionTypeInformational bounces the dock icon once (macOS), or flashes the taskbar
	// button until the application is in focus (Windows).
	UserAttentionTypeInformational
)

// UnmarshalJSON is the derived Deserialize: {"type":"Critical"}.
func (t *UserAttentionType) UnmarshalJSON(data []byte) error {
	return decodeTagged(t, data, "Critical", "Informational")
}

// DeviceEventFilter defines which device events (raw input from mice, keyboards and other HID
// devices that is not bound to a specific window) the event loop delivers. Unsupported on Linux,
// macOS, iOS and Android, where they are always filtered out.
//
// The zero value is Always, as the order is that of upstream; see DefaultDeviceEventFilter.
type DeviceEventFilter int

const (
	// DeviceEventFilterAlways always filters out device events.
	DeviceEventFilterAlways DeviceEventFilter = iota
	// DeviceEventFilterUnfocused filters out device events while the window is not focused.
	DeviceEventFilterUnfocused
	// DeviceEventFilterNever reports all device events regardless of window focus.
	DeviceEventFilterNever
)

// DefaultDeviceEventFilter is DeviceEventFilter::Unfocused.
func DefaultDeviceEventFilter() DeviceEventFilter { return DeviceEventFilterUnfocused }

// UnmarshalJSON is the derived Deserialize: {"type":"Unfocused"}.
func (f *DeviceEventFilter) UnmarshalJSON(data []byte) error {
	return decodeTagged(f, data, "Always", "Unfocused", "Never")
}

// ResizeDirection is the orientation that a window resize will be performed in.
type ResizeDirection int

// The directions, in upstream order.
const (
	ResizeDirectionEast ResizeDirection = iota
	ResizeDirectionNorth
	ResizeDirectionNorthEast
	ResizeDirectionNorthWest
	ResizeDirectionSouth
	ResizeDirectionSouthEast
	ResizeDirectionSouthWest
	ResizeDirectionWest
)

// UnmarshalJSON is the derived Deserialize.
func (d *ResizeDirection) UnmarshalJSON(data []byte) error {
	return decodeVariant(d, data, "East", "North", "NorthEast", "NorthWest", "South", "SouthEast", "SouthWest", "West")
}

// Icon is a window icon. The bytes are borrowed for the call it is given to; a runtime that keeps
// them copies them.
type Icon struct {
	// RGBA holds the pixels, four bytes each.
	RGBA []byte
	// Width is the icon width.
	Width uint32
	// Height is the icon height.
	Height uint32
}

// RunEvent is an event triggered on the event loop run. Upstream may add variants, so a type switch
// needs a default.
type RunEvent interface{ runEvent() }

// RunEventExit says that the event loop is exiting. It is the last event of Run, RunReturn and each
// RunIteration.
type RunEventExit struct{}

// RunEventExitRequested says that the event loop is about to exit.
type RunEventExitRequested struct {
	// Code is the code of RuntimeHandle.RequestExit, or nil if the last window was destroyed.
	Code *int32
	// Tx takes ExitRequestedEventActionPrevent, until the callback returns.
	Tx Sender[ExitRequestedEventAction]
}

// RunEventWindowEvent is an event associated with a window.
type RunEventWindowEvent struct {
	Label string
	Event WindowEvent
}

// RunEventWebviewEvent is an event associated with a webview.
type RunEventWebviewEvent struct {
	Label string
	Event WebviewEvent
}

// RunEventReady says that the application is ready. It is the first event of Run and RunReturn. With
// RunIteration it comes again at the start of each iteration on Windows and Linux, but on macOS only in
// the first one, as in tao: whoever sets something up on it has to remember that it did.
type RunEventReady struct{}

// RunEventResumed is sent if the event loop is being resumed.
type RunEventResumed struct{}

// RunEventMainEventsCleared is emitted when all of the event loop's input events have been
// processed and redraw processing is about to begin.
type RunEventMainEventsCleared struct{}

// RunEventOpened is emitted when the user wants to open the specified resource with the app
// (macOS, iOS and Android).
type RunEventOpened struct{ URLs []*url.URL }

// RunEventReopen is emitted when the application delegate's applicationShouldHandleReopen gets
// called (macOS).
type RunEventReopen struct {
	// HasVisibleWindows says whether the application object found any visible windows.
	HasVisibleWindows bool
}

// RunEventUserEvent is a custom event defined by the user.
type RunEventUserEvent struct{ Event UserEvent }

// RunEventSceneRequested is emitted when a scene is requested by the system (iOS), but not for the
// main scene or one that Window::new created.
type RunEventSceneRequested struct {
	// Scene is the UIScene, borrowed for the call.
	Scene any
	// Options are the UISceneConnectionOptions, borrowed for the call.
	Options any
}

func (RunEventExit) runEvent()              {}
func (RunEventExitRequested) runEvent()     {}
func (RunEventWindowEvent) runEvent()       {}
func (RunEventWebviewEvent) runEvent()      {}
func (RunEventReady) runEvent()             {}
func (RunEventResumed) runEvent()           {}
func (RunEventMainEventsCleared) runEvent() {}
func (RunEventOpened) runEvent()            {}
func (RunEventReopen) runEvent()            {}
func (RunEventUserEvent) runEvent()         {}
func (RunEventSceneRequested) runEvent()    {}

// ExitRequestedEventAction is the action to take when the event loop is about to exit.
type ExitRequestedEventAction int

// ExitRequestedEventActionPrevent prevents the event loop from exiting.
const ExitRequestedEventActionPrevent ExitRequestedEventAction = iota

// ActivationPolicy corresponds to NSApplicationActivationPolicy (macOS).
type ActivationPolicy int

const (
	// ActivationPolicyRegular corresponds to NSApplicationActivationPolicyRegular.
	ActivationPolicyRegular ActivationPolicy = iota
	// ActivationPolicyAccessory corresponds to NSApplicationActivationPolicyAccessory.
	ActivationPolicyAccessory
	// ActivationPolicyProhibited corresponds to NSApplicationActivationPolicyProhibited.
	ActivationPolicyProhibited
)

// RuntimeHandle is a handle to the runtime that every goroutine may use. Copying it is Clone, and it
// does not keep the runtime alive.
type RuntimeHandle interface {
	// CreateProxy creates an EventLoopProxy that sends user events to the main event loop.
	CreateProxy() EventLoopProxy
	// SetActivationPolicy sets the activation policy for the application (macOS).
	SetActivationPolicy(activationPolicy ActivationPolicy) error
	// SetDockVisibility sets the dock visibility for the application (macOS).
	SetDockVisibility(visible bool) error
	// RequestExit requests an exit of the event loop. It is always queued, and the application can
	// prevent it (RunEventExitRequested).
	RequestExit(code int32) error
	// CreateWindow creates a new window and waits for it. It takes pending, also when it fails.
	// afterWindowCreation may be nil; it runs on the main thread before the webview is made.
	CreateWindow(pending *PendingWindow, afterWindowCreation func(RawWindow)) (DetachedWindow, error)
	// CreateWebview creates a new webview in a window. It takes pending, also when it fails. If the
	// window is unknown or closed, that is with FailedToReceiveMessageError, as upstream.
	CreateWebview(windowID WindowID, pending *PendingWebview) (DetachedWebview, error)
	// RunOnMainThread runs f on the main thread: at once if the caller is there, else later and
	// without waiting. If it returns an error, f never runs. If it returns nil from another thread, f
	// still does not run when the loop ends first.
	RunOnMainThread(f func()) error
	// ReleaseOnMainThread is the owner function of a NativeRef whose object belongs to the main thread.
	// Upstream does not have it: there a value is dropped with the queue. On the main thread release
	// runs at once, also after the loop has ended. From elsewhere it is queued, and what is still queued
	// when the loop ends runs then. It fails, and release never runs, only from elsewhere after the end.
	ReleaseOnMainThread(release func()) error
	// DisplayHandle returns the display controller of the windowing system, borrowed from the runtime.
	DisplayHandle() (any, error)
	// PrimaryMonitor returns the primary monitor of the system, nil if it can't identify one.
	PrimaryMonitor() (*Monitor, error)
	// MonitorFromPoint returns the monitor that contains the given point, nil if none does.
	MonitorFromPoint(x, y float64) (*Monitor, error)
	// AvailableMonitors returns all the monitors available on the system.
	AvailableMonitors() ([]Monitor, error)
	// CursorPosition gets the cursor position relative to the top-left hand corner of the desktop.
	CursorPosition() (dpi.PhysicalPositionF64, error)
	// SetTheme sets the app theme, nil for that of the system.
	SetTheme(theme *tauriutils.Theme)
	// Show shows the application, but does not automatically focus it (macOS).
	Show() error
	// Hide hides the application (macOS).
	Hide() error
	// SetDeviceEventFilter changes the device event filter mode; see Runtime.SetDeviceEventFilter.
	SetDeviceEventFilter(filter DeviceEventFilter)
	// FindClass finds an Android class in the project scope. env and activity are borrowed.
	FindClass(env, activity any, name string) (any, error)
	// RunOnAndroidContext runs f with the JNI env, the Android activity and the possibly nil webview.
	// If f never will run, as for a nil f or on another system, dropped is called as for
	// WebviewDispatch.WithWebview.
	RunOnAndroidContext(f func(env, activity, webview any), dropped ...func())
	// FetchDataStoreIdentifiers gives cb the identifiers of the data stores (macOS and iOS). If it
	// returns an error, cb never runs.
	FetchDataStoreIdentifiers(cb func([][16]byte)) error
	// RemoveDataStore removes a data store and gives cb the result (macOS and iOS). If it returns an
	// error, cb never runs.
	RemoveDataStore(uuid [16]byte, cb func(error)) error
	// Profile commands also support Windows. The data directories belong
	// to this application and are ignored by Apple's WebKit.
	FetchProfileIdentifiers(dataDirectories []string, cb func([][16]byte)) error
	RemoveProfile(dataDirectories []string, identifier [16]byte, cb func(error)) error
}

// EventLoopProxy sends user events to the event loop from every goroutine. Copying it is Clone.
type EventLoopProxy interface {
	// SendEvent queues event, also on the main thread. After the loop has ended it fails with
	// EventLoopClosedError.
	SendEvent(event UserEvent) error
}

// MonitorLayout keeps window creation, center() and the monitor API on
// the same coordinate system. The runtime version can change independently
// of the tauri version. Unknown versions use the current layout.
type MonitorLayout uint8

const (
	PhysicalWorkArea MonitorLayout = iota
	FullMonitor
	GTKLogicalWorkArea
	CocoaVisibleOrigin
	CocoaMonitorY
)

// RuntimeInitArgs are the arguments a runtime starts with. The zero value is upstream's default.
type RuntimeInitArgs struct {
	// MonitorLayout selects the coordinate conventions of the original runtime.
	MonitorLayout MonitorLayout
	// ZeroExitStatus keeps the exit request code in the event but ends
	// the process with status zero, as tauri-runtime-wry did before 2.12.
	ZeroExitStatus bool
	// Devtools carries the application build setting to the runtime.
	Devtools bool
	// AppID is the GTK application id (Linux and the BSDs).
	AppID *string
	// MsgHook sees every message of the loop before it is translated, as a pointer to a MSG that is
	// borrowed for the call, and returns true to keep the loop from dispatching it (Windows). It runs
	// on the main thread.
	MsgHook func(msg uintptr) bool
	// ShouldTerminate answers AppKit's question whether the process may end (macOS). It runs on the main thread and
	// can be nil. Upstream has nothing like it.
	ShouldTerminate func() bool
}

// RuntimeType is what upstream calls on the type parameter R: Runtime<T> rather than on a value.
// tauri holds one from the start, as it needs window builders before and without a Runtime.
type RuntimeType interface {
	// New creates a new webview runtime (Runtime::new). It must be called on the main thread.
	New(args RuntimeInitArgs) (Runtime, error)
	// NewAnyThread creates a new webview runtime on any thread, which becomes its main thread
	// (Runtime::new_any_thread, Windows and Linux; elsewhere it fails with UnsupportedError).
	NewAnyThread(args RuntimeInitArgs) (Runtime, error)
	// NewWindowBuilder is WindowBuilder::new.
	NewWindowBuilder() WindowBuilder
	// NewWindowBuilderWithConfig is WindowBuilder::with_config. config is borrowed for the call.
	NewWindowBuilderWithConfig(config *tauriutils.WindowConfig) WindowBuilder
}

// Runtime is the webview runtime interface.
//
// It belongs to the thread that made it. On another one a method that returns an error fails with
// WrongThreadError, one that returns something else returns nothing, and CreateProxy and Handle work.
type Runtime interface {
	// CreateProxy creates an EventLoopProxy that sends user events to the main event loop.
	CreateProxy() EventLoopProxy
	// Handle gets a runtime handle.
	Handle() RuntimeHandle
	// CreateWindow creates a new window; see RuntimeHandle.CreateWindow.
	CreateWindow(pending *PendingWindow, afterWindowCreation func(RawWindow)) (DetachedWindow, error)
	// CreateWebview creates a new webview; see RuntimeHandle.CreateWebview. Here a window that is
	// unknown or closed is WindowNotFoundError.
	CreateWebview(windowID WindowID, pending *PendingWebview) (DetachedWebview, error)
	// PrimaryMonitor returns the primary monitor of the system, nil if it can't identify one.
	PrimaryMonitor() *Monitor
	// MonitorFromPoint returns the monitor that contains the given point, nil if none does.
	MonitorFromPoint(x, y float64) *Monitor
	// AvailableMonitors returns all the monitors available on the system.
	AvailableMonitors() []Monitor
	// CursorPosition gets the cursor position relative to the top-left hand corner of the desktop.
	CursorPosition() (dpi.PhysicalPositionF64, error)
	// SetTheme sets the app theme, nil for that of the system.
	SetTheme(theme *tauriutils.Theme)
	// SetActivationPolicy sets the activation policy for the application (macOS).
	SetActivationPolicy(activationPolicy ActivationPolicy)
	// SetActivateIgnoringOtherApps sets whether the application activates when launched while another
	// application is already active (macOS). It must be called before the event loop starts.
	SetActivateIgnoringOtherApps(ignore bool)
	// SetDockVisibility sets the dock visibility for the application (macOS).
	SetDockVisibility(visible bool)
	// Show shows the application, but does not automatically focus it (macOS).
	Show()
	// Hide hides the application (macOS).
	Hide()
	// SetDeviceEventFilter changes the device event filter mode. Capturing device events can lead to
	// high CPU usage for unfocused windows, so they are ignored there by default. Unsupported on
	// Linux, macOS, iOS and Android.
	SetDeviceEventFilter(filter DeviceEventFilter)
	// RunIteration runs an iteration of the event loop and returns control flow to the caller
	// (desktop only). As upstream, each one ends with RunEventExit, but the runtime can go on. On
	// Windows and Linux each one starts with RunEventReady, on macOS only the first.
	RunIteration(callback func(RunEvent)) error
	// RunReturn is Run, but returns the exit code instead of exiting the process. It uses up the
	// runtime.
	RunReturn(callback func(RunEvent)) (int32, error)
	// Run runs the event loop and exits the process with its code. It uses up the runtime, and
	// returns only with an error, when the loop could not be started.
	Run(callback func(RunEvent)) error
	// Close is the drop of a runtime that was never run, or only with RunIteration. It releases the
	// windows and ends the loop for every handle. It does nothing after Run or RunReturn.
	Close()
}

// WebviewDispatch is a handle to the webview APIs that every goroutine may use. Copying it is Clone,
// and it does not keep the webview alive.
type WebviewDispatch interface {
	// RunOnMainThread runs a task on the main thread; see RuntimeHandle.RunOnMainThread.
	RunOnMainThread(f func()) error
	// OnWebviewEvent registers a webview event handler. It is registered in a later turn of the loop
	// and stays until the webview is gone. For a nil f it returns an ID and registers nothing.
	OnWebviewEvent(f func(WebviewEvent)) WebviewEventID
	// WithWebview runs f on the main thread with the platform webview object, borrowed for the call.
	// If f never will run, dropped is called, once and on any goroutine: when the webview is gone, when
	// the loop ends first, and also when WithWebview returns an error. It stands for the drop of what
	// the closure of upstream holds, such as a sender whose receiver would wait for ever. It may run
	// before WithWebview returns, on the goroutine of the caller, so it must not wait or take a lock that
	// the caller holds.
	WithWebview(f func(webview any), dropped ...func()) error
	// OpenDevtools opens the web inspector. A build without devtools does nothing.
	OpenDevtools()
	// CloseDevtools closes the web inspector.
	CloseDevtools()
	// IsDevtoolsOpen gets the devtools window's current open state.
	IsDevtoolsOpen() (bool, error)

	// Getters. They wait for the main thread.

	// URL returns the webview's current URL.
	URL() (string, error)
	// Bounds returns the webview's bounds.
	Bounds() (Rect, error)
	// Position returns the position of the top-left hand corner of the webview's client area relative
	// to the top-left hand corner of the window.
	Position() (dpi.PhysicalPosition, error)
	// Size returns the physical size of the webview's client area.
	Size() (dpi.PhysicalSize, error)

	// Setters.

	// Navigate navigates to the given URL.
	Navigate(url *url.URL) error
	// Reload reloads the current page.
	Reload() error
	// Print opens the dialog to print the contents of the webview.
	Print() error
	// Close closes the webview. Unlike the Close of a window it runs at once on the main thread, as
	// other commands do.
	Close() error
	// SetBounds sets the webview's bounds.
	SetBounds(bounds Rect) error
	// SetSize resizes the webview.
	SetSize(size dpi.Size) error
	// SetPosition updates the webview position.
	SetPosition(position dpi.Position) error
	// SetFocus brings the window to front and focuses the webview.
	SetFocus() error
	// Hide hides the webview.
	Hide() error
	// Show shows the webview.
	Show() error
	// EvalScript executes JavaScript in the webview.
	EvalScript(script string) error
	// EvalScriptWithCallback evaluates JavaScript and passes the result, serialized into a JSON
	// string, to callback. An exception is ignored because of a limitation on Windows.
	EvalScriptWithCallback(script string, callback func(string)) error
	// Reparent moves the webview to the given window and waits for the result, as getters do. If it
	// succeeds, every copy of this dispatcher follows the webview. The error is not to be ignored: when
	// the given window is gone or the system refuses, the webview has left its old window already and is
	// closed. The old window may be closed, as long as it is not destroyed. The runtime holds no lock
	// while it waits that another method of a dispatcher takes on the main thread.
	Reparent(windowID WindowID) error
	// CookiesForURL gets the cookies for a particular url.
	CookiesForURL(url *url.URL) ([]Cookie, error)
	// Cookies returns all cookies in the cookie store.
	Cookies() ([]Cookie, error)
	// SetCookie sets a cookie for the webview.
	SetCookie(cookie Cookie) error
	// DeleteCookie deletes a cookie for the webview.
	DeleteCookie(cookie Cookie) error
	// SetAutoResize sets whether the webview grows and shrinks when the parent window resizes.
	SetAutoResize(autoResize bool) error
	// SetZoom sets the webview zoom level.
	SetZoom(scaleFactor float64) error
	// SetBackgroundColor sets the webview background, nil to remove it.
	SetBackgroundColor(color *tauriutils.Color) error
	// ClearAllBrowsingData clears all browsing data for this webview.
	ClearAllBrowsingData() error
}

// WindowDispatch is a handle to the window APIs that every goroutine may use. Copying it is Clone,
// and it does not keep the window alive.
type WindowDispatch interface {
	// RunOnMainThread runs a task on the main thread; see RuntimeHandle.RunOnMainThread.
	RunOnMainThread(f func()) error
	// OnWindowEvent registers a window event handler. It is registered in a later turn of the loop
	// and stays until the window is gone. For a nil f it returns an ID and registers nothing.
	OnWindowEvent(f func(WindowEvent)) WindowEventID

	// Getters. They wait for the main thread.

	// ScaleFactor maps logical pixels to physical pixels, and vice versa.
	ScaleFactor() (float64, error)
	// InnerPosition returns the position of the top-left hand corner of the window's client area
	// relative to the top-left hand corner of the desktop.
	InnerPosition() (dpi.PhysicalPosition, error)
	// OuterPosition returns the position of the top-left hand corner of the window relative to the
	// top-left hand corner of the desktop.
	OuterPosition() (dpi.PhysicalPosition, error)
	// InnerSize returns the physical size of the client area, excluding the title bar and borders.
	InnerSize() (dpi.PhysicalSize, error)
	// OuterSize returns the physical size of the entire window, title bar and borders included.
	OuterSize() (dpi.PhysicalSize, error)
	// IsFullscreen gets the window's current fullscreen state.
	IsFullscreen() (bool, error)
	// IsMinimized gets the window's current minimized state.
	IsMinimized() (bool, error)
	// IsMaximized gets the window's current maximized state.
	IsMaximized() (bool, error)
	// IsFocused gets the window's current focus state.
	IsFocused() (bool, error)
	// IsDecorated gets the window's current decoration state.
	IsDecorated() (bool, error)
	// IsResizable gets the window's current resizable state.
	IsResizable() (bool, error)
	// IsMaximizable gets the state of the native maximize button. Unsupported on Linux, iOS, Android.
	IsMaximizable() (bool, error)
	// IsMinimizable gets the state of the native minimize button. Unsupported on Linux, iOS, Android.
	IsMinimizable() (bool, error)
	// IsClosable gets the state of the native close button. Unsupported on iOS and Android.
	IsClosable() (bool, error)
	// IsVisible gets the window's current visibility state.
	IsVisible() (bool, error)
	// IsEnabled says whether the window is enabled.
	IsEnabled() (bool, error)
	// IsAlwaysOnTop gets the always-on-top flag. Unsupported on iOS and Android.
	IsAlwaysOnTop() (bool, error)
	// Title gets the window's current title.
	Title() (string, error)
	// CurrentMonitor returns the monitor on which the window resides, nil if it can't be detected.
	CurrentMonitor() (*Monitor, error)
	// PrimaryMonitor returns the primary monitor of the system, nil if it can't identify one.
	PrimaryMonitor() (*Monitor, error)
	// MonitorFromPoint returns the monitor that contains the given point, nil if none does.
	MonitorFromPoint(x, y float64) (*Monitor, error)
	// AvailableMonitors returns all the monitors available on the system.
	AvailableMonitors() ([]Monitor, error)
	// GTKWindow returns the gtk::ApplicationWindow of this window (Linux and the BSDs), as a
	// reference that the caller owns and releases on the main thread.
	GTKWindow() (any, error)
	// DefaultVBox returns the vertical gtk::Box that is added by default as the sole child of this
	// window (Linux and the BSDs), as a reference that the caller owns.
	DefaultVBox() (any, error)
	// ActivityName returns the name of the activity associated with this window (Android).
	ActivityName() (string, error)
	// SceneIdentifier returns the identifier of the UIScene tied to this window (iOS).
	SceneIdentifier() (string, error)
	// WindowHandle returns the raw window handle, borrowed from the window.
	WindowHandle() (any, error)
	// Theme returns the current window theme.
	Theme() (tauriutils.Theme, error)

	// Setters.

	// Center centers the window.
	Center() error
	// RequestUserAttention requests user attention to the window, nil to unset the request.
	RequestUserAttention(requestType *UserAttentionType) error
	// CreateWindow creates a new window; see RuntimeHandle.CreateWindow.
	CreateWindow(pending *PendingWindow, afterWindowCreation func(RawWindow)) (DetachedWindow, error)
	// CreateWebview creates a new webview in this window; see RuntimeHandle.CreateWebview.
	CreateWebview(pending *PendingWebview) (DetachedWebview, error)
	// SetResizable updates the window resizable flag.
	SetResizable(resizable bool) error
	// SetEnabled enables or disables the window. Unsupported on iOS and Android.
	SetEnabled(enabled bool) error
	// SetMaximizable updates the native maximize button. On macOS it disables the "zoom" button,
	// which is also used to enter fullscreen mode. Unsupported on Linux, iOS and Android.
	SetMaximizable(maximizable bool) error
	// SetMinimizable updates the native minimize button. Unsupported on Linux, iOS and Android.
	SetMinimizable(minimizable bool) error
	// SetClosable updates the native close button. On Linux it may not have any effect on a window
	// that is already visible. Unsupported on iOS and Android.
	SetClosable(closable bool) error
	// SetTitle updates the window title.
	SetTitle(title string) error
	// Maximize maximizes the window.
	Maximize() error
	// Unmaximize unmaximizes the window.
	Unmaximize() error
	// Minimize minimizes the window.
	Minimize() error
	// Unminimize unminimizes the window.
	Unminimize() error
	// Show shows the window.
	Show() error
	// Hide hides the window.
	Hide() error
	// Close asks the window to close; the application can prevent it (WindowEventCloseRequested). It
	// is always queued.
	Close() error
	// Destroy destroys the window without asking. It is always queued.
	Destroy() error
	// SetDecorations updates the decorations flag.
	SetDecorations(decorations bool) error
	// SetShadow updates the shadow flag.
	SetShadow(enable bool) error
	// SetAlwaysOnBottom updates the window always-on-bottom flag.
	SetAlwaysOnBottom(alwaysOnBottom bool) error
	// SetAlwaysOnTop updates the window always-on-top flag.
	SetAlwaysOnTop(alwaysOnTop bool) error
	// SetVisibleOnAllWorkspaces updates the window visible-on-all-workspaces flag.
	SetVisibleOnAllWorkspaces(visibleOnAllWorkspaces bool) error
	// SetBackgroundColor sets the window background, nil to remove it.
	SetBackgroundColor(color *tauriutils.Color) error
	// SetContentProtected prevents the window contents from being captured by other apps.
	SetContentProtected(protected bool) error
	// SetSize resizes the window.
	SetSize(size dpi.Size) error
	// SetMinSize updates the window min inner size, nil for none.
	SetMinSize(size dpi.Size) error
	// SetMaxSize updates the window max inner size, nil for none.
	SetMaxSize(size dpi.Size) error
	// SetSizeConstraints sets this window's inner size constraints.
	SetSizeConstraints(constraints WindowSizeConstraints) error
	// SetPosition updates the window position.
	SetPosition(position dpi.Position) error
	// SetFullscreen updates the window fullscreen state.
	SetFullscreen(fullscreen bool) error
	// SetFullscreenOnMonitor makes the window fullscreen on the monitor that contains the given
	// position. It does nothing if no monitor does.
	SetFullscreenOnMonitor(position dpi.PhysicalPositionF64) error
	// SetSimpleFullscreen updates the simple fullscreen state (macOS).
	SetSimpleFullscreen(enable bool) error
	// SetFocus brings the window to front and focuses it.
	SetFocus() error
	// SetFocusable sets whether the window can be focused.
	SetFocusable(focusable bool) error
	// SetIcon updates the window icon.
	SetIcon(icon Icon) error
	// SetSkipTaskbar sets whether to hide the window icon from the taskbar.
	SetSkipTaskbar(skip bool) error
	// SetCursorGrab grabs the cursor, preventing it from leaving the window. It may stay visible.
	SetCursorGrab(grab bool) error
	// SetCursorVisible shows or hides the cursor.
	SetCursorVisible(visible bool) error
	// SetCursorIcon modifies the cursor icon of the window.
	SetCursorIcon(icon CursorIcon) error
	// SetCursorPosition changes the position of the cursor in window coordinates.
	SetCursorPosition(position dpi.Position) error
	// SetIgnoreCursorEvents ignores the window cursor events.
	SetIgnoreCursorEvents(ignore bool) error
	// StartDragging starts dragging the window.
	StartDragging() error
	// StartResizeDragging starts resize-dragging the window.
	StartResizeDragging(direction ResizeDirection) error
	// SetBadgeCount sets the badge count of the whole application on the taskbar; 0 or nil removes
	// it. Unsupported on Windows (use SetOverlayIcon) and Android. iOS clamps it to an int32.
	SetBadgeCount(count *int64, desktopFilename *string) error
	// SetBadgeLabel sets the badge label (macOS), nil to remove it.
	SetBadgeLabel(label *string) error
	// SetOverlayIcon sets the overlay icon of this window on the taskbar (Windows), nil to remove it.
	SetOverlayIcon(icon *Icon) error
	// SetProgressBar sets the taskbar progress state. On Linux (with libunity) and macOS it is that
	// of the whole application. Unsupported on iOS and Android.
	SetProgressBar(progressState ProgressBarState) error
	// SetTitleBarStyle sets the title bar style (macOS).
	SetTitleBarStyle(style tauriutils.TitleBarStyle) error
	// SetTrafficLightPosition changes the position of the window controls (macOS). It requires the
	// title bar style Overlay and decorations.
	SetTrafficLightPosition(position dpi.Position) error
	// SetTheme sets the theme for this window, nil for that of the system. On Linux and macOS it is
	// that of the whole application. Unsupported on iOS and Android.
	SetTheme(theme *tauriutils.Theme) error
}
