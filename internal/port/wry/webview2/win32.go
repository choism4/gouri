// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The part of the windows and webview2-com crates that the translated files use.
// Not a translation. Behind an interface, as in the other packages of the port.

package webview2

// Handles.
type (
	HWND      = uintptr
	HINSTANCE = uintptr
	HDC       = uintptr
	HMONITOR  = uintptr
)

// HRESULT is a COM status code. Zero and above is success.
type HRESULT = int32

const (
	S_OK          HRESULT = 0
	E_NOINTERFACE HRESULT = -2147467262 // 0x80004002
	E_POINTER     HRESULT = -2147467261 // 0x80004003
	E_UNEXPECTED  HRESULT = -2147418113 // 0x8000FFFF
)

// RECT is the Win32 RECT.
type RECT struct {
	Left, Top, Right, Bottom int32
}

// POINT is the Win32 POINT.
type POINT struct {
	X, Y int32
}

// MSG is the Win32 MSG.
type MSG struct {
	Hwnd    HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
}

// WndProc is a window procedure. Its address identifies it, so there is one variable
// per procedure and Sys makes one native callback for each.
type WndProc struct {
	Fn func(sys Sys, hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr
}

// SubclassProc is a subclass procedure, identified like a WndProc.
type SubclassProc struct {
	Fn func(sys Sys, hwnd HWND, msg uint32, wparam, lparam, uidSubclass, dwRefData uintptr) uintptr
}

// WNDCLASSEXW has the fields of the Win32 structure that upstream sets to something
// other than zero. Sys fills in cbSize.
type WNDCLASSEXW struct {
	Style         uint32
	LpfnWndProc   *WndProc
	HInstance     HINSTANCE
	LpszClassName string
}

const (
	WM_DESTROY   uint32 = 0x0002
	WM_MOVE      uint32 = 0x0003
	WM_SIZE      uint32 = 0x0005
	WM_SETFOCUS  uint32 = 0x0007
	WM_NCCREATE  uint32 = 0x0081
	WM_NCDESTROY uint32 = 0x0082
	WM_MOVING    uint32 = 0x0216
	WM_USER      uint32 = 0x0400

	GW_CHILD uint32 = 5

	CS_VREDRAW uint32 = 0x0001
	CS_HREDRAW uint32 = 0x0002

	WS_CHILD        uint32 = 0x40000000
	WS_VISIBLE      uint32 = 0x10000000
	WS_CLIPCHILDREN uint32 = 0x02000000

	CW_USEDEFAULT int32 = -2147483648

	SWP_NOSIZE         uint32 = 0x0001
	SWP_NOMOVE         uint32 = 0x0002
	SWP_NOZORDER       uint32 = 0x0004
	SWP_NOACTIVATE     uint32 = 0x0010
	SWP_NOOWNERZORDER  uint32 = 0x0200
	SWP_ASYNCWINDOWPOS uint32 = 0x4000

	HWND_TOP HWND = 0

	SW_HIDE int32 = 0
	SW_SHOW int32 = 5

	SIZE_MINIMIZED uintptr = 1

	COINIT_APARTMENTTHREADED uint32 = 0x2

	LOCALE_ALLOW_NEUTRAL_NAMES uint32 = 0x08000000

	MONITOR_DEFAULTTONEAREST uint32 = 2
	MDT_EFFECTIVE_DPI        uint32 = 0
	LOGPIXELSX               int32  = 88
)

const (
	COREWEBVIEW2_SCROLLBAR_STYLE_DEFAULT        int32 = 0
	COREWEBVIEW2_SCROLLBAR_STYLE_FLUENT_OVERLAY int32 = 1

	COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC int32 = 0

	COREWEBVIEW2_PREFERRED_COLOR_SCHEME_AUTO  int32 = 0
	COREWEBVIEW2_PREFERRED_COLOR_SCHEME_LIGHT int32 = 1
	COREWEBVIEW2_PREFERRED_COLOR_SCHEME_DARK  int32 = 2

	COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_NORMAL int32 = 0
	COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_LOW    int32 = 1
)

// Color is COREWEBVIEW2_COLOR.
type Color struct {
	A, R, G, B uint8
}

// OsVersion is windows_version::OsVersion.
type OsVersion struct {
	Major, Minor uint32
}

// COMObject is an interface pointer. AddRef and Release act on the object at once and
// do not know who holds what; Owned does.
type COMObject interface {
	AddRef()
	Release()
}

// A method that returns an interface pointer returns an owned one: the caller
// releases it. The As methods are the cast of the windows crate (QueryInterface).
// Upstream uses some casts as an Option and some as a Result, hence the two forms.

// EnvironmentOptions are the options that upstream sets on
// CoreWebView2EnvironmentOptions::default(). The COM object that carries them to
// WebView2 is part of the binding. It must answer the interfaces
// ICoreWebView2EnvironmentOptions to ICoreWebView2EnvironmentOptions8 and give the
// other options the defaults of webview2-com 0.39.1, src/options.rs.
type EnvironmentOptions struct {
	AdditionalBrowserArguments  string
	AreBrowserExtensionsEnabled bool
	Language                    string
	ScrollBarStyle              int32
	Schemes                     []string // of wry.Extension
}

// EnvironmentCompleted is Invoke of
// ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler. As in COM, env is
// borrowed for the call and may be nil, and the result goes back to WebView2.
type EnvironmentCompleted func(errorCode HRESULT, env Environment) HRESULT

// ControllerCompleted is Invoke of
// ICoreWebView2CreateCoreWebView2ControllerCompletedHandler, with the same rules.
type ControllerCompleted func(errorCode HRESULT, controller Controller) HRESULT

// Environment is ICoreWebView2Environment.
type Environment interface {
	COMObject
	AsEnvironment10() (Environment10, bool)
	CreateCoreWebView2Controller(hwnd HWND, completed ControllerCompleted) error
	AsEnvironment9() (Environment9, error)
	// CreateWebResourceResponse gives WebView2 a stream with a copy of the content
	// (SHCreateMemStream), or none if it is empty or the stream cannot be made.
	CreateWebResourceResponse(content []byte, statusCode int32, reasonPhrase, headers string) (WebResourceResponse, error)
}

// Environment10 is ICoreWebView2Environment10.
type Environment10 interface {
	COMObject
	CreateCoreWebView2ControllerOptions() (ControllerOptions, error)
	CreateCoreWebView2ControllerWithOptions(hwnd HWND, options ControllerOptions, completed ControllerCompleted) error
}

// ControllerOptions is ICoreWebView2ControllerOptions.
type ControllerOptions interface {
	COMObject
	AsControllerOptions3() (ControllerOptions3, bool)
	SetIsInPrivateModeEnabled(enabled bool) error
	SetProfileName(name string) error
}

// ControllerOptions3 is ICoreWebView2ControllerOptions3.
type ControllerOptions3 interface {
	COMObject
	SetDefaultBackgroundColor(color Color) error
}

// Controller is ICoreWebView2Controller.
type Controller interface {
	COMObject
	Close() error
	CoreWebView2() (WebView2, error)
	AsController2() (Controller2, error)
	Bounds() (RECT, error)
	SetBounds(rect RECT) error
	ParentWindow() (HWND, error)
	SetIsVisible(visible bool) error
	MoveFocus(reason int32) error
	NotifyParentWindowPositionChanged() error
	SetZoomFactor(factor float64) error
	AsController4() (Controller4, error)
}

// Controller2 is ICoreWebView2Controller2.
type Controller2 interface {
	COMObject
	SetDefaultBackgroundColor(color Color) error
}

// WebView2 is ICoreWebView2.
type WebView2 interface {
	COMObject
	Settings() (Settings, error)
	Navigate(uri string) error
	NavigateToString(html string) error
	OpenDevToolsWindow() error
	AsWebView13() (WebView13, error)
	AsWebView19() (WebView19, error)
	EventsWebView2
}

// WebView13 is ICoreWebView2_13.
type WebView13 interface {
	COMObject
	Profile() (Profile, error)
}

// WebView19 is ICoreWebView2_19.
type WebView19 interface {
	COMObject
	SetMemoryUsageTargetLevel(level int32) error
}

// Profile is ICoreWebView2Profile.
type Profile interface {
	COMObject
	ProfileName() (string, error)
	SetPreferredColorScheme(scheme int32) error
	AsProfile2() (Profile2, error)
	AsProfile7() (Profile7, error)
}

// Settings is ICoreWebView2Settings.
type Settings interface {
	COMObject
	SetIsStatusBarEnabled(enabled bool) error
	SetAreDefaultContextMenusEnabled(enabled bool) error
	SetIsZoomControlEnabled(enabled bool) error
	SetAreDevToolsEnabled(enabled bool) error
	SetIsScriptEnabled(enabled bool) error
	AsSettings2() (Settings2, bool)
	AsSettings3() (Settings3, bool)
	AsSettings4() (Settings4, bool)
	AsSettings5() (Settings5, bool)
	AsSettings6() (Settings6, bool)
	AsSettings9() (Settings9, bool)
}

// Settings2 is ICoreWebView2Settings2.
type Settings2 interface {
	COMObject
	SetUserAgent(userAgent string) error
}

// Settings3 is ICoreWebView2Settings3.
type Settings3 interface {
	COMObject
	SetAreBrowserAcceleratorKeysEnabled(enabled bool) error
}

// Settings4 is ICoreWebView2Settings4.
type Settings4 interface {
	COMObject
	SetIsGeneralAutofillEnabled(enabled bool) error
}

// Settings5 is ICoreWebView2Settings5.
type Settings5 interface {
	COMObject
	SetIsPinchZoomEnabled(enabled bool) error
}

// Settings6 is ICoreWebView2Settings6.
type Settings6 interface {
	COMObject
	SetIsSwipeNavigationEnabled(enabled bool) error
}

// Settings9 is ICoreWebView2Settings9.
type Settings9 interface {
	COMObject
	SetIsNonClientRegionSupportEnabled(enabled bool) error
}

// Sys has the calls into Win32, COM and the WebView2 loader. A method that can fail
// returns a WindowsError. The value must be comparable: it is part of map keys.
type Sys interface {
	// Class of the container window.
	GetInstanceHandle() HINSTANCE // util.rs get_instance_handle: the module of this code
	RegisterClassExW(class *WNDCLASSEXW) uint16
	// GetClassInfoExW returns a LpfnWndProc that is equal to the one registered if the
	// class has the native callback of that one, and any other pointer or nil if not.
	GetClassInfoExW(hinstance HINSTANCE, className string) (WNDCLASSEXW, bool)
	UnregisterClassW(className string, hinstance HINSTANCE) error

	// Windows. Upstream passes no name, menu or parameter to CreateWindowExW.
	CreateWindowExW(exStyle uint32, className string, style uint32, x, y, width, height int32, parent HWND, hinstance HINSTANCE) (HWND, error)
	DestroyWindow(hwnd HWND) error
	SetWindowPos(hwnd, hwndInsertAfter HWND, x, y, cx, cy int32, flags uint32) error
	GetClientRect(hwnd HWND) (RECT, error)
	MapWindowPoints(from, to HWND, points []POINT) int32
	ShowWindow(hwnd HWND, cmdShow int32) bool
	SetFocus(hwnd HWND) (HWND, error)
	GetWindow(hwnd HWND, cmd uint32) (HWND, error)
	GetParent(child HWND) HWND
	SetParent(child, newParent HWND) (HWND, error)
	IsChild(parent, hwnd HWND) bool

	// Messages. GetMessageA is called without filters and returns the BOOL as it
	// is, with windows::core::Error::from_thread if that is -1.
	DefWindowProcW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr
	SendMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr
	GetMessageA(msg *MSG) (int32, error)
	TranslateMessage(msg *MSG) bool
	DispatchMessageA(msg *MSG) uintptr

	// Subclasses (comctl32).
	SetWindowSubclass(hwnd HWND, proc *SubclassProc, uidSubclass, dwRefData uintptr) bool
	RemoveWindowSubclass(hwnd HWND, proc *SubclassProc, uidSubclass uintptr) bool
	DefSubclassProc(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr

	// COM and locale. LCIDToLocaleName returns the name without the zeros after it, or
	// nothing if the call fails.
	CoInitializeEx(coInit uint32) error
	GetUserDefaultUILanguage() uint16
	LCIDToLocaleName(locale uint32, flags uint32) string
	ErrorMessage(code HRESULT) string // the message of windows::core::Error

	// WebView2 loader. A nil folder is a null pointer, an empty one an empty string.
	// completed is not called anymore, or late, or during the call, as WebView2 likes.
	CreateCoreWebView2EnvironmentWithOptions(browserExecutableFolder *string, userDataFolder string, options EnvironmentOptions, completed EnvironmentCompleted) error
	GetAvailableCoreWebView2BrowserVersionString(browserExecutableFolder *string) (string, error)

	// DPI (util.rs). Has reports whether the system has the function.
	HasGetDpiForWindow() bool
	GetDpiForWindow(hwnd HWND) uint32
	HasGetDpiForMonitor() bool
	MonitorFromWindow(hwnd HWND, flags uint32) HMONITOR
	GetDpiForMonitor(hmonitor HMONITOR, dpiType uint32) (dpiX, dpiY uint32, hr HRESULT)
	GetDC(hwnd HWND) HDC
	IsProcessDPIAware() bool
	GetDeviceCaps(hdc HDC, index int32) int32

	OsVersion() OsVersion

	HandlersSys
}
