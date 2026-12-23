// Win32 and WebView2 types, constants, errors, and platform interface used by
// the translated files in internal/port/wry/webview2.
//
// Upstream gets these from the windows and webview2-com crates; this file is
// not a translation. Defining Sys here keeps this package free of build tags
// and decoupled from pkg/ until internal/port/sys/webview2 lands (PR #151).

package webview2

import (
	"errors"
	"fmt"
)

// HWND is a Win32 window handle.
type HWND = uintptr

// HINSTANCE is a Win32 module instance handle.
type HINSTANCE = uintptr

// HDC is a Win32 device context handle.
type HDC = uintptr

// HMONITOR is a Win32 monitor handle.
type HMONITOR = uintptr

// HRESULT is a COM status code.
type HRESULT = int32

// Well-known HRESULT values.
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

// WndProc is a Win32 window procedure callback.
type WndProc func(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr

// SubclassProc is a Win32 ComCtl32 subclass procedure callback.
type SubclassProc func(hwnd HWND, msg uint32, wparam, lparam uintptr, uidSubclass uintptr, dwRefData uintptr) uintptr

// WNDCLASSEXW is the Win32 WNDCLASSEXW fields used by createContainerHWND.
type WNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   WndProc
	WndProcID     uintptr // stable identity used to compare class procedures for staleness
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     HINSTANCE
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  string
	LpszClassName string
	HIconSm       uintptr
}

// Win32 constants used by wry src/webview2/mod.rs and util.rs.
const (
	WM_USER         uint32 = 0x0400
	WM_DESTROY      uint32 = 0x0002
	WM_MOVE         uint32 = 0x0003
	WM_SIZE         uint32 = 0x0005
	WM_SETFOCUS     uint32 = 0x0007
	WM_MOVING       uint32 = 0x0216
	GW_CHILD        uint32 = 5
	CS_VREDRAW      uint32 = 0x0001
	CS_HREDRAW      uint32 = 0x0002
	WS_CHILD        uint32 = 0x40000000
	WS_VISIBLE      uint32 = 0x10000000
	WS_CLIPCHILDREN uint32 = 0x02000000

	CW_USEDEFAULT int32 = -2147483648 // int32(0x80000000)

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

	MAX_LOCALE_NAME            int    = 85
	LOCALE_ALLOW_NEUTRAL_NAMES uint32 = 0x08000000

	MONITOR_DEFAULTTONEAREST uint32 = 2
	MDT_EFFECTIVE_DPI        uint32 = 0
	LOGPIXELSX               int32  = 88
)

// WebView2 constants used by wry src/webview2/mod.rs.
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

// Parent/dispatcher subclass IDs and messages (wry src/webview2/mod.rs:44-48).
const (
	ParentSubclassID             uint32 = WM_USER + 0x64
	ParentDestroyMessage         uint32 = WM_USER + 0x65
	MainThreadDispatcherSubclass uint32 = WM_USER + 0x66
	ExecMsgName                  string = "Wry::ExecMsg"
)

// Color is COREWEBVIEW2_COLOR.
type Color struct {
	A, R, G, B uint8
}

// OsVersion is the major/minor OS version returned by windows_version::OsVersion::current().
type OsVersion struct {
	Major uint32
	Minor uint32
}

// COMError wraps an HRESULT from a Windows/WebView2 COM call so callers can
// match E_NOINTERFACE and other specific codes.
type COMError struct {
	Op   string
	Code HRESULT
}

func (e *COMError) Error() string {
	return fmt.Sprintf("%s: HRESULT 0x%08x", e.Op, uint32(e.Code))
}

// IsNoInterface reports whether err represents HRESULT E_NOINTERFACE.
func IsNoInterface(err error) bool {
	var ce *COMError
	return errors.As(err, &ce) && ce.Code == E_NOINTERFACE
}

// Sentinel errors returned by this package.
var (
	ErrUnsupportedWindowHandle = errors.New("unsupported window handle")
	ErrWebViewClosed           = errors.New("webview or parent window closed during operation")
	ErrNoSystemBackend         = errors.New("no webview2 system backend provided")
	ErrNilEnvironment          = &COMError{Op: "CreateCoreWebView2EnvironmentWithOptions", Code: E_POINTER}
	ErrNilController           = &COMError{Op: "CreateCoreWebView2Controller", Code: E_POINTER}
)

// COMObject provides explicit AddRef/Release lifetime semantics matching the
// windows crate: Clone returns an AddRef'd reference, and Release decrements
// the reference count.
type COMObject interface {
	Release()
}

// EnvironmentOptions is CoreWebView2EnvironmentOptions.
type EnvironmentOptions interface {
	COMObject
	SetAdditionalBrowserArguments(args string) error
	SetAreBrowserExtensionsEnabled(enabled bool) error
	SetLanguage(lang string) error
	SetScrollBarStyle(style int32) error
}

// Environment is ICoreWebView2Environment.
type Environment interface {
	COMObject
	Clone() Environment
	AsEnvironment10() (Environment10, bool)
	CreateCoreWebView2Controller(hwnd HWND, completed func(hr HRESULT, controller Controller)) error
}

// Environment10 is ICoreWebView2Environment10.
type Environment10 interface {
	COMObject
	CreateCoreWebView2ControllerOptions() (ControllerOptions, error)
	CreateCoreWebView2ControllerWithOptions(hwnd HWND, options ControllerOptions, completed func(hr HRESULT, controller Controller)) error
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
	Clone() Controller
	Close() error
	CoreWebView2() (WebView2, error)
	AsController2() (Controller2, error)
	Bounds() (RECT, error)
	SetBounds(rect RECT) error
	ParentWindow() (HWND, error)
	SetIsVisible(visible bool) error
	MoveFocus(reason int32) error
	NotifyParentWindowPositionChanged() error
}

// Controller2 is ICoreWebView2Controller2.
type Controller2 interface {
	COMObject
	SetDefaultBackgroundColor(color Color) error
}

// WebView2 is ICoreWebView2.
type WebView2 interface {
	COMObject
	Clone() WebView2
	Settings() (Settings, error)
	Navigate(uri string) error
	NavigateToString(html string) error
	OpenDevToolsWindow() error
	AsWebView13() (WebView13, error)
	AsWebView19() (WebView19, error)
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
	SetPreferredColorScheme(scheme int32) error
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

// Sys provides the Win32, COM, and WebView2 runtime calls needed by slice W3.
// Every method maps directly to an upstream call in wry 0.57.4
// src/webview2/mod.rs or src/webview2/util.rs.
type Sys interface {
	// Module and class registration
	GetInstanceHandle() HINSTANCE
	RegisterClassExW(class *WNDCLASSEXW) uint16
	GetClassInfoExW(hinstance HINSTANCE, className string) (WNDCLASSEXW, bool)
	UnregisterClassW(className string, hinstance HINSTANCE) error

	// Window management
	CreateWindowExW(exStyle uint32, className, windowName string, style uint32, x, y, width, height int32, parent HWND, menu uintptr, hinstance HINSTANCE, param uintptr) (HWND, error)
	DestroyWindow(hwnd HWND) error
	SetWindowPos(hwnd, hwndInsertAfter HWND, x, y, cx, cy int32, flags uint32) error
	GetClientRect(hwnd HWND) (RECT, error)
	MapWindowPoints(from, to HWND, points []POINT) int32
	ShowWindow(hwnd HWND, cmdShow int32) bool
	SetFocus(hwnd HWND) (HWND, error)
	GetWindow(hwnd HWND, cmd uint32) (HWND, error)
	SetParent(child, newParent HWND) (HWND, error)
	DefWindowProcW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr
	RegisterWindowMessageA(name string) uint32
	SendMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr

	// ComCtl32 subclassing
	SetWindowSubclass(hwnd HWND, proc SubclassProc, uidSubclass uintptr, dwRefData uintptr) bool
	RemoveWindowSubclass(hwnd HWND, proc SubclassProc, uidSubclass uintptr) bool
	DefSubclassProc(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr

	// COM & locale
	CoInitializeEx(reserved uintptr, dwCoInit uint32) error
	GetUserDefaultUILanguage() uint16
	LCIDToLocaleName(locale uint32, flags uint32) string

	// WebView2 runtime & options
	NewEnvironmentOptions() (EnvironmentOptions, error)
	CreateCoreWebView2EnvironmentWithOptions(browserExecutableFolder, userDataFolder string, options EnvironmentOptions, completed func(hr HRESULT, env Environment)) error
	GetAvailableCoreWebView2BrowserVersionString(browserExecutableFolder string) (string, error)
	WaitWithPump(done func() bool) error

	// DPI helpers (src/webview2/util.rs)
	HasGetDpiForWindow() bool
	GetDpiForWindow(hwnd HWND) uint32
	HasGetDpiForMonitor() bool
	MonitorFromWindow(hwnd HWND, flags uint32) HMONITOR
	GetDpiForMonitor(hmonitor HMONITOR, dpiType uint32) (dpiX, dpiY uint32, hr HRESULT)
	GetDC(hwnd HWND) HDC
	IsProcessDPIAware() bool
	GetDeviceCaps(hdc HDC, index int32) int32

	// OS version (windows_version::OsVersion::current)
	OsVersion() OsVersion
}
