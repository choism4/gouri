// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Not in tauri-runtime-wry: what its cfg attributes and the calls into tao, wry and the system are here.

package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

// OS says which cfg branches count, so that a test on any machine can go through those of every system.
type OS int

// The systems. The BSDs are OSLinux, as upstream always names them together.
const (
	OSMacOS OS = iota
	OSWindows
	OSLinux
	OSIOS
	OSAndroid
)

func (o OS) desktop() bool { return o == OSMacOS || o == OSWindows || o == OSLinux }

// EventLoopOptions are what upstream sets on tao's EventLoopBuilder.
type EventLoopOptions struct {
	// AppID is with_app_id (Linux).
	AppID *string
	// MsgHook is with_msg_hook (Windows).
	MsgHook func(msg uintptr) bool
	// AnyThread is with_any_thread (Windows and Linux).
	AnyThread bool
	// ShouldTerminate is that of tauriruntime.RuntimeInitArgs (macOS).
	ShouldTerminate func() bool
}

// System is everything below this package. Unless it says otherwise a method belongs to the main thread
// and is called without a lock, as the system may call back into the runtime before it returns.
//
// What tao and wry have on one system only is a method here. The runtime calls it on that system alone;
// UnsupportedSystem has all of them for the others.
type System interface {
	OS() OS
	// CurrentThread identifies the thread of the caller. Every goroutine may call it.
	CurrentThread() uint64

	// NewEventLoop is EventLoopBuilder::build.
	NewEventLoop(options EventLoopOptions) (tao.EventLoop, error)
	// RunReturn is EventLoopExtRunReturn::run_return.
	RunReturn(loop tao.EventLoop, handler tao.EventHandler) (int32, error)
	// Exit is std::process::exit, at the end of EventLoop::run.
	Exit(code int32)

	// Icons makes icons. Every goroutine may use it.
	Icons() tao.IconBackend
	// Windows makes windows.
	Windows() tao.PlatformWindowBackend
	// BuilderAttributes gives attributes the type that Windows takes.
	BuilderAttributes(attributes PlatformAttributes) tao.PlatformSpecificWindowBuilderAttributes
	// Webviews makes webviews.
	Webviews() wry.WebViewBackend
	// WebContexts makes the system half of web contexts.
	WebContexts() wry.WebContextFactory

	// WindowHandle is HasWindowHandle::window_handle, borrowed from the window. wry gets it too.
	WindowHandle(window *tao.Window) (any, error)
	// DisplayHandle is HasDisplayHandle::display_handle. Every goroutine may call it.
	DisplayHandle(target tao.EventLoopWindowTarget) (any, error)
	// RawWindow is what after_window_creation is given.
	RawWindow(window *tao.Window) tauriruntime.RawWindow
	// WorkArea is MonitorExt::work_area.
	WorkArea(monitor tao.MonitorHandle, layout MonitorLayout) PhysicalRect

	// SetEnabled, IsEnabled and Center are those of WindowExt.
	SetEnabled(window *tao.Window, enabled bool)
	IsEnabled(window *tao.Window) bool
	Center(window *tao.Window, layout MonitorLayout)

	// Webview is the object that with_webview passes on. release, which may be nil, gives back what
	// webview borrows from.
	Webview(window *tao.Window, webview *wry.WebView) (platform any, release func())
	// NewWindowWebview is an owned reference to the native webview for wry::NewWindowResponse::Create.
	NewWindowWebview(webview *wry.WebView) (any, error)
	// LendOpener is the opener as the handler of a new window gets it. What WebviewAttributes takes from it,
	// the view on Linux, environment on Windows or configuration on macOS, has CloneNativeRef() NativeRef, which
	// calls Lending.Clone. Its reference has the type that the builder of wry takes.
	LendOpener(opener wry.NewWindowOpener, lending *Lending) tauriruntime.NewWindowOpener
	// Reparent moves a webview to another window (desktop).
	Reparent(webview *wry.WebView, window *tao.Window) error
	// SetBadgeCount is that of tao on Linux (with the desktop filename) and iOS (within int32).
	SetBadgeCount(window *tao.Window, count *int64, desktopFilename *string)
	// SetSkipTaskbar is for Windows and Linux.
	SetSkipTaskbar(window *tao.Window, skip bool) error

	// For macOS, and SetShadow for Windows too.

	SetActivationPolicy(loop tao.EventLoop, policy tauriruntime.ActivationPolicy)
	SetActivationPolicyAtRuntime(target tao.EventLoopWindowTarget, policy tauriruntime.ActivationPolicy)
	SetActivateIgnoringOtherApps(loop tao.EventLoop, ignore bool)
	SetDockVisibility(loop tao.EventLoop, visible bool)
	SetDockVisibilityAtRuntime(target tao.EventLoopWindowTarget, visible bool)
	ShowApplication(target tao.EventLoopWindowTarget)
	HideApplication(target tao.EventLoopWindowTarget)
	SetBadgeLabel(window *tao.Window, label *string)
	SetSimpleFullscreen(window *tao.Window, enable bool)
	SetTrafficLightInset(window *tao.Window, position dpi.Position)
	SetTitlebarTransparent(window *tao.Window, transparent bool)
	SetFullsizeContentView(window *tao.Window, fullsize bool)
	// SetShadow is set_has_shadow on macOS and set_undecorated_shadow on Windows.
	SetShadow(window *tao.Window, enable bool)
	// WebviewFrameSize is the size of the frame of the WKWebView.
	WebviewFrameSize(webview *wry.WebView) dpi.LogicalSize

	// For Windows.

	SetOverlayIcon(window *tao.Window, icon *tao.Icon)
	SetWebviewTheme(webview *wry.WebView, theme wry.Theme) error
	// NewSurface is softbuffer::Surface::new. The surface does not own the window.
	NewSurface(window *tao.Window) (Surface, error)
	// AdjustWindowRect is AdjustWindowRect for WS_OVERLAPPEDWINDOW and an empty rectangle.
	AdjustWindowRect() (left, top, right int32, ok bool)
	// AddFocusListeners is add_GotFocus and add_LostFocus of the controller.
	AddFocusListeners(webview *wry.WebView, gotFocus, lostFocus func()) (gotErr, lostErr error)
	// AddFullscreenListener is add_ContainsFullScreenElementChanged.
	AddFullscreenListener(webview *wry.WebView, changed func(containsFullscreenElement bool)) error
	// WebviewRuntimeMissing is dialog::error, which a release build shows.
	WebviewRuntimeMissing(message string)

	// For Linux.

	GTKWindow(window *tao.Window) any
	// DefaultVBox is nil if the window was made without one.
	DefaultVBox(window *tao.Window) any

	// For mobile.

	// CreationContext turns what wry gives on_webview_created into that of the contract (Android).
	CreationContext(context any) tauriruntime.CreationContext
	ActivityName(window *tao.Window) string
	SceneIdentifier(window *tao.Window) string
	FindClass(env, activity any, name string) (any, error)
	// RunOnAndroidContext runs f in the context of the last activity (Android). If f never will run, as
	// when the activity is gone, dropped has to be called, or whoever needs the answer waits for ever.
	RunOnAndroidContext(f func(env, activity, webview any), dropped func())

	// ResizeHandler is the module undecorated_resizing, nil as long as it is missing.
	ResizeHandler() ResizeHandler
}

// Surface is a softbuffer::Surface on a window.
type Surface interface {
	// Draw is WindowExt::draw_surface.
	Draw(window *tao.Window, backgroundColor *RGBA)
	Close()
}

// ResizeHandler is the module undecorated_resizing. The methods for Windows take the window, as that is
// where upstream gets the HWND from, and the one for Linux the webview.
type ResizeHandler interface {
	AttachWindow(window *tao.Window)
	DetachWindow(window *tao.Window)
	UpdateDragRegion(window *tao.Window, hasUndecoratedShadow bool)
	AttachWebview(webview *wry.WebView)
}

// gtkOwnership is optional. Only the GTK adapter receives borrowed widget
// addresses. A dispatcher result and each cloned builder need independent
// references. Calls touching a GTK widget belong to its owning thread.
type gtkOwnership interface {
	retainParent(any) any
	cloneParent(any) any
	releaseParent(any)
	ownWidget(any) any
}

func ownedGTK(sys System, obj any) any {
	if s, ok := sys.(gtkOwnership); ok {
		return s.ownWidget(obj)
	}
	return obj
}

// PlatformAttributes are tao's PlatformSpecificWindowBuilderAttributes, as far as the runtime sets them.
type PlatformAttributes struct {
	// For macOS.

	TitlebarTransparent bool
	FullsizeContentView bool
	TitleHidden         bool
	HasShadow           bool
	AutomaticTabbing    bool
	TrafficLightInset   dpi.Position
	TabbingIdentifier   *string

	// ParentWindow is an HWND (Windows) or NSWindow (macOS).
	ParentWindow uintptr

	// For Windows. Whichever of OwnerWindow and ParentWindow was set last counts, and the other is 0.

	OwnerWindow         uintptr
	WindowClassname     string
	NoRedirectionBitmap bool
	DragAndDrop         bool
	UndecoratedShadow   bool

	// SkipTaskbar is for Windows and Linux.
	SkipTaskbar bool

	// For Linux.

	CursorMovedEvent bool
	TransientFor     any

	// For mobile.

	ActivityName              *string
	CreatedByActivityName     *string
	RequestingSceneIdentifier *string
}

// defaultPlatformAttributes are the defaults of tao.
func defaultPlatformAttributes() PlatformAttributes {
	return PlatformAttributes{
		HasShadow: true, AutomaticTabbing: true,
		WindowClassname: "Window Class", DragAndDrop: true, UndecoratedShadow: true,
		CursorMovedEvent: true,
	}
}

// hasWindowHandle is what wry gets for a window.
type hasWindowHandle struct {
	system System
	window *tao.Window
}

func (h hasWindowHandle) WindowHandle() (any, error) { return h.system.WindowHandle(h.window) }

// Only GTK monitor handles own a GObject. Convert them while live and release
// even the skipped candidates from an enumeration on the GTK thread.
func closeGTKMonitors(ms ...tao.MonitorHandle) {
	for _, m := range ms {
		if h, ok := m.Inner().(interface {
			Ptr() uintptr
			Close()
		}); ok {
			h.Close()
		}
	}
}
