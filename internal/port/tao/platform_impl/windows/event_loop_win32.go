// Win32 types, constants and calls used by the event loop, dark mode and raw input,
// under their Windows SDK names. Upstream gets these from the windows crate; this file
// is not a translation. MSG is in keyboard_win32.go.

package windows

import (
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao"
)

// RAWINPUTDEVICE is the Win32 RAWINPUTDEVICE.
type RAWINPUTDEVICE struct {
	UsUsagePage uint16
	UsUsage     uint16
	DwFlags     uint32
	HwndTarget  HWND
}

// RAWINPUTDEVICELIST is the Win32 RAWINPUTDEVICELIST.
type RAWINPUTDEVICELIST struct {
	HDevice uintptr
	DwType  uint32
}

// RAWINPUTHEADER is the Win32 RAWINPUTHEADER.
type RAWINPUTHEADER struct {
	DwType  uint32
	DwSize  uint32
	HDevice uintptr
	WParam  uintptr
}

// RAWINPUT is the Win32 RAWINPUT. Its largest variant, RAWMOUSE, has 24 bytes.
type RAWINPUT struct {
	Header RAWINPUTHEADER
	Data   [6]uint32
}

// RAWMOUSE is the Win32 RAWMOUSE.
type RAWMOUSE struct {
	UsFlags            uint16
	_                  uint16
	UsButtonFlags      uint16
	UsButtonData       uint16
	UlRawButtons       uint32
	LLastX             int32
	LLastY             int32
	UlExtraInformation uint32
}

// RAWKEYBOARD is the Win32 RAWKEYBOARD.
type RAWKEYBOARD struct {
	MakeCode         uint16
	Flags            uint16
	Reserved         uint16
	VKey             uint16
	Message          uint32
	ExtraInformation uint32
}

func (d *RAWINPUT) mouse() *RAWMOUSE       { return (*RAWMOUSE)(unsafe.Pointer(&d.Data)) }
func (d *RAWINPUT) keyboard() *RAWKEYBOARD { return (*RAWKEYBOARD)(unsafe.Pointer(&d.Data)) }

// RID_DEVICE_INFO is the Win32 RID_DEVICE_INFO. Its largest variant,
// RID_DEVICE_INFO_KEYBOARD, has 24 bytes.
type RID_DEVICE_INFO struct {
	CbSize uint32
	DwType uint32
	Union  [6]uint32
}

// RID_DEVICE_INFO_MOUSE is the Win32 RID_DEVICE_INFO_MOUSE.
type RID_DEVICE_INFO_MOUSE struct {
	DwId                uint32
	DwNumberOfButtons   uint32
	DwSampleRate        uint32
	FHasHorizontalWheel int32
}

// RID_DEVICE_INFO_KEYBOARD is the Win32 RID_DEVICE_INFO_KEYBOARD.
type RID_DEVICE_INFO_KEYBOARD struct {
	DwType                 uint32
	DwSubType              uint32
	DwKeyboardMode         uint32
	DwNumberOfFunctionKeys uint32
	DwNumberOfIndicators   uint32
	DwNumberOfKeysTotal    uint32
}

// RID_DEVICE_INFO_HID is the Win32 RID_DEVICE_INFO_HID.
type RID_DEVICE_INFO_HID struct {
	DwVendorId      uint32
	DwProductId     uint32
	DwVersionNumber uint32
	UsUsagePage     uint16
	UsUsage         uint16
}

const (
	WS_OVERLAPPED    uint32 = 0
	WS_EX_TOOLWINDOW uint32 = 0x00000080

	WM_PAINT               uint32 = 0x000F
	WM_ENDSESSION          uint32 = 0x0016
	WM_NCDESTROY           uint32 = 0x0082
	WM_NCACTIVATE          uint32 = 0x0086
	WM_INPUT_DEVICE_CHANGE uint32 = 0x00FE
	WM_INPUT               uint32 = 0x00FF

	PM_REMOVE           uint32 = 0x0001
	PM_QS_PAINT         uint32 = 0x0020 << 16
	QS_ALLEVENTS        uint32 = 0x04BF
	MWMO_INPUTAVAILABLE uint32 = 0x0004
	WAIT_TIMEOUT        uint32 = 258
	INFINITE            uint32 = 0xFFFFFFFF

	GIDC_ARRIVAL uint32 = 1
	GIDC_REMOVAL uint32 = 2

	HID_USAGE_PAGE_GENERIC     uint16 = 0x01
	HID_USAGE_GENERIC_MOUSE    uint16 = 0x02
	HID_USAGE_GENERIC_KEYBOARD uint16 = 0x06

	RIDEV_REMOVE    uint32 = 0x00000001
	RIDEV_INPUTSINK uint32 = 0x00000100
	RIDEV_DEVNOTIFY uint32 = 0x00002000

	RID_INPUT       uint32 = 0x10000003
	RIDI_DEVICENAME uint32 = 0x20000007
	RIDI_DEVICEINFO uint32 = 0x2000000B

	RIM_TYPEMOUSE    uint32 = 0
	RIM_TYPEKEYBOARD uint32 = 1
	RIM_TYPEHID      uint32 = 2

	RI_KEY_E0 uint16 = 2
	RI_KEY_E1 uint16 = 4

	RI_MOUSE_LEFT_BUTTON_DOWN   uint16 = 0x0001
	RI_MOUSE_LEFT_BUTTON_UP     uint16 = 0x0002
	RI_MOUSE_RIGHT_BUTTON_DOWN  uint16 = 0x0004
	RI_MOUSE_RIGHT_BUTTON_UP    uint16 = 0x0008
	RI_MOUSE_MIDDLE_BUTTON_DOWN uint16 = 0x0010
	RI_MOUSE_MIDDLE_BUTTON_UP   uint16 = 0x0020
	RI_MOUSE_WHEEL              uint16 = 0x0400

	WHEEL_DELTA = 120

	WM_USER uint32 = 0x0400
)

// eventLoopWin32 is the part of win32 for the event loop, dark mode and raw input.
type eventLoopWin32 interface {
	// Threads and messages.
	GetCurrentThreadId() uint32
	// SetProcessPriorityBoost is for the current process. An error is ignored.
	SetProcessPriorityBoost(disable bool)
	// MainThreadId is the thread that started the process.
	MainThreadId() uint32
	// ThreadEventTargetProc is ThreadEventTargetCallback as a native window procedure.
	ThreadEventTargetProc() uintptr
	// GetMessage returns true unless the message is WM_QUIT, also on an error.
	GetMessage(msg *MSG, hwnd HWND, msgMin, msgMax uint32) bool
	PeekMessage(msg *MSG, hwnd HWND, msgMin, msgMax, remove uint32) bool
	TranslateMessage(msg *MSG)
	DispatchMessage(msg *MSG)
	PostThreadMessage(threadID, msg uint32, wParam, lParam uintptr) bool
	MsgWaitForMultipleObjectsEx(milliseconds, wakeMask, flags uint32) uint32
	DefWindowProc(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr
	ValidateRect(hwnd HWND)
	// GetUpdateRect reports whether there is an update region.
	GetUpdateRect(hwnd HWND) bool
	GetCursorPos() (POINT, error)
	// InstantNow is Instant::now.
	InstantNow() tao.Instant

	// Raw input. The device functions return Windows' status, ^0 for an error.
	RegisterRawInputDevices(devices []RAWINPUTDEVICE) bool
	GetRawInputData(handle uintptr, data *RAWINPUT) uint32
	// GetRawInputDeviceList returns the number of devices if list is nil, otherwise how
	// many it has stored.
	GetRawInputDeviceList(list []RAWINPUTDEVICELIST) (uint32, bool)
	GetRawInputDeviceInfo(handle uintptr, info *RID_DEVICE_INFO) uint32
	GetRawInputDeviceName(handle uintptr, name []uint16, size *uint32) uint32

	// Dark mode. The Uxtheme functions have no names, and do nothing if they are missing.
	UxthemeAllowDarkModeForApp(allow bool)
	UxthemeSetPreferredAppMode(mode int32)
	UxthemeRefreshImmersiveColorPolicyState()
	UxthemeAllowDarkModeForWindow(hwnd HWND, allow bool)
	UxthemeShouldAppsUseDarkMode() bool
	DwmSetWindowAttributeBool(hwnd HWND, attribute uint32, value bool)
	RegGetCurrentUserDWORD(subKey, value string) (uint32, bool)
	// GetHighContrastFlags is SystemParametersInfoA(SPI_GETHIGHCONTRAST). It passes a
	// cbSize of 0, as upstream.
	GetHighContrastFlags() (uint32, bool)

	procedureWin32
}
