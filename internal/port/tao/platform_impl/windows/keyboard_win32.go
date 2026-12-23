// Win32 types, constants and interface used by the translated Windows keyboard
// and IME files. Kept separate from win32.go so this slice does not conflict
// with W1. Upstream gets these from the windows crate; this file is not a
// translation.

package windows

// HKL is a Windows keyboard layout handle.
type HKL = uintptr

// HIMC is a Windows IME context handle.
type HIMC = uintptr

// MSG is the Win32 MSG structure used by PeekMessageW.
type MSG struct {
	Hwnd    HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
	Private uint32
}

// Primary language IDs.
const (
	LANG_JAPANESE uint32 = 0x11
	LANG_KOREAN   uint32 = 0x12
)

// MapVirtualKeyExW translation types.
const (
	MAPVK_VK_TO_VSC_EX uint32 = 4
	MAPVK_VSC_TO_VK_EX uint32 = 3
)

// IME composition string flags.
const (
	GCS_RESULTSTR uint32 = 0x0800
)

// Keyboard window messages.
const (
	WM_SETFOCUS    uint32 = 0x0007
	WM_KILLFOCUS   uint32 = 0x0008
	WM_KEYFIRST    uint32 = 0x0100
	WM_KEYDOWN     uint32 = 0x0100
	WM_KEYUP       uint32 = 0x0101
	WM_CHAR        uint32 = 0x0102
	WM_DEADCHAR    uint32 = 0x0103
	WM_SYSKEYDOWN  uint32 = 0x0104
	WM_SYSKEYUP    uint32 = 0x0105
	WM_SYSCHAR     uint32 = 0x0106
	WM_SYSDEADCHAR uint32 = 0x0107
	WM_KEYLAST     uint32 = 0x0109
	PM_NOREMOVE    uint32 = 0x0000
)

// Virtual-key codes used by keyboard.rs and keyboard_layout.rs.
const (
	VK_LBUTTON                         uint16 = 0x01
	VK_RBUTTON                         uint16 = 0x02
	VK_CANCEL                          uint16 = 0x03
	VK_MBUTTON                         uint16 = 0x04
	VK_XBUTTON1                        uint16 = 0x05
	VK_XBUTTON2                        uint16 = 0x06
	VK_BACK                            uint16 = 0x08
	VK_TAB                             uint16 = 0x09
	VK_CLEAR                           uint16 = 0x0C
	VK_RETURN                          uint16 = 0x0D
	VK_SHIFT                           uint16 = 0x10
	VK_CONTROL                         uint16 = 0x11
	VK_MENU                            uint16 = 0x12
	VK_PAUSE                           uint16 = 0x13
	VK_CAPITAL                         uint16 = 0x14
	VK_KANA                            uint16 = 0x15
	VK_HANGUL                          uint16 = 0x15
	VK_JUNJA                           uint16 = 0x17
	VK_FINAL                           uint16 = 0x18
	VK_HANJA                           uint16 = 0x19
	VK_KANJI                           uint16 = 0x19
	VK_ESCAPE                          uint16 = 0x1B
	VK_CONVERT                         uint16 = 0x1C
	VK_NONCONVERT                      uint16 = 0x1D
	VK_ACCEPT                          uint16 = 0x1E
	VK_MODECHANGE                      uint16 = 0x1F
	VK_SPACE                           uint16 = 0x20
	VK_PRIOR                           uint16 = 0x21
	VK_NEXT                            uint16 = 0x22
	VK_END                             uint16 = 0x23
	VK_HOME                            uint16 = 0x24
	VK_LEFT                            uint16 = 0x25
	VK_UP                              uint16 = 0x26
	VK_RIGHT                           uint16 = 0x27
	VK_DOWN                            uint16 = 0x28
	VK_SELECT                          uint16 = 0x29
	VK_PRINT                           uint16 = 0x2A
	VK_EXECUTE                         uint16 = 0x2B
	VK_SNAPSHOT                        uint16 = 0x2C
	VK_INSERT                          uint16 = 0x2D
	VK_DELETE                          uint16 = 0x2E
	VK_HELP                            uint16 = 0x2F
	VK_LWIN                            uint16 = 0x5B
	VK_RWIN                            uint16 = 0x5C
	VK_APPS                            uint16 = 0x5D
	VK_SLEEP                           uint16 = 0x5F
	VK_NUMPAD0                         uint16 = 0x60
	VK_NUMPAD1                         uint16 = 0x61
	VK_NUMPAD2                         uint16 = 0x62
	VK_NUMPAD3                         uint16 = 0x63
	VK_NUMPAD4                         uint16 = 0x64
	VK_NUMPAD5                         uint16 = 0x65
	VK_NUMPAD6                         uint16 = 0x66
	VK_NUMPAD7                         uint16 = 0x67
	VK_NUMPAD8                         uint16 = 0x68
	VK_NUMPAD9                         uint16 = 0x69
	VK_MULTIPLY                        uint16 = 0x6A
	VK_ADD                             uint16 = 0x6B
	VK_SEPARATOR                       uint16 = 0x6C
	VK_SUBTRACT                        uint16 = 0x6D
	VK_DECIMAL                         uint16 = 0x6E
	VK_DIVIDE                          uint16 = 0x6F
	VK_F1                              uint16 = 0x70
	VK_F2                              uint16 = 0x71
	VK_F3                              uint16 = 0x72
	VK_F4                              uint16 = 0x73
	VK_F5                              uint16 = 0x74
	VK_F6                              uint16 = 0x75
	VK_F7                              uint16 = 0x76
	VK_F8                              uint16 = 0x77
	VK_F9                              uint16 = 0x78
	VK_F10                             uint16 = 0x79
	VK_F11                             uint16 = 0x7A
	VK_F12                             uint16 = 0x7B
	VK_F13                             uint16 = 0x7C
	VK_F14                             uint16 = 0x7D
	VK_F15                             uint16 = 0x7E
	VK_F16                             uint16 = 0x7F
	VK_F17                             uint16 = 0x80
	VK_F18                             uint16 = 0x81
	VK_F19                             uint16 = 0x82
	VK_F20                             uint16 = 0x83
	VK_F21                             uint16 = 0x84
	VK_F22                             uint16 = 0x85
	VK_F23                             uint16 = 0x86
	VK_F24                             uint16 = 0x87
	VK_NAVIGATION_VIEW                 uint16 = 0x88
	VK_NAVIGATION_MENU                 uint16 = 0x89
	VK_NAVIGATION_UP                   uint16 = 0x8A
	VK_NAVIGATION_DOWN                 uint16 = 0x8B
	VK_NAVIGATION_LEFT                 uint16 = 0x8C
	VK_NAVIGATION_RIGHT                uint16 = 0x8D
	VK_NAVIGATION_ACCEPT               uint16 = 0x8E
	VK_NAVIGATION_CANCEL               uint16 = 0x8F
	VK_NUMLOCK                         uint16 = 0x90
	VK_SCROLL                          uint16 = 0x91
	VK_OEM_NEC_EQUAL                   uint16 = 0x92
	VK_OEM_FJ_MASSHOU                  uint16 = 0x93
	VK_OEM_FJ_TOUROKU                  uint16 = 0x94
	VK_OEM_FJ_LOYA                     uint16 = 0x95
	VK_OEM_FJ_ROYA                     uint16 = 0x96
	VK_LSHIFT                          uint16 = 0xA0
	VK_RSHIFT                          uint16 = 0xA1
	VK_LCONTROL                        uint16 = 0xA2
	VK_RCONTROL                        uint16 = 0xA3
	VK_LMENU                           uint16 = 0xA4
	VK_RMENU                           uint16 = 0xA5
	VK_BROWSER_BACK                    uint16 = 0xA6
	VK_BROWSER_FORWARD                 uint16 = 0xA7
	VK_BROWSER_REFRESH                 uint16 = 0xA8
	VK_BROWSER_STOP                    uint16 = 0xA9
	VK_BROWSER_SEARCH                  uint16 = 0xAA
	VK_BROWSER_FAVORITES               uint16 = 0xAB
	VK_BROWSER_HOME                    uint16 = 0xAC
	VK_VOLUME_MUTE                     uint16 = 0xAD
	VK_VOLUME_DOWN                     uint16 = 0xAE
	VK_VOLUME_UP                       uint16 = 0xAF
	VK_MEDIA_NEXT_TRACK                uint16 = 0xB0
	VK_MEDIA_PREV_TRACK                uint16 = 0xB1
	VK_MEDIA_STOP                      uint16 = 0xB2
	VK_MEDIA_PLAY_PAUSE                uint16 = 0xB3
	VK_LAUNCH_MAIL                     uint16 = 0xB4
	VK_LAUNCH_MEDIA_SELECT             uint16 = 0xB5
	VK_LAUNCH_APP1                     uint16 = 0xB6
	VK_LAUNCH_APP2                     uint16 = 0xB7
	VK_OEM_1                           uint16 = 0xBA
	VK_OEM_PLUS                        uint16 = 0xBB
	VK_OEM_COMMA                       uint16 = 0xBC
	VK_OEM_MINUS                       uint16 = 0xBD
	VK_OEM_PERIOD                      uint16 = 0xBE
	VK_OEM_2                           uint16 = 0xBF
	VK_OEM_3                           uint16 = 0xC0
	VK_ABNT_C2                         uint16 = 0xC2
	VK_GAMEPAD_A                       uint16 = 0xC3
	VK_GAMEPAD_B                       uint16 = 0xC4
	VK_GAMEPAD_X                       uint16 = 0xC5
	VK_GAMEPAD_Y                       uint16 = 0xC6
	VK_GAMEPAD_RIGHT_SHOULDER          uint16 = 0xC7
	VK_GAMEPAD_LEFT_SHOULDER           uint16 = 0xC8
	VK_GAMEPAD_LEFT_TRIGGER            uint16 = 0xC9
	VK_GAMEPAD_RIGHT_TRIGGER           uint16 = 0xCA
	VK_GAMEPAD_DPAD_UP                 uint16 = 0xCB
	VK_GAMEPAD_DPAD_DOWN               uint16 = 0xCC
	VK_GAMEPAD_DPAD_LEFT               uint16 = 0xCD
	VK_GAMEPAD_DPAD_RIGHT              uint16 = 0xCE
	VK_GAMEPAD_MENU                    uint16 = 0xCF
	VK_GAMEPAD_VIEW                    uint16 = 0xD0
	VK_GAMEPAD_LEFT_THUMBSTICK_BUTTON  uint16 = 0xD1
	VK_GAMEPAD_RIGHT_THUMBSTICK_BUTTON uint16 = 0xD2
	VK_GAMEPAD_LEFT_THUMBSTICK_UP      uint16 = 0xD3
	VK_GAMEPAD_LEFT_THUMBSTICK_DOWN    uint16 = 0xD4
	VK_GAMEPAD_LEFT_THUMBSTICK_RIGHT   uint16 = 0xD5
	VK_GAMEPAD_LEFT_THUMBSTICK_LEFT    uint16 = 0xD6
	VK_GAMEPAD_RIGHT_THUMBSTICK_UP     uint16 = 0xD7
	VK_GAMEPAD_RIGHT_THUMBSTICK_DOWN   uint16 = 0xD8
	VK_GAMEPAD_RIGHT_THUMBSTICK_RIGHT  uint16 = 0xD9
	VK_GAMEPAD_RIGHT_THUMBSTICK_LEFT   uint16 = 0xDA
	VK_OEM_4                           uint16 = 0xDB
	VK_OEM_5                           uint16 = 0xDC
	VK_OEM_6                           uint16 = 0xDD
	VK_OEM_7                           uint16 = 0xDE
	VK_OEM_8                           uint16 = 0xDF
	VK_OEM_AX                          uint16 = 0xE1
	VK_OEM_102                         uint16 = 0xE2
	VK_ICO_HELP                        uint16 = 0xE3
	VK_ICO_00                          uint16 = 0xE4
	VK_PROCESSKEY                      uint16 = 0xE5
	VK_ICO_CLEAR                       uint16 = 0xE6
	VK_PACKET                          uint16 = 0xE7
	VK_OEM_RESET                       uint16 = 0xE9
	VK_OEM_JUMP                        uint16 = 0xEA
	VK_OEM_PA1                         uint16 = 0xEB
	VK_OEM_PA2                         uint16 = 0xEC
	VK_OEM_PA3                         uint16 = 0xED
	VK_OEM_WSCTRL                      uint16 = 0xEE
	VK_OEM_CUSEL                       uint16 = 0xEF
	VK_OEM_ATTN                        uint16 = 0xF0
	VK_OEM_FINISH                      uint16 = 0xF1
	VK_OEM_COPY                        uint16 = 0xF2
	VK_OEM_AUTO                        uint16 = 0xF3
	VK_OEM_ENLW                        uint16 = 0xF4
	VK_OEM_BACKTAB                     uint16 = 0xF5
	VK_ATTN                            uint16 = 0xF6
	VK_CRSEL                           uint16 = 0xF7
	VK_EXSEL                           uint16 = 0xF8
	VK_EREOF                           uint16 = 0xF9
	VK_PLAY                            uint16 = 0xFA
	VK_ZOOM                            uint16 = 0xFB
	VK_NONAME                          uint16 = 0xFC
	VK_PA1                             uint16 = 0xFD
	VK_OEM_CLEAR                       uint16 = 0xFE
)

// keyboardWin32 is every Win32 call made by keyboard.go, keyboard_layout.go,
// keycode.go and ime.go.
type keyboardWin32 interface {
	GetKeyboardLayout(threadID uint32) HKL
	GetKeyboardState(state *[256]byte) bool
	GetAsyncKeyState(vkey int32) int16
	GetKeyState(vkey int32) int16
	MapVirtualKeyEx(code, mapType uint32, hkl HKL) uint32
	ToUnicodeEx(vkey, scancode uint32, keyState *[256]byte, buf []uint16, flags uint32, hkl HKL) int32
	PeekKeyMessage(hwnd HWND, msgMin, msgMax, removeMsg uint32) (MSG, bool)
	ImmGetContext(hwnd HWND) HIMC
	ImmGetCompositionString(himc HIMC, index uint32, buf []byte) int32
	ImmReleaseContext(hwnd HWND, himc HIMC) bool
}

// kbdSys is installed by keyboard_win32_windows.go on Windows and by fakes in
// tests.
var kbdSys keyboardWin32
