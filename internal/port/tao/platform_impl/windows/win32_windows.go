//go:build windows

package windows

import (
	"runtime"
	"syscall"
	"unsafe"
)

func init() { sys = user32{} }

var (
	user32DLL = syscall.NewLazyDLL("user32.dll")

	procChangeDisplaySettingsExW = user32DLL.NewProc("ChangeDisplaySettingsExW")
	procClientToScreen           = user32DLL.NewProc("ClientToScreen")
	procClipCursor               = user32DLL.NewProc("ClipCursor")
	procEnableMenuItem           = user32DLL.NewProc("EnableMenuItem")
	procGetActiveWindow          = user32DLL.NewProc("GetActiveWindow")
	procGetClientRect            = user32DLL.NewProc("GetClientRect")
	procGetClipCursor            = user32DLL.NewProc("GetClipCursor")
	procGetForegroundWindow      = user32DLL.NewProc("GetForegroundWindow")
	procGetMonitorInfoW          = user32DLL.NewProc("GetMonitorInfoW")
	procGetSystemMenu            = user32DLL.NewProc("GetSystemMenu")
	procGetSystemMetrics         = user32DLL.NewProc("GetSystemMetrics")
	procGetWindowPlacement       = user32DLL.NewProc("GetWindowPlacement")
	procGetWindowRect            = user32DLL.NewProc("GetWindowRect")
	procInvalidateRgn            = user32DLL.NewProc("InvalidateRgn")
	procIsIconic                 = user32DLL.NewProc("IsIconic")
	procMonitorFromRect          = user32DLL.NewProc("MonitorFromRect")
	procMonitorFromWindow        = user32DLL.NewProc("MonitorFromWindow")
	procPeekMessageW             = user32DLL.NewProc("PeekMessageW")
	procRegisterWindowMessageW   = user32DLL.NewProc("RegisterWindowMessageW")
	procSendMessageW             = user32DLL.NewProc("SendMessageW")
	procSetWindowLongW           = user32DLL.NewProc("SetWindowLongW")
	procSetWindowPlacement       = user32DLL.NewProc("SetWindowPlacement")
	procSetWindowPos             = user32DLL.NewProc("SetWindowPos")
	procShowCursor               = user32DLL.NewProc("ShowCursor")
	procShowWindow               = user32DLL.NewProc("ShowWindow")
)

// user32 implements win32. Structs are passed by pointer inside the argument list
// of LazyProc.Call, which keeps them alive and in place for the call.
type user32 struct{}

func boolArg(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

func (user32) ChangeDisplaySettingsEx(deviceName []uint16, mode *DEVMODEW, flags uint32) int32 {
	var name *uint16
	if len(deviceName) > 0 {
		name = &deviceName[0]
	}
	r, _, _ := procChangeDisplaySettingsExW.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(mode)), 0, uintptr(flags), 0)
	runtime.KeepAlive(deviceName)
	return int32(r)
}

func (user32) ClientToScreen(hwnd HWND, p POINT) (POINT, bool) {
	r, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	return p, r != 0
}

func (user32) ClipCursor(rect *RECT) bool {
	r, _, _ := procClipCursor.Call(uintptr(unsafe.Pointer(rect)))
	return r != 0
}

func (user32) EnableMenuItem(menu uintptr, item, flags uint32) {
	_, _, _ = procEnableMenuItem.Call(menu, uintptr(item), uintptr(flags))
}

func (user32) GetActiveWindow() HWND {
	r, _, _ := procGetActiveWindow.Call()
	return r
}

func (user32) GetForegroundWindow() HWND {
	r, _, _ := procGetForegroundWindow.Call()
	return r
}

func (user32) GetClientRect(hwnd HWND) (rect RECT, ok bool) {
	r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	return rect, r != 0
}

func (user32) GetClipCursor() (rect RECT, ok bool) {
	r, _, _ := procGetClipCursor.Call(uintptr(unsafe.Pointer(&rect)))
	return rect, r != 0
}

func (user32) GetMonitorInfo(monitor MonitorHandle) (MONITORINFOEXW, bool) {
	info := MONITORINFOEXW{CbSize: uint32(unsafe.Sizeof(MONITORINFOEXW{}))}
	r, _, _ := procGetMonitorInfoW.Call(uintptr(monitor), uintptr(unsafe.Pointer(&info)))
	return info, r != 0
}

func (user32) GetSystemMenu(hwnd HWND) uintptr {
	r, _, _ := procGetSystemMenu.Call(hwnd, 0)
	return r
}

func (user32) GetSystemMetrics(index int32) int32 {
	r, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int32(r)
}

func (user32) GetWindowPlacement(hwnd HWND) (WINDOWPLACEMENT, bool) {
	// Upstream passes a zeroed struct although the documentation asks for Length.
	// Windows accepts that and fills in Length, so the saved placement can be set
	// again (port/reference/windows-window, scenario "placement"): no difference.
	p := WINDOWPLACEMENT{Length: uint32(unsafe.Sizeof(WINDOWPLACEMENT{}))}
	r, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	return p, r != 0
}

func (user32) GetWindowRect(hwnd HWND) (rect RECT, ok bool) {
	r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	return rect, r != 0
}

func (user32) InvalidateRgn(hwnd HWND) { _, _, _ = procInvalidateRgn.Call(hwnd, 0, 0) }

func (user32) IsIconic(hwnd HWND) bool {
	r, _, _ := procIsIconic.Call(hwnd)
	return r != 0
}

func (user32) MonitorFromRect(rect RECT, flags uint32) MonitorHandle {
	r, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&rect)), uintptr(flags))
	return MonitorHandle(r)
}

func (user32) MonitorFromWindow(hwnd HWND, flags uint32) MonitorHandle {
	r, _, _ := procMonitorFromWindow.Call(hwnd, uintptr(flags))
	return MonitorHandle(r)
}

func (user32) PeekMessageNoRemove() {
	const pmNoRemove = 0
	var msg struct {
		hwnd           uintptr
		message        uint32
		wParam, lParam uintptr
		time           uint32
		pt             POINT
		private        uint32
	}
	_, _, _ = procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, pmNoRemove)
}

func (user32) RegisterWindowMessage(name string) uint32 {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(p)))
	return uint32(r)
}

func (user32) SendMessage(hwnd HWND, msg uint32, wParam, lParam uintptr) {
	_, _, _ = procSendMessageW.Call(hwnd, uintptr(msg), wParam, lParam)
}

func (user32) SetWindowLong(hwnd HWND, index int32, value uint32) {
	_, _, _ = procSetWindowLongW.Call(hwnd, uintptr(index), uintptr(value))
}

func (user32) SetWindowPlacement(hwnd HWND, placement WINDOWPLACEMENT) {
	_, _, _ = procSetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&placement)))
}

func (user32) SetWindowPos(hwnd, after HWND, x, y, cx, cy int32, flags uint32) {
	_, _, _ = procSetWindowPos.Call(hwnd, after, uintptr(x), uintptr(y), uintptr(cx), uintptr(cy), uintptr(flags))
}

func (user32) ShowCursor(show bool) { _, _, _ = procShowCursor.Call(boolArg(show)) }

func (user32) ShowWindow(hwnd HWND, cmd int32) { _, _, _ = procShowWindow.Call(hwnd, uintptr(cmd)) }
