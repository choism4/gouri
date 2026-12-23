//go:build windows

// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The real system calls. Not a translation, apart from the arguments that upstream passes in every
// call, and get_window_long and set_window_long of src/platform_impl/windows/util.rs.

package windows

import (
	"log/slog"
	"math/bits"
	"syscall"
	"unsafe"

	menus "github.com/choism4/gouri/internal/port/muda/platform_impl/windows"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// System is Windows. The calls that menus need too are those of the menus.
var System Sys = system{menus.System}

type system struct{ menus.Sys }

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")

	procGetCurrentThreadId     = kernel32.NewProc("GetCurrentThreadId")
	procShellNotifyIconGetRect = shell32.NewProc("Shell_NotifyIconGetRect")
	procShellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")

	procChangeWindowMessageFilterEx = user32.NewProc("ChangeWindowMessageFilterEx")
	procCreateWindowExW             = user32.NewProc("CreateWindowExW")
	procDefWindowProcW              = user32.NewProc("DefWindowProcW")
	procDestroyWindow               = user32.NewProc("DestroyWindow")
	procGetWindowLongPtrW           = user32.NewProc(longPtr("GetWindowLong"))
	procGetWindowThreadProcessId    = user32.NewProc("GetWindowThreadProcessId")
	procKillTimer                   = user32.NewProc("KillTimer")
	procRegisterClassW              = user32.NewProc("RegisterClassW")
	procRegisterWindowMessageA      = user32.NewProc("RegisterWindowMessageA")
	procSendNotifyMessageW          = user32.NewProc("SendNotifyMessageW")
	procSetTimer                    = user32.NewProc("SetTimer")
	procSetWindowLongPtrW           = user32.NewProc(longPtr("SetWindowLong"))
)

func longPtr(name string) string {
	if bits.UintSize == 64 {
		return name + "PtrW"
	}
	return name + "W"
}

// The native callbacks. Windows never gets another one.
var nativeTrayProc, nativeTrayTimerProc uintptr

func init() {
	nativeTrayProc = syscall.NewCallback(func(hwnd, msg, wparam, lparam uintptr) (result uintptr) {
		defer func() {
			if reason := recover(); reason != nil {
				slog.Error("tray-icon: panic while the window handled a message", "message", msg, "panic", reason)
				result = System.DefWindowProcW(hwnd, uint32(msg), wparam, lparam)
			}
		}()
		return trayProc(System, hwnd, uint32(msg), wparam, lparam)
	})
	nativeTrayTimerProc = syscall.NewCallback(func(hwnd, msg, id, time uintptr) uintptr {
		defer func() {
			if reason := recover(); reason != nil {
				slog.Error("tray-icon: panic in the timer", "panic", reason)
			}
		}()
		trayTimerProc(System, hwnd, uint32(msg), id, uint32(time))
		return 0
	})
}

// call keeps what the arguments point to alive and in place, if they are converted in the argument list.
//
//go:uintptrescapes
func call(proc *syscall.LazyProc, args ...uintptr) uintptr {
	result, _, _ := proc.Call(args...)
	return result
}

func (system) GetCurrentThreadId() uint32 { return uint32(call(procGetCurrentThreadId)) }

func (system) GetWindowThreadProcessId(hwnd HWND) uint32 {
	return uint32(call(procGetWindowThreadProcessId, hwnd, 0))
}

type wndClassW struct {
	style                              uint32
	wndProc                            uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
}

func (system) RegisterClassW(className []uint16, instance HINSTANCE) bool {
	class := wndClassW{wndProc: nativeTrayProc, className: &className[0], instance: instance}
	return uint16(call(procRegisterClassW, uintptr(unsafe.Pointer(&class)))) != 0
}

func (system) CreateWindowExW(exStyle uint32, className []uint16, style uint32, x, y, width, height int32, instance HINSTANCE) (HWND, trayicon.OsError) {
	hwnd, _, err := procCreateWindowExW.Call(uintptr(exStyle), uintptr(unsafe.Pointer(&className[0])), 0, uintptr(style),
		uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0, 0, instance, 0)
	return hwnd, menus.LastOsError(hwnd, err)
}

func (system) DestroyWindow(hwnd HWND) bool { return call(procDestroyWindow, hwnd) != 0 }

func (system) DefWindowProcW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	return call(procDefWindowProcW, hwnd, uintptr(msg), wparam, lparam)
}

func (system) GetWindowLongPtrW(hwnd HWND, index int32) uintptr {
	return call(procGetWindowLongPtrW, hwnd, uintptr(index))
}

func (system) SetWindowLongPtrW(hwnd HWND, index int32, value uintptr) uintptr {
	return call(procSetWindowLongPtrW, hwnd, uintptr(index), value)
}

func (system) RegisterWindowMessageA(name string) uint32 {
	text := append([]byte(name), 0)
	return uint32(call(procRegisterWindowMessageA, uintptr(unsafe.Pointer(&text[0]))))
}

func (system) ChangeWindowMessageFilterEx(hwnd HWND, msg, action uint32) bool {
	return call(procChangeWindowMessageFilterEx, hwnd, uintptr(msg), uintptr(action), 0) != 0
}

func (system) SendNotifyMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) bool {
	return call(procSendNotifyMessageW, hwnd, uintptr(msg), wparam, lparam) != 0
}

func (system) SetTimer(hwnd HWND, id uintptr, milliseconds uint32) uintptr {
	return call(procSetTimer, hwnd, id, uintptr(milliseconds), nativeTrayTimerProc)
}

func (system) KillTimer(hwnd HWND, id uintptr) bool { return call(procKillTimer, hwnd, id) != 0 }

func (system) Shell_NotifyIconW(message uint32, data *NOTIFYICONDATAW) (bool, trayicon.OsError) {
	result, _, err := procShellNotifyIconW.Call(uintptr(message), uintptr(unsafe.Pointer(data)))
	return int32(result) != 0, menus.LastOsError(uintptr(uint32(result)), err)
}

func (system) Shell_NotifyIconGetRect(identifier *NOTIFYICONIDENTIFIER, rect *RECT) HRESULT {
	return HRESULT(call(procShellNotifyIconGetRect, uintptr(unsafe.Pointer(identifier)), uintptr(unsafe.Pointer(rect))))
}
