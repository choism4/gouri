//go:build windows

package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

var (
	user32Probe                  = syscall.NewLazyDLL("user32.dll")
	procGetForegroundWindow      = user32Probe.NewProc("GetForegroundWindow")
	procGetWindowTextW           = user32Probe.NewProc("GetWindowTextW")
	procGetClassNameW            = user32Probe.NewProc("GetClassNameW")
	procGetWindowThreadProcessId = user32Probe.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible          = user32Probe.NewProc("IsWindowVisible")
	procGetWindow                = user32Probe.NewProc("GetWindow")
	procGetCursorPos             = user32Probe.NewProc("GetCursorPos")
	procGetGUIThreadInfo         = user32Probe.NewProc("GetGUIThreadInfo")
	procEnumWindows              = user32Probe.NewProc("EnumWindows")
)

type probePoint struct{ X, Y int32 }

type guiThreadInfo struct {
	cbSize        uint32
	flags         uint32
	hwndActive    uintptr
	hwndFocus     uintptr
	hwndCapture   uintptr
	hwndMenuOwner uintptr
	hwndMoveSize  uintptr
	hwndCaret     uintptr
	rcCaret       winRect
}

func winClass(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [256]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

func winText(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [256]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

func winPIDTID(hwnd uintptr) (pid, tid uint32) {
	if hwnd == 0 {
		return 0, 0
	}
	r, _, _ := procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid, uint32(r)
}

func describeHWND(hwnd uintptr) map[string]any {
	if hwnd == 0 {
		return nil
	}
	pid, tid := winPIDTID(hwnd)
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	owner, _, _ := procGetWindow.Call(hwnd, 4 /* GW_OWNER */)
	var wr winRect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
	return map[string]any{
		"hwnd":    fmt.Sprintf("0x%x", hwnd),
		"pid":     pid,
		"tid":     tid,
		"visible": vis != 0,
		"class":   winClass(hwnd),
		"title":   winText(hwnd),
		"owner":   fmt.Sprintf("0x%x", owner),
		"rect":    fmt.Sprintf("%d,%d-%d,%d", wr.Left, wr.Top, wr.Right, wr.Bottom),
	}
}

func probeState() (any, error) {
	selfPID := uint32(os.Getpid())
	fg, _, _ := procGetForegroundWindow.Call()
	var pt probePoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	var gti guiThreadInfo
	gti.cbSize = uint32(unsafe.Sizeof(gti))
	_, fgTID := winPIDTID(fg)
	procGetGUIThreadInfo.Call(uintptr(fgTID), uintptr(unsafe.Pointer(&gti)))

	var ownWins []map[string]any
	var dialogs []map[string]any
	cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		pid, _ := winPIDTID(hwnd)
		cls := winClass(hwnd)
		if pid == selfPID {
			ownWins = append(ownWins, describeHWND(hwnd))
		}
		if cls == "#32770" {
			dialogs = append(dialogs, describeHWND(hwnd))
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)

	return map[string]any{
		"selfPID":    selfPID,
		"cursor":     fmt.Sprintf("%d,%d", pt.X, pt.Y),
		"foreground": describeHWND(fg),
		"gui": map[string]any{
			"flags":     gti.flags,
			"active":    describeHWND(gti.hwndActive),
			"focus":     describeHWND(gti.hwndFocus),
			"capture":   describeHWND(gti.hwndCapture),
			"menuOwner": describeHWND(gti.hwndMenuOwner),
		},
		"ownWindows": ownWins,
		"dialogs":    dialogs,
	}, nil
}
