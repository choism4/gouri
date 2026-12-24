// SPDX-License-Identifier: Apache-2.0 OR MIT
//go:build windows

package windows

import (
	"errors"
	"syscall"
	"unsafe"

	syswin "github.com/choism4/gouri/internal/port/sys/win32"
)

// iidTaskbarList is IID_ITaskbarList ({56FDF342-FD6D-11D0-958A-006097C9A090}),
// matching tao 0.37.3 src/platform_impl/windows/window.rs:1557.
var iidTaskbarList = syswin.MustParseGUID("{56FDF342-FD6D-11D0-958A-006097C9A090}")

// iidTaskbarList4 is IID_ITaskbarList4 ({C43DC798-95D1-4BEA-9030-BB99E2983A1A}),
// needed for SetProgressBar and SetOverlayIcon (slots 9, 10, 18).
var iidTaskbarList4 = syswin.MustParseGUID("{C43DC798-95D1-4BEA-9030-BB99E2983A1A}")

type shellList struct{ ptr unsafe.Pointer }

func coCreateTaskbarList(
	iid syswin.GUID,
	create func(clsid, iid *syswin.GUID, out *unsafe.Pointer) uintptr,
	release func(unsafe.Pointer),
) (taskbarList, error) {
	clsid := syswin.CLSIDTaskbarList
	var p unsafe.Pointer
	hr := create(&clsid, &iid, &p)
	if int32(hr) < 0 {
		if p != nil && release != nil {
			release(p)
		}
		return nil, syscall.Errno(uint32(hr))
	}
	if p == nil {
		return nil, errors.New("CoCreateInstance succeeded but returned a nil ITaskbarList")
	}
	return shellList{p}, nil
}

func nativeCoCreateTaskbar(clsid, iid *syswin.GUID, out *unsafe.Pointer) uintptr {
	const clsctxServer = 0x15
	hr, _, _ := syswin.ProcCoCreateInstance.Call(
		uintptr(unsafe.Pointer(clsid)),
		0,
		clsctxServer,
		uintptr(unsafe.Pointer(iid)),
		uintptr(unsafe.Pointer(out)),
	)
	return hr
}

func nativeComRelease(p unsafe.Pointer) { syswin.ComRelease(p) }

func NativeTaskbar() Taskbar {
	return Taskbar{
		open: func() (taskbarList, error) {
			return coCreateTaskbarList(iidTaskbarList4, nativeCoCreateTaskbar, nativeComRelease)
		},
	}
}

// defaultSkipTaskbar matches tao 0.37.3 src/platform_impl/windows/window.rs:1555-1564:
// it asks for ITaskbarList (CLSCTX_SERVER) per call on a locked OS thread.
// Unlike tao's thread_local! COM_INITIALIZED guard (window.rs:1464-1488), Go calls
// CoInitializeSTA and balances a successful init with CoUninitialize on return
// (after releasing ITaskbarList and before UnlockOSThread) so worker threads never
// leak STA init counts.
func defaultSkipTaskbar() Taskbar {
	return Taskbar{
		initCOM:   syswin.CoInitializeSTA,
		uninitCOM: syswin.CoUninitialize,
		open: func() (taskbarList, error) {
			return coCreateTaskbarList(iidTaskbarList, nativeCoCreateTaskbar, nativeComRelease)
		},
	}
}

func (s shellList) release() { syswin.ComRelease(s.ptr) }
func (s shellList) method(slot uintptr) uintptr {
	return *(*uintptr)(unsafe.Add(*(*unsafe.Pointer)(s.ptr), slot*unsafe.Sizeof(slot)))
}
func (s shellList) addTab(h HWND) error {
	hr, _, _ := syswin.ComSyscall(s.method(4), uintptr(s.ptr), h)
	if int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	return nil
}
func (s shellList) deleteTab(h HWND) error {
	hr, _, _ := syswin.ComSyscall(s.method(5), uintptr(s.ptr), h)
	if int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	return nil
}
func (s shellList) state(h HWND, v uint32) {
	syswin.ComSyscall(s.method(10), uintptr(s.ptr), h, uintptr(v))
}
func (s shellList) value(h HWND, v, total uint64) {
	if unsafe.Sizeof(h) == 4 {
		syswin.ComSyscall(s.method(9), uintptr(s.ptr), h, uintptr(v), uintptr(v>>32), uintptr(total), uintptr(total>>32))
	} else {
		syswin.ComSyscall(s.method(9), uintptr(s.ptr), h, uintptr(v), uintptr(total))
	}
}
func (s shellList) overlay(h HWND, i HICON) { syswin.ComSyscall(s.method(18), uintptr(s.ptr), h, i, 0) }
