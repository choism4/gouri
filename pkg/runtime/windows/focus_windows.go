//go:build windows

package windows

import (
	"unsafe"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

const (
	vkLMenu              = 0xA4
	mapvkVKToVSC         = 0
	keyeventfExtendedKey = 0x0001
	keyeventfKeyUp       = 0x0002
)

var procMapVirtualKeyW = syswin32.User32DLL.NewProc("MapVirtualKeyW")

// forceWindowActive is tao's force_window_active: try SetForegroundWindow,
// and when the foreground lock refuses it (another process took the
// foreground), press and release Alt with SendInput, which lets this
// process take the foreground, and try again. Window thread.
func forceWindowActive(hwnd uintptr) {
	if ok, _, _ := syswin32.ProcSetForegroundWin.Call(hwnd); ok != 0 {
		return
	}
	sc, _, _ := procMapVirtualKeyW.Call(vkMenu, mapvkVKToVSC)
	const inputKeyboard = 1
	in := [2]keybdInput{
		{typ: inputKeyboard, wVk: vkLMenu, wScan: uint16(sc), dwFlags: keyeventfExtendedKey},
		{typ: inputKeyboard, wVk: vkLMenu, wScan: uint16(sc), dwFlags: keyeventfExtendedKey | keyeventfKeyUp},
	}
	_, _, _ = procSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	_, _, _ = syswin32.ProcSetForegroundWin.Call(hwnd)
}
