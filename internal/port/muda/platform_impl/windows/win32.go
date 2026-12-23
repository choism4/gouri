// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not a translation: the part of the windows-sys crate that the translated files use, behind an
// interface, so that tests on any system see the exact calls.

package windows

import "github.com/choism4/gouri/internal/port/muda"

// Handles.
type (
	HWND      = uintptr
	HMENU     = uintptr
	HBITMAP   = uintptr
	HACCEL    = uintptr
	HICON     = uintptr
	HDC       = uintptr
	HGDIOBJ   = uintptr
	HBRUSH    = uintptr
	HMONITOR  = uintptr
	HINSTANCE = uintptr
)

// HRESULT is a COM status code. Zero and above is success.
type HRESULT = int32

const S_OK HRESULT = 0

// POINT is the Win32 POINT.
type POINT struct{ X, Y int32 }

// RECT is the Win32 RECT.
type RECT struct{ Left, Top, Right, Bottom int32 }

// offset is OffsetRect, which only adds.
func (r *RECT) offset(dx, dy int32) {
	r.Left += dx
	r.Right += dx
	r.Top += dy
	r.Bottom += dy
}

// ACCEL is the Win32 ACCEL.
type ACCEL struct {
	FVirt uint8
	Key   uint16
	Cmd   uint16
}

// MENUITEMINFOW is the Win32 MENUITEMINFOW. DwTypeData has to stay valid for the call only.
type MENUITEMINFOW struct {
	CbSize        uint32
	FMask         uint32
	FType         uint32
	FState        uint32
	WID           uint32
	HSubMenu      HMENU
	HbmpChecked   HBITMAP
	HbmpUnchecked HBITMAP
	DwItemData    uintptr
	DwTypeData    *uint16
	Cch           uint32
	HbmpItem      HBITMAP
}

// MENUINFO is the Win32 MENUINFO.
type MENUINFO struct {
	CbSize          uint32
	FMask           uint32
	DwStyle         uint32
	CyMax           uint32
	HbrBack         HBRUSH
	DwContextHelpID uint32
	DwMenuData      uintptr
}

// MENUBARINFO is the Win32 MENUBARINFO.
type MENUBARINFO struct {
	CbSize   uint32
	RcBar    RECT
	HMenu    HMENU
	HwndMenu HWND
	// Flags has fBarFocused in bit 0 and fFocused in bit 1.
	Flags uint32
}

// KEYBDINPUT is the INPUT structure with type INPUT_KEYBOARD. Sys adds the rest of the union.
type KEYBDINPUT struct {
	Vk    uint16
	Flags uint32
}

// BITMAPINFOHEADER is the Win32 BITMAPINFOHEADER.
type BITMAPINFOHEADER struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

// BITMAPINFO is the Win32 BITMAPINFO.
type BITMAPINFO struct {
	BmiHeader BITMAPINFOHEADER
	BmiColors [1]uint32
}

// DRAWITEMSTRUCT is the Win32 DRAWITEMSTRUCT.
type DRAWITEMSTRUCT struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   HWND
	HDC        HDC
	RcItem     RECT
	ItemData   uintptr
}

// HIGHCONTRASTA is the Win32 HIGHCONTRASTA.
type HIGHCONTRASTA struct {
	CbSize            uint32
	DwFlags           uint32
	LpszDefaultScheme uintptr
}

// SubclassProc is a subclass procedure. Its address identifies it, as that of the native procedure
// does, so there is one variable per procedure and Sys makes one native callback for each.
type SubclassProc struct {
	Fn func(sys Sys, hwnd HWND, msg uint32, wparam, lparam, uidSubclass, dwRefData uintptr) uintptr
}

const (
	WM_CLOSE      = 0x0010
	WM_NCDESTROY  = 0x0082
	WM_NCPAINT    = 0x0085
	WM_NCACTIVATE = 0x0086
	WM_COMMAND    = 0x0111

	MF_BYCOMMAND  = 0x0000
	MF_BYPOSITION = 0x0400
	MF_STRING     = 0x0000
	MF_POPUP      = 0x0010
	MF_SEPARATOR  = 0x0800
	MF_ENABLED    = 0x0000
	MF_GRAYED     = 0x0001
	MF_DISABLED   = 0x0002
	MF_UNCHECKED  = 0x0000
	MF_CHECKED    = 0x0008
	MFS_CHECKED   = 0x0008
	// MFS_DISABLED is the same as MFS_GRAYED: both bits.
	MFS_DISABLED = 0x0003

	MIIM_STATE   = 0x0001
	MIIM_ID      = 0x0002
	MIIM_SUBMENU = 0x0004
	MIIM_STRING  = 0x0040
	MIIM_BITMAP  = 0x0080
	MIIM_FTYPE   = 0x0100

	MIM_MENUDATA = 0x0008

	TPM_LEFTALIGN = 0x0000
	TPM_RETURNCMD = 0x0100

	FVIRTKEY = 0x01
	FSHIFT   = 0x04
	FCONTROL = 0x08
	FALT     = 0x10

	KEYEVENTF_KEYUP = 0x0002

	SW_HIDE     = 0
	SW_MAXIMIZE = 3
	SW_MINIMIZE = 6

	MB_ICONINFORMATION = 0x0040

	BI_RGB         = 0
	DIB_RGB_COLORS = 0
	DI_NORMAL      = 0x0003

	IMAGE_ICON      = 1
	LR_DEFAULTSIZE  = 0x0040
	LR_LOADFROMFILE = 0x0010

	SHGSI_ICON      = 0x0100
	SHGSI_SMALLICON = 0x0001

	OBJID_MENU = -3

	DT_CENTER     = 0x0001
	DT_VCENTER    = 0x0004
	DT_SINGLELINE = 0x0020
	DT_HIDEPREFIX = 0x00100000

	ODS_SELECTED = 0x0001
	ODS_GRAYED   = 0x0002
	ODS_DISABLED = 0x0004
	ODS_DEFAULT  = 0x0020
	ODS_HOTLIGHT = 0x0040
	ODS_INACTIVE = 0x0080
	ODS_NOACCEL  = 0x0100

	MPI_NORMAL   = 1
	MPI_HOT      = 2
	MPI_DISABLED = 3

	MONITOR_DEFAULTTONEAREST = 2
	MDT_EFFECTIVE_DPI        = 0
	LOGPIXELSX               = 88
)

// The system icons that upstream maps to, from shellapi.h.
const (
	SIID_MIXEDFILES    = 74
	SIID_FOLDER        = 3
	SIID_FOLDEROPEN    = 4
	SIID_WORLD         = 13
	SIID_MYNETWORK     = 17
	SIID_FIND          = 22
	SIID_SHARE         = 28
	SIID_LINK          = 29
	SIID_RECYCLER      = 31
	SIID_RECYCLERFULL  = 32
	SIID_LOCK          = 47
	SIID_STUFFEDFOLDER = 57
	SIID_WARNING       = 78
	SIID_INFO          = 79
	SIID_ERROR         = 80
	SIID_KEY           = 81
	SIID_DELETE        = 84
	SIID_DESKTOPPC     = 94
	SIID_USERS         = 96
	SIID_SETTINGS      = 106
	SIID_MAX_ICONS     = 181
)

// Virtual keys.
const (
	VK_CANCEL              = 0x03
	VK_BACK                = 0x08
	VK_TAB                 = 0x09
	VK_CLEAR               = 0x0c
	VK_RETURN              = 0x0d
	VK_SHIFT               = 0x10
	VK_CONTROL             = 0x11
	VK_MENU                = 0x12
	VK_PAUSE               = 0x13
	VK_CAPITAL             = 0x14
	VK_KANA                = 0x15
	VK_JUNJA               = 0x17
	VK_FINAL               = 0x18
	VK_KANJI               = 0x19
	VK_ESCAPE              = 0x1b
	VK_CONVERT             = 0x1c
	VK_NONCONVERT          = 0x1d
	VK_ACCEPT              = 0x1e
	VK_MODECHANGE          = 0x1f
	VK_SPACE               = 0x20
	VK_PRIOR               = 0x21
	VK_NEXT                = 0x22
	VK_END                 = 0x23
	VK_HOME                = 0x24
	VK_LEFT                = 0x25
	VK_UP                  = 0x26
	VK_RIGHT               = 0x27
	VK_DOWN                = 0x28
	VK_SELECT              = 0x29
	VK_EXECUTE             = 0x2b
	VK_SNAPSHOT            = 0x2c
	VK_INSERT              = 0x2d
	VK_DELETE              = 0x2e
	VK_HELP                = 0x2f
	VK_0                   = 0x30
	VK_1                   = 0x31
	VK_2                   = 0x32
	VK_3                   = 0x33
	VK_4                   = 0x34
	VK_5                   = 0x35
	VK_6                   = 0x36
	VK_7                   = 0x37
	VK_8                   = 0x38
	VK_9                   = 0x39
	VK_A                   = 0x41
	VK_B                   = 0x42
	VK_C                   = 0x43
	VK_D                   = 0x44
	VK_E                   = 0x45
	VK_F                   = 0x46
	VK_G                   = 0x47
	VK_H                   = 0x48
	VK_I                   = 0x49
	VK_J                   = 0x4a
	VK_K                   = 0x4b
	VK_L                   = 0x4c
	VK_M                   = 0x4d
	VK_N                   = 0x4e
	VK_O                   = 0x4f
	VK_P                   = 0x50
	VK_Q                   = 0x51
	VK_R                   = 0x52
	VK_S                   = 0x53
	VK_T                   = 0x54
	VK_U                   = 0x55
	VK_V                   = 0x56
	VK_W                   = 0x57
	VK_X                   = 0x58
	VK_Y                   = 0x59
	VK_Z                   = 0x5a
	VK_LWIN                = 0x5b
	VK_RWIN                = 0x5c
	VK_APPS                = 0x5d
	VK_SLEEP               = 0x5f
	VK_NUMPAD0             = 0x60
	VK_NUMPAD1             = 0x61
	VK_NUMPAD2             = 0x62
	VK_NUMPAD3             = 0x63
	VK_NUMPAD4             = 0x64
	VK_NUMPAD5             = 0x65
	VK_NUMPAD6             = 0x66
	VK_NUMPAD7             = 0x67
	VK_NUMPAD8             = 0x68
	VK_NUMPAD9             = 0x69
	VK_MULTIPLY            = 0x6a
	VK_ADD                 = 0x6b
	VK_SEPARATOR           = 0x6c
	VK_SUBTRACT            = 0x6d
	VK_DECIMAL             = 0x6e
	VK_DIVIDE              = 0x6f
	VK_F1                  = 0x70
	VK_F2                  = 0x71
	VK_F3                  = 0x72
	VK_F4                  = 0x73
	VK_F5                  = 0x74
	VK_F6                  = 0x75
	VK_F7                  = 0x76
	VK_F8                  = 0x77
	VK_F9                  = 0x78
	VK_F10                 = 0x79
	VK_F11                 = 0x7a
	VK_F12                 = 0x7b
	VK_F13                 = 0x7c
	VK_F14                 = 0x7d
	VK_F15                 = 0x7e
	VK_F16                 = 0x7f
	VK_F17                 = 0x80
	VK_F18                 = 0x81
	VK_F19                 = 0x82
	VK_F20                 = 0x83
	VK_F21                 = 0x84
	VK_F22                 = 0x85
	VK_F23                 = 0x86
	VK_F24                 = 0x87
	VK_NUMLOCK             = 0x90
	VK_SCROLL              = 0x91
	VK_OEM_NEC_EQUAL       = 0x92
	VK_LSHIFT              = 0xa0
	VK_RSHIFT              = 0xa1
	VK_LCONTROL            = 0xa2
	VK_RCONTROL            = 0xa3
	VK_LMENU               = 0xa4
	VK_RMENU               = 0xa5
	VK_BROWSER_BACK        = 0xa6
	VK_BROWSER_FORWARD     = 0xa7
	VK_BROWSER_REFRESH     = 0xa8
	VK_BROWSER_STOP        = 0xa9
	VK_BROWSER_SEARCH      = 0xaa
	VK_BROWSER_FAVORITES   = 0xab
	VK_BROWSER_HOME        = 0xac
	VK_VOLUME_MUTE         = 0xad
	VK_VOLUME_DOWN         = 0xae
	VK_VOLUME_UP           = 0xaf
	VK_MEDIA_NEXT_TRACK    = 0xb0
	VK_MEDIA_PREV_TRACK    = 0xb1
	VK_MEDIA_STOP          = 0xb2
	VK_MEDIA_PLAY_PAUSE    = 0xb3
	VK_LAUNCH_MAIL         = 0xb4
	VK_LAUNCH_MEDIA_SELECT = 0xb5
	VK_LAUNCH_APP1         = 0xb6
	VK_LAUNCH_APP2         = 0xb7
	VK_OEM_1               = 0xba
	VK_OEM_PLUS            = 0xbb
	VK_OEM_COMMA           = 0xbc
	VK_OEM_MINUS           = 0xbd
	VK_OEM_PERIOD          = 0xbe
	VK_OEM_2               = 0xbf
	VK_OEM_3               = 0xc0
	VK_OEM_4               = 0xdb
	VK_OEM_5               = 0xdc
	VK_OEM_6               = 0xdd
	VK_OEM_7               = 0xde
	VK_OEM_102             = 0xe2
	VK_PROCESSKEY          = 0xe5
	VK_DBE_ALPHANUMERIC    = 0xf0
	VK_DBE_KATAKANA        = 0xf1
	VK_DBE_HIRAGANA        = 0xf2
	VK_DBE_SBCSCHAR        = 0xf3
	VK_DBE_DBCSCHAR        = 0xf4
	VK_DBE_ROMAN           = 0xf5
	VK_ATTN                = 0xf6
	VK_CRSEL               = 0xf7
	VK_EXSEL               = 0xf8
	VK_EREOF               = 0xf9
	VK_PLAY                = 0xfa
	VK_DBE_CODEINPUT       = 0xfa
	VK_ZOOM                = 0xfb
)

// ImageName is the name argument of LoadImageW: a path, or the number of a resource.
type ImageName struct {
	Path    []uint16
	Ordinal uint16
}

// Sys is every system call of this package. The strings end with a zero.
type Sys interface {
	CreateMenu() HMENU
	CreatePopupMenu() HMENU
	DestroyMenu(menu HMENU) bool
	IsMenu(menu HMENU) bool
	AppendMenuW(menu HMENU, flags uint32, id uintptr, text []uint16) bool
	InsertMenuW(menu HMENU, position, flags uint32, id uintptr, text []uint16) bool
	RemoveMenu(menu HMENU, position, flags uint32) bool
	GetMenuItemCount(menu HMENU) int32
	GetMenuInfo(menu HMENU, info *MENUINFO) bool
	SetMenuInfo(menu HMENU, info *MENUINFO) bool
	GetMenuItemInfoW(menu HMENU, item uint32, byPosition bool, info *MENUITEMINFOW) bool
	SetMenuItemInfoW(menu HMENU, item uint32, byPosition bool, info *MENUITEMINFOW) bool
	EnableMenuItem(menu HMENU, id, enable uint32) int32
	CheckMenuItem(menu HMENU, id, check uint32) uint32
	SetMenu(hwnd HWND, menu HMENU) bool
	GetMenu(hwnd HWND) HMENU
	DrawMenuBar(hwnd HWND) bool
	TrackPopupMenu(menu HMENU, flags uint32, x, y int32, hwnd HWND) int32

	CreateAcceleratorTableW(accels []ACCEL) HACCEL
	DestroyAcceleratorTable(table HACCEL) bool
	VkKeyScanW(ch uint16) int16

	SetWindowSubclass(hwnd HWND, proc *SubclassProc, uidSubclass, dwRefData uintptr) bool
	RemoveWindowSubclass(hwnd HWND, proc *SubclassProc, uidSubclass uintptr) bool
	DefSubclassProc(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr

	SendMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr
	PostMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) bool
	PostQuitMessage(code int32)
	GetActiveWindow() HWND
	SetForegroundWindow(hwnd HWND) bool
	ShowWindow(hwnd HWND, cmd int32) bool
	SendInput(inputs []KEYBDINPUT) uint32
	ClientToScreen(hwnd HWND, pt *POINT) bool
	GetCursorPos(pt *POINT) bool

	// GetDpiForWindow is false if this Windows does not have the function.
	GetDpiForWindow(hwnd HWND) (uint32, bool)
	HasGetDpiForMonitor() bool
	GetDpiForMonitor(monitor HMONITOR, kind int32) (dpiX uint32, hr HRESULT)
	MonitorFromWindow(hwnd HWND, flags uint32) HMONITOR
	IsProcessDPIAware() bool
	GetDeviceCaps(hdc HDC, index int32) int32

	GetDC(hwnd HWND) HDC
	GetWindowDC(hwnd HWND) HDC
	ReleaseDC(hwnd HWND, hdc HDC) int32
	CreateCompatibleDC(hdc HDC) HDC
	DeleteDC(hdc HDC) bool
	CreateDIBSection(hdc HDC, info *BITMAPINFO, usage uint32) HBITMAP
	SelectObject(hdc HDC, object HGDIOBJ) HGDIOBJ
	DeleteObject(object HGDIOBJ) bool
	DrawIconEx(hdc HDC, x, y int32, icon HICON, cx, cy int32, flags uint32) bool
	CreateSolidBrush(color uint32) HBRUSH
	FillRect(hdc HDC, rc *RECT, brush HBRUSH) int32
	SetBkMode(hdc HDC, mode int32) int32
	SetTextColor(hdc HDC, color uint32) uint32
	DrawTextW(hdc HDC, text []uint16, count int32, rc *RECT, format uint32) int32

	GetMenuBarInfo(hwnd HWND, object, item int32, info *MENUBARINFO) bool
	GetClientRect(hwnd HWND, rc *RECT) bool
	GetWindowRect(hwnd HWND, rc *RECT) bool
	MapWindowPoints(from, to HWND, rc *RECT) int32

	// CreateIcon and LoadImageW return what GetLastError says if the handle is 0.
	CreateIcon(width, height int32, planes, bitsPerPixel uint8, and, xor []byte) (HICON, muda.OsError)
	LoadImageW(instance HINSTANCE, name ImageName, kind uint32, cx, cy int32, flags uint32) (HICON, muda.OsError)
	DestroyIcon(icon HICON) bool
	SHGetStockIconInfo(id int32, flags uint32) (HICON, HRESULT)
	// GetInstanceHandle is the module that has the resources of the program.
	GetInstanceHandle() HINSTANCE

	// ShouldAppsUseDarkMode and IsDarkModeAllowedForWindow are the functions 132 and 137 of
	// uxtheme.dll. They have no name, and are false if this Windows does not have them.
	ShouldAppsUseDarkMode() bool
	IsDarkModeAllowedForWindow(hwnd HWND) bool
	// SystemParametersInfoA is the call with SPI_GETHIGHCONTRAST.
	SystemParametersInfoA(uiParam uint32, hc *HIGHCONTRASTA) bool

	// TaskDialogIndirect shows a dialog with an OK button and the information icon. It is false if the
	// program did not ask for version 6 of comctl32.dll in its manifest.
	TaskDialogIndirect(parent HWND, title, content []uint16) bool
	MessageBoxW(hwnd HWND, text, caption []uint16, flags uint32) int32
	// SpawnThread is std::thread::spawn.
	SpawnThread(fn func())
}
