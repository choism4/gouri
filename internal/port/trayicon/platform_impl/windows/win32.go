// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// What the files here need of the Windows API. Not a translation. The names are those of windows-sys.

package windows

import (
	menus "github.com/choism4/gouri/internal/port/muda/platform_impl/windows"
	"github.com/choism4/gouri/internal/port/trayicon"
)

type (
	HWND      = menus.HWND
	HMENU     = menus.HMENU
	HICON     = menus.HICON
	HINSTANCE = menus.HINSTANCE
	HRESULT   = menus.HRESULT
	POINT     = menus.POINT
	RECT      = menus.RECT
)

const (
	S_OK = 0

	CW_USEDEFAULT = -0x80000000
	GWL_USERDATA  = -21
	MSGFLT_ALLOW  = 1

	WM_NULL          = 0x0000
	WM_CREATE        = 0x0001
	WM_DESTROY       = 0x0002
	WM_NCCREATE      = 0x0081
	WM_TIMER         = 0x0113
	WM_MOUSEMOVE     = 0x0200
	WM_LBUTTONDOWN   = 0x0201
	WM_LBUTTONUP     = 0x0202
	WM_LBUTTONDBLCLK = 0x0203
	WM_RBUTTONDOWN   = 0x0204
	WM_RBUTTONUP     = 0x0205
	WM_RBUTTONDBLCLK = 0x0206
	WM_MBUTTONDOWN   = 0x0207
	WM_MBUTTONUP     = 0x0208
	WM_MBUTTONDBLCLK = 0x0209

	WS_OVERLAPPED     = 0x00000000
	WS_EX_TRANSPARENT = 0x00000020
	WS_EX_TOOLWINDOW  = 0x00000080
	WS_EX_LAYERED     = 0x00080000
	WS_EX_NOACTIVATE  = 0x08000000

	TPM_LEFTALIGN   = 0x0000
	TPM_BOTTOMALIGN = 0x0020

	IMAGE_ICON      = 1
	LR_LOADFROMFILE = 0x0010
	LR_DEFAULTSIZE  = 0x0040

	NIM_ADD    = 0
	NIM_MODIFY = 1
	NIM_DELETE = 2

	NIF_MESSAGE = 0x01
	NIF_ICON    = 0x02
	NIF_TIP     = 0x04
	NIF_STATE   = 0x08
	NIF_GUID    = 0x20

	NIS_HIDDEN = 1
)

// GUID is the Win32 GUID.
type GUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// NOTIFYICONDATAW is the Win32 NOTIFYICONDATAW.
type NOTIFYICONDATAW struct {
	CbSize           uint32
	HWnd             HWND
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            HICON
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32 // or uTimeout
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         GUID
	HBalloonIcon     HICON
}

// NOTIFYICONIDENTIFIER is the Win32 NOTIFYICONIDENTIFIER.
type NOTIFYICONIDENTIFIER struct {
	CbSize   uint32
	HWnd     HWND
	UID      uint32
	GuidItem GUID
}

// Sys is every system call of this package. Slices of UTF-16 end with a zero. Those also in menus.Sys do
// the same as there.
type Sys interface {
	SHGetStockIconInfo(id int32, flags uint32) (HICON, HRESULT)
	CreateIcon(width, height int32, planes, bitsPerPixel uint8, and, xor []byte) (HICON, trayicon.OsError)
	LoadImageW(instance HINSTANCE, name menus.ImageName, kind uint32, cx, cy int32, flags uint32) (HICON, trayicon.OsError)
	DestroyIcon(icon HICON) bool
	GetInstanceHandle() HINSTANCE
	GetCurrentThreadId() uint32
	// GetWindowThreadProcessId returns the thread of the window, or 0 if there is no such window.
	GetWindowThreadProcessId(hwnd HWND) uint32

	// RegisterClassW registers a class with trayProc as its procedure. The rest of WNDCLASSW is zero. It
	// fails if the class exists.
	RegisterClassW(className []uint16, instance HINSTANCE) bool
	// CreateWindowExW makes a window without title, parent, menu and lpParam.
	CreateWindowExW(exStyle uint32, className []uint16, style uint32, x, y, width, height int32, instance HINSTANCE) (HWND, trayicon.OsError)
	DestroyWindow(hwnd HWND) bool
	DefWindowProcW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr
	// GetWindowLongPtrW and SetWindowLongPtrW are GetWindowLongW and SetWindowLongW on 32-bit Windows.
	GetWindowLongPtrW(hwnd HWND, index int32) uintptr
	SetWindowLongPtrW(hwnd HWND, index int32, value uintptr) uintptr
	RegisterWindowMessageA(name string) uint32
	ChangeWindowMessageFilterEx(hwnd HWND, msg, action uint32) bool

	SendMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr
	PostMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) bool
	// SendNotifyMessageW sends to a window of another thread without waiting for it.
	SendNotifyMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) bool
	// SetTimer starts a timer that calls trayTimerProc, or starts it again.
	SetTimer(hwnd HWND, id uintptr, milliseconds uint32) uintptr
	KillTimer(hwnd HWND, id uintptr) bool
	GetCursorPos(pt *POINT) bool
	SetForegroundWindow(hwnd HWND) bool
	TrackPopupMenu(menu HMENU, flags uint32, x, y int32, hwnd HWND) int32

	// Shell_NotifyIconW also returns what GetLastError says if it failed.
	Shell_NotifyIconW(message uint32, data *NOTIFYICONDATAW) (bool, trayicon.OsError)
	Shell_NotifyIconGetRect(identifier *NOTIFYICONIDENTIFIER, rect *RECT) HRESULT
}
