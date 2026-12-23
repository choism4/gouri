// Win32 types and constants used by the translated files, under their Windows SDK
// names. Upstream gets these from the windows crate; this file is not a translation.

package windows

// HWND is a window handle.
type HWND = uintptr

// RECT is the Win32 RECT.
type RECT struct{ Left, Top, Right, Bottom int32 }

// POINT is the Win32 POINT.
type POINT struct{ X, Y int32 }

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
	MONITOR_DEFAULTTONEAREST uint32 = 2

	SM_XVIRTUALSCREEN  int32 = 76
	SM_YVIRTUALSCREEN  int32 = 77
	SM_CXVIRTUALSCREEN int32 = 78
	SM_CYVIRTUALSCREEN int32 = 79

	CDS_FULLSCREEN         uint32 = 0x0004
	DISP_CHANGE_SUCCESSFUL int32  = 0
)

// win32 is every operating system call this package makes.
type win32 interface {
	ChangeDisplaySettingsEx(deviceName []uint16, mode *DEVMODEW, flags uint32) int32
	ClientToScreen(hwnd HWND, p POINT) (POINT, bool)
	ClipCursor(rect *RECT) bool
	EnableMenuItem(menu uintptr, item, flags uint32)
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
}

// sys is the operating system. It is nil outside Windows, where only tests use
// this package and install a fake.
var sys win32
