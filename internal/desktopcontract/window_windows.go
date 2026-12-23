//go:build windows

package desktopcontract

import (
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/pkg/core"
)

const (
	smCXMaxTrack uint32 = 59
	smCYMaxTrack uint32 = 60
)

var procGetMenu = syswin32.User32DLL.NewProc("GetMenu")

// On Windows, a framed window is limited by SM_CXMAXTRACK/SM_CYMAXTRACK for its
// DPI minus the non-client frame from AdjustWindowRectExForDpi.
func clampDefaultWindowSize(w core.Window, wantW, wantH int) (int, int) {
	nw, ok := w.(core.NativeWindowProvider)
	if !ok {
		return wantW, wantH
	}
	hwnd := nw.NativeHandle()
	if hwnd == 0 {
		return wantW, wantH
	}
	dpi := syswin32.GetWindowDPI(hwnd)
	style := syswin32.GetWindowLongStyle(hwnd)
	exStyle := getWindowLongExStyle(hwnd)
	hMenu, _, _ := procGetMenu.Call(hwnd)
	frameW, frameH := syswin32.ComputeOuterWindowSize(0, 0, style, exStyle, hMenu != 0, dpi)
	if maxW := syswin32.GetSystemMetricsForDPI(smCXMaxTrack, dpi); maxW > 0 {
		wantW = min(wantW, max(1, int(maxW-frameW)))
	}
	if maxH := syswin32.GetSystemMetricsForDPI(smCYMaxTrack, dpi); maxH > 0 {
		wantH = min(wantH, max(1, int(maxH-frameH)))
	}
	return wantW, wantH
}

func getWindowLongExStyle(hwnd uintptr) uint32 {
	const gwlExStyle = ^uintptr(19) // GWL_EXSTYLE (-20)
	if syswin32.ProcGetWindowLongPtrW.Find() == nil {
		r1, _, _ := syswin32.ProcGetWindowLongPtrW.Call(hwnd, gwlExStyle)
		return uint32(r1)
	}
	r1, _, _ := syswin32.ProcGetWindowLongW.Call(hwnd, gwlExStyle)
	return uint32(r1)
}
