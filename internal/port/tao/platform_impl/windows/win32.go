// Win32 types and constants used by the translated files, under their Windows SDK
// names. Upstream gets these from the windows crate; this file is not a translation.

package windows

// HMONITOR and HICON aliases are kept simple; HWND is a window handle.
type HWND = uintptr

// HMENU is a menu handle.
type HMENU = uintptr

// HINSTANCE is a module/instance handle.
type HINSTANCE = uintptr

// HICON is an icon handle.
type HICON = uintptr

// HDC is a device context handle.
type HDC = uintptr

// HRGN is a region handle.
type HRGN = uintptr

// RECT is the Win32 RECT.
type RECT struct{ Left, Top, Right, Bottom int32 }

// POINT is the Win32 POINT.
type POINT struct{ X, Y int32 }

// MINMAXINFO is the Win32 MINMAXINFO (40 bytes).
type MINMAXINFO struct {
	PtReserved     POINT
	PtMaxSize      POINT
	PtMaxPosition  POINT
	PtMinTrackSize POINT
	PtMaxTrackSize POINT
}

// WNDCLASSEXW is the Win32 WNDCLASSEXW (80 bytes on 64-bit Windows).
type WNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     HINSTANCE
	HIcon         HICON
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       HICON
}

// DWM_BLURBEHIND mirrors Win32 DWM_BLURBEHIND. In dwmapi.h the struct uses
// 1-byte packing (20 bytes on 64-bit Windows, 16 on 32-bit); win32_windows.go
// serializes it into packed bytes before calling DwmEnableBlurBehindWindow.
type DWM_BLURBEHIND struct {
	DwFlags                uint32
	FEnable                int32
	HRgnBlur               HRGN
	FTransitionOnMaximized int32
}

// KEYBDINPUT is the Win32 KEYBDINPUT (24 bytes on 64-bit Windows).
type KEYBDINPUT struct {
	WVk         uint16
	WScan       uint16
	DwFlags     uint32
	Time        uint32
	DwExtraInfo uintptr
}

// INPUT is the Win32 INPUT with the keyboard variant (40 bytes on 64-bit Windows).
type INPUT struct {
	Type uint32
	_    uint32
	Ki   KEYBDINPUT
	_    uint64 // matches MOUSEINPUT union tail on 64-bit Windows
}

// OSVERSIONINFOEXW is the Win32 OSVERSIONINFOEXW for RtlGetVersion (284 bytes).
type OSVERSIONINFOEXW struct {
	DwOSVersionInfoSize uint32
	DwMajorVersion      uint32
	DwMinorVersion      uint32
	DwBuildNumber       uint32
	DwPlatformId        uint32
	SzCSDVersion        [128]uint16
	WServicePackMajor   uint16
	WServicePackMinor   uint16
	WSuiteMask          uint16
	WProductType        byte
	WReserved           byte
}

// WINDOWPLACEMENT is the Win32 WINDOWPLACEMENT.
type WINDOWPLACEMENT struct {
	Length           uint32
	Flags            uint32
	ShowCmd          uint32
	PtMinPosition    POINT
	PtMaxPosition    POINT
	RcNormalPosition RECT
}

// WINDOWPOS is the Win32 WINDOWPOS.
type WINDOWPOS struct {
	Hwnd            HWND
	HwndInsertAfter HWND
	X, Y, Cx, Cy    int32
	Flags           uint32
}

// MONITORINFOEXW is the Win32 MONITORINFOEXW.
type MONITORINFOEXW struct {
	CbSize    uint32
	RcMonitor RECT
	RcWork    RECT
	DwFlags   uint32
	SzDevice  [32]uint16
}

// DEVMODEW is the Win32 DEVMODEW with the display variant of its unions.
type DEVMODEW struct {
	DmDeviceName         [32]uint16
	DmSpecVersion        uint16
	DmDriverVersion      uint16
	DmSize               uint16
	DmDriverExtra        uint16
	DmFields             uint32
	DmPosition           POINT
	DmDisplayOrientation uint32
	DmDisplayFixedOutput uint32
	DmColor              int16
	DmDuplex             int16
	DmYResolution        int16
	DmTTOption           int16
	DmCollate            int16
	DmFormName           [32]uint16
	DmLogPixels          uint16
	DmBitsPerPel         uint32
	DmPelsWidth          uint32
	DmPelsHeight         uint32
	DmDisplayFlags       uint32
	DmDisplayFrequency   uint32
	DmICMMethod          uint32
	DmICMIntent          uint32
	DmMediaType          uint32
	DmDitherType         uint32
	DmReserved1          uint32
	DmReserved2          uint32
	DmPanningWidth       uint32
	DmPanningHeight      uint32
}

// Window styles.
const (
	WS_POPUP            uint32 = 0x80000000
	WS_CHILD            uint32 = 0x40000000
	WS_MINIMIZE         uint32 = 0x20000000
	WS_VISIBLE          uint32 = 0x10000000
	WS_CLIPSIBLINGS     uint32 = 0x04000000
	WS_CLIPCHILDREN     uint32 = 0x02000000
	WS_MAXIMIZE         uint32 = 0x01000000
	WS_CAPTION          uint32 = 0x00C00000
	WS_SYSMENU          uint32 = 0x00080000
	WS_THICKFRAME       uint32 = 0x00040000
	WS_SIZEBOX          uint32 = WS_THICKFRAME
	WS_MINIMIZEBOX      uint32 = 0x00020000
	WS_MAXIMIZEBOX      uint32 = 0x00010000
	WS_OVERLAPPEDWINDOW uint32 = WS_CAPTION | WS_SYSMENU | WS_THICKFRAME | WS_MINIMIZEBOX | WS_MAXIMIZEBOX

	WS_EX_TOPMOST             uint32 = 0x00000008
	WS_EX_ACCEPTFILES         uint32 = 0x00000010
	WS_EX_TRANSPARENT         uint32 = 0x00000020
	WS_EX_WINDOWEDGE          uint32 = 0x00000100
	WS_EX_RIGHT               uint32 = 0x00001000
	WS_EX_RTLREADING          uint32 = 0x00002000
	WS_EX_APPWINDOW           uint32 = 0x00040000
	WS_EX_LAYERED             uint32 = 0x00080000
	WS_EX_NOREDIRECTIONBITMAP uint32 = 0x00200000
	WS_EX_LAYOUTRTL           uint32 = 0x00400000
	WS_EX_NOACTIVATE          uint32 = 0x08000000
)

// SetWindowPos flags and special z-order handles.
const (
	SWP_NOSIZE         uint32 = 0x0001
	SWP_NOMOVE         uint32 = 0x0002
	SWP_NOZORDER       uint32 = 0x0004
	SWP_NOACTIVATE     uint32 = 0x0010
	SWP_FRAMECHANGED   uint32 = 0x0020
	SWP_NOREPOSITION   uint32 = 0x0200
	SWP_ASYNCWINDOWPOS uint32 = 0x4000

	HWND_BOTTOM    HWND = 1
	HWND_TOPMOST   HWND = ^HWND(0) // -1
	HWND_NOTOPMOST HWND = ^HWND(1) // -2
)

// ShowWindow commands, menu, message and display constants.
const (
	SW_HIDE           int32 = 0
	SW_MAXIMIZE       int32 = 3
	SW_SHOWNOACTIVATE int32 = 4
	SW_SHOW           int32 = 5
	SW_MINIMIZE       int32 = 6
	SW_RESTORE        int32 = 9

	MF_BYCOMMAND uint32 = 0x0000
	MF_ENABLED   uint32 = 0x0000
	MF_GRAYED    uint32 = 0x0001

	SC_MINIMIZE   = 0xF020
	SC_CLOSE      = 0xF060
	SC_RESTORE    = 0xF120
	SC_SCREENSAVE = 0xF140

	SIZE_MAXIMIZED = 2

	GWL_STYLE   int32 = -16
	GWL_EXSTYLE int32 = -20

	MONITOR_DEFAULTTONULL    uint32 = 0
	MONITOR_DEFAULTTOPRIMARY uint32 = 1
	MONITOR_DEFAULTTONEAREST uint32 = 2

	SM_CXSIZEFRAME     int32 = 32
	SM_CXMINTRACK      int32 = 34
	SM_CYMINTRACK      int32 = 35
	SM_CXMAXTRACK      int32 = 59
	SM_CYMAXTRACK      int32 = 60
	SM_XVIRTUALSCREEN  int32 = 76
	SM_YVIRTUALSCREEN  int32 = 77
	SM_CXVIRTUALSCREEN int32 = 78
	SM_CYVIRTUALSCREEN int32 = 79
	SM_CXPADDEDBORDER  int32 = 92
	SM_DIGITIZER       int32 = 94

	DM_BITSPERPEL       uint32 = 0x00040000
	DM_PELSWIDTH        uint32 = 0x00080000
	DM_PELSHEIGHT       uint32 = 0x00100000
	DM_DISPLAYFREQUENCY uint32 = 0x00400000

	CDS_FULLSCREEN         uint32 = 0x0004
	DISP_CHANGE_SUCCESSFUL int32  = 0

	// DPI awareness and metrics.
	USER_DEFAULT_SCREEN_DPI              uint32  = 96
	MDT_EFFECTIVE_DPI                    int32   = 0
	PROCESS_PER_MONITOR_DPI_AWARE        int32   = 2
	DPI_AWARENESS_CONTEXT_PER_MONITOR    uintptr = ^uintptr(2) // -3
	DPI_AWARENESS_CONTEXT_PER_MONITOR_V2 uintptr = ^uintptr(3) // -4
	LOGPIXELSX                           int32   = 88

	// Window creation and class styles.
	CW_USEDEFAULT int32  = -2147483648
	CS_VREDRAW    uint32 = 0x0001
	CS_HREDRAW    uint32 = 0x0002
	CS_OWNDC      uint32 = 0x0020

	// Touch and redraw.
	NID_READY         uint32 = 0x00000080
	TWF_WANTPALM      uint32 = 0x00000002
	RDW_INTERNALPAINT uint32 = 0x0002

	// DWM blur behind.
	DWM_BB_ENABLE     uint32 = 0x00000001
	DWM_BB_BLURREGION uint32 = 0x00000002

	// Icons and messages.
	WM_SETICON      uint32  = 0x0080
	ICON_SMALL      uintptr = 0
	ICON_BIG        uintptr = 1
	IMAGE_ICON      uint32  = 1
	LR_LOADFROMFILE uint32  = 0x0010
	LR_DEFAULTSIZE  uint32  = 0x0040

	// Window display affinity.
	WDA_NONE               uint32 = 0x00000000
	WDA_EXCLUDEFROMCAPTURE uint32 = 0x00000011

	// Keyboard input for forceWindowActive. The virtual keys are in keyboard_win32.go.
	INPUT_KEYBOARD        uint32 = 1
	KEYEVENTF_EXTENDEDKEY uint32 = 0x0001
	KEYEVENTF_KEYUP       uint32 = 0x0002
	MAPVK_VK_TO_VSC       uint32 = 0
)

// win32 is every operating system call this package makes.
type win32 interface {
	ChangeDisplaySettingsEx(deviceName []uint16, mode *DEVMODEW, flags uint32) int32
	ClientToScreen(hwnd HWND, p POINT) (POINT, bool)
	ClipCursor(rect *RECT) bool
	EnableMenuItem(menu uintptr, item, flags uint32)
	EnableWindow(hwnd HWND, enabled bool) bool
	GetActiveWindow() HWND
	GetForegroundWindow() HWND
	GetClientRect(hwnd HWND) (RECT, bool)
	GetClipCursor() (RECT, bool)
	GetMonitorInfo(monitor MonitorHandle) (MONITORINFOEXW, bool)
	GetSystemMenu(hwnd HWND) uintptr
	GetSystemMetrics(index int32) int32
	GetWindowPlacement(hwnd HWND) (WINDOWPLACEMENT, bool)
	GetWindowRect(hwnd HWND) (RECT, bool)
	InvalidateRgn(hwnd HWND)
	IsIconic(hwnd HWND) bool
	MonitorFromRect(rect RECT, flags uint32) MonitorHandle
	MonitorFromWindow(hwnd HWND, flags uint32) MonitorHandle
	PeekMessageNoRemove()
	RegisterWindowMessage(name string) uint32
	SendMessage(hwnd HWND, msg uint32, wParam, lParam uintptr)
	SetWindowLong(hwnd HWND, index int32, value uint32)
	SetWindowPlacement(hwnd HWND, placement WINDOWPLACEMENT)
	SetWindowPos(hwnd, after HWND, x, y, cx, cy int32, flags uint32)
	ShowCursor(show bool)
	ShowWindow(hwnd HWND, cmd int32)

	// DPI and OS version.
	SetProcessDpiAwarenessContext(context uintptr) (ok bool, supported bool)
	SetProcessDpiAwareness(value int32) (hr int32, supported bool)
	SetProcessDPIAware() (ok bool, supported bool)
	EnableNonClientDpiScaling(hwnd HWND) (ok bool, supported bool)
	HasGetDpiForMonitor() bool
	GetDpiForMonitor(monitor MonitorHandle, dpiType int32) (dpiX, dpiY uint32, ok bool, supported bool)
	GetDpiForWindow(hwnd HWND) (dpi uint32, supported bool)
	IsProcessDPIAware() bool
	GetDC(hwnd HWND) HDC
	GetDeviceCaps(hdc HDC, index int32) int32
	ReleaseDC(hwnd HWND, hdc HDC) int32
	GetSystemMetricsForDPI(index int32, dpi uint32) (val int32, supported bool)
	HasAdjustWindowRectExForDPI() bool
	AdjustWindowRectExForDPI(rect RECT, style uint32, hasMenu bool, exStyle uint32, dpi uint32) (RECT, bool)
	AdjustWindowRectEx(rect RECT, style uint32, hasMenu bool, exStyle uint32) (RECT, error)
	GetWindowsBuildVersion() uint32

	// Monitors.
	EnumDisplayMonitors(fn func(MonitorHandle) bool)
	MonitorFromPoint(pt POINT, flags uint32) MonitorHandle
	EnumDisplaySettingsEx(deviceName []uint16, modeNum uint32, flags uint32) (DEVMODEW, bool)

	// Window queries and geometry.
	GetWindowLong(hwnd HWND, index int32) uint32
	GetMenu(hwnd HWND) HMENU
	IsWindowVisible(hwnd HWND) bool
	GetWindowTextLength(hwnd HWND) int32
	GetWindowText(hwnd HWND, buf []uint16) int32
	SetWindowText(hwnd HWND, text []uint16) bool
	RedrawWindow(hwnd HWND, flags uint32) bool
	InvalidateRect(hwnd HWND, erase bool) bool
	UpdateWindow(hwnd HWND) bool
	SetWindowDisplayAffinity(hwnd HWND, affinity uint32) bool

	// Window creation, class registration and DWM.
	GetInstanceHandle() HINSTANCE
	RegisterClassEx(class *WNDCLASSEXW, className []uint16) bool
	CreateWindowEx(exStyle uint32, className, windowName []uint16, style uint32, x, y, width, height int32, parent HWND, menu HMENU, instance HINSTANCE, initData *InitData) (HWND, error)
	DestroyWindow(hwnd HWND) bool
	RegisterTouchWindow(hwnd HWND, flags uint32) bool
	CreateRectRgn(left, top, right, bottom int32) HRGN
	DeleteObject(obj uintptr) bool
	DwmEnableBlurBehindWindow(hwnd HWND, bb *DWM_BLURBEHIND) int32

	// Icons.
	LoadImage(instance HINSTANCE, name []uint16, imgType uint32, cx, cy int32, flags uint32) (HICON, error)
	DestroyIcon(icon HICON) bool

	// Activation, input and messaging.
	SetForegroundWindow(hwnd HWND) bool
	MapVirtualKey(code, mapType uint32) uint32
	SendInput(inputs []INPUT) uint32
	PostMessage(hwnd HWND, msg uint32, wParam, lParam uintptr) bool

	eventLoopWin32
}

// sys is the operating system. It is nil outside Windows, where only tests use
// this package and install a fake.
var sys win32

func boolArg(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}
