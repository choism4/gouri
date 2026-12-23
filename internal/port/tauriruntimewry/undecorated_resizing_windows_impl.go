// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not a translation: the calls of the windows crate that undecorated_resizing.go uses.

//go:build windows

package tauriruntimewry

import (
	"log/slog"
	"sync"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/win32"
)

var (
	comctl32 = syscall.NewLazyDLL("comctl32.dll")

	procSetWindowSubclass = comctl32.NewProc("SetWindowSubclass")
	procDefSubclassProc   = comctl32.NewProc("DefSubclassProc")
	procCreateRectRgn     = win32.Gdi32DLL.NewProc("CreateRectRgn")
	procCombineRgn        = win32.Gdi32DLL.NewProc("CombineRgn")
	procSetWindowRgn      = win32.User32DLL.NewProc("SetWindowRgn")
	procGetParent         = win32.User32DLL.NewProc("GetParent")
)

// Every procedure below exists on all supported systems, so Call cannot panic for a missing
// one. The two procedures are never freed; there is one of each for the process.
var (
	dragResizeCallback = sync.OnceValue(func() uintptr {
		return syscall.NewCallback(func(hwnd, msg, wparam, lparam uintptr) (result uintptr) {
			defer recoverResize("drag window")
			return DragResizeWindowProc(NativeResizeSys{}, hwnd, uint32(msg), wparam, lparam)
		})
	})
	subclassParentCallback = sync.OnceValue(func() uintptr {
		return syscall.NewCallback(func(hwnd, msg, wparam, lparam, _, data uintptr) (result uintptr) {
			defer recoverResize("parent window")
			return SubclassParent(NativeResizeSys{}, hwnd, uint32(msg), wparam, lparam, data)
		})
	})
)

// recoverResize keeps a panic out of the frames of the system. It is no help against a
// fault in there, so nothing above relies on it.
func recoverResize(where string) {
	if r := recover(); r != nil {
		slog.Error("tauri-runtime-wry: panic in the procedure of the "+where, "panic", r)
	}
}

// NativeResizeSys is the real system.
type NativeResizeSys struct{}

type resizeWndClassEx struct {
	size, style                        uint32
	wndProc                            uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	iconSm                             uintptr
}

// resizeCreateStruct is the beginning of CREATESTRUCTW.
type resizeCreateStruct struct{ createParams uintptr }

type resizeWindowPlacement struct {
	length, flags, showCmd uint32
	minPosition            [2]int32
	maxPosition            [2]int32
	normalPosition         ResizeRect
}

func signed(v int32) uintptr { return uintptr(int(v)) }

func (NativeResizeSys) FindWindowEx(parent uintptr, class, name string) uintptr {
	r, _, _ := win32.ProcFindWindowExW.Call(parent, 0,
		uintptr(unsafe.Pointer(win32.UTF16Ptr(class))), uintptr(unsafe.Pointer(win32.UTF16Ptr(name))))
	return r
}

func (NativeResizeSys) GetModuleHandle() uintptr {
	r, _, _ := win32.ProcGetModuleHandleW.Call(0)
	return r
}

func (NativeResizeSys) RegisterDragClass(instance uintptr, class string) {
	c := resizeWndClassEx{wndProc: dragResizeCallback(), instance: instance, className: win32.UTF16Ptr(class)}
	c.size = uint32(unsafe.Sizeof(c))
	_, _, _ = win32.ProcRegisterClassExW.Call(uintptr(unsafe.Pointer(&c)))
}

func (NativeResizeSys) GetClientRect(hwnd uintptr) (ResizeRect, bool) {
	var rect ResizeRect
	r, _, _ := win32.ProcGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	return rect, r != 0
}

func (NativeResizeSys) GetWindowRect(hwnd uintptr) (ResizeRect, bool) {
	var rect ResizeRect
	r, _, _ := win32.ProcGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	return rect, r != 0
}

func (NativeResizeSys) CreateWindowEx(class, name string, style uint32, width, height int32, parent, instance, param uintptr) uintptr {
	r, _, _ := win32.ProcCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(win32.UTF16Ptr(class))), uintptr(unsafe.Pointer(win32.UTF16Ptr(name))),
		uintptr(style), 0, 0, signed(width), signed(height), parent, 0, instance, param)
	return r
}

func (NativeResizeSys) CreateParams(lparam uintptr) uintptr {
	return (*resizeCreateStruct)(win32.PtrFromUintptr(lparam)).createParams
}

func (NativeResizeSys) DestroyWindow(hwnd uintptr) { _, _, _ = win32.ProcDestroyWindow.Call(hwnd) }

func (NativeResizeSys) SetWindowPos(hwnd uintptr, width, height int32, flags uint32) {
	_, _, _ = win32.ProcSetWindowPos.Call(hwnd, 0, 0, 0, signed(width), signed(height), uintptr(flags))
}

func (NativeResizeSys) SetParentSubclass(parent, id, data uintptr) bool {
	r, _, _ := procSetWindowSubclass.Call(parent, subclassParentCallback(), id, data)
	return uint32(r) != 0
}

func (NativeResizeSys) DefSubclassProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := procDefSubclassProc.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

func (NativeResizeSys) DefWindowProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := win32.ProcDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

func (NativeResizeSys) SetUserData(hwnd, data uintptr) {
	const gwlpUserData = -21
	_, _, _ = win32.ProcSetWindowLongPtrW.Call(hwnd, signed(gwlpUserData), data)
}

func (NativeResizeSys) UserData(hwnd uintptr) uintptr {
	const gwlpUserData = -21
	r, _, _ := win32.ProcGetWindowLongPtrW.Call(hwnd, signed(gwlpUserData))
	return r
}

func (NativeResizeSys) WindowStyle(hwnd uintptr) uint32 {
	const gwlStyle = -16
	r, _, _ := win32.ProcGetWindowLongPtrW.Call(hwnd, signed(gwlStyle))
	return uint32(r)
}

func (NativeResizeSys) GetParent(hwnd uintptr) uintptr {
	r, _, _ := procGetParent.Call(hwnd)
	return r
}

func (NativeResizeSys) ShowCmd(hwnd uintptr) (uint32, bool) {
	var p resizeWindowPlacement
	p.length = uint32(unsafe.Sizeof(p))
	r, _, _ := win32.ProcGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	return p.showCmd, r != 0
}

func (NativeResizeSys) PostMessage(hwnd uintptr, msg uint32, wparam, lparam uintptr) {
	_, _, _ = win32.ProcPostMessageW.Call(hwnd, uintptr(msg), wparam, lparam)
}

func (NativeResizeSys) SendMessage(hwnd uintptr, msg uint32, wparam, lparam uintptr) {
	_, _, _ = win32.ProcSendMessageW.Call(hwnd, uintptr(msg), wparam, lparam)
}

func (NativeResizeSys) CreateRectRgn(x1, y1, x2, y2 int32) uintptr {
	r, _, _ := procCreateRectRgn.Call(signed(x1), signed(y1), signed(x2), signed(y2))
	return r
}

func (NativeResizeSys) CombineRgnDiff(a, b uintptr) {
	const rgnDiff = 4
	_, _, _ = procCombineRgn.Call(a, a, b, rgnDiff)
}

func (NativeResizeSys) SetWindowRgn(hwnd, rgn uintptr) bool {
	r, _, _ := procSetWindowRgn.Call(hwnd, rgn, 1)
	return int32(r) != 0
}

func (NativeResizeSys) DeleteObject(object uintptr) { _, _, _ = win32.ProcDeleteObject.Call(object) }

// WindowDPI is hwnd_dpi for Windows 10 1607 and later, the first systems Go runs on. The
// full function is UtilResolver.HwndDPI in util.go, which can replace this one once UtilSys has
// an implementation for Windows.
func (NativeResizeSys) WindowDPI(hwnd uintptr) uint32 {
	r, _, _ := win32.ProcGetDpiForWindow.Call(hwnd)
	if uint32(r) == 0 {
		return 96 // 0 is returned if hwnd is invalid
	}
	return uint32(r)
}

// SystemMetricsForDPI is get_system_metrics_for_dpi, with the same limit as WindowDPI.
func (NativeResizeSys) SystemMetricsForDPI(index int32, dpi uint32) int32 {
	r, _, _ := win32.ProcGetSystemMetricsForDpi.Call(signed(index), uintptr(dpi))
	return int32(r)
}
