// SPDX-License-Identifier: Apache-2.0 OR MIT
package windows

import (
	"runtime"
	"syscall"
	"unsafe"

	syswin "github.com/choism4/gouri/internal/port/sys/win32"
)

type shellList struct{ ptr unsafe.Pointer }

func NativeTaskbar() Taskbar {
	return Taskbar{func() (taskbarList, error) {
		const clsctxServer = 0x15
		clsid := syswin.CLSIDTaskbarList
		iid := syswin.MustParseGUID("{C43DC798-95D1-4BEA-9030-BB99E2983A1A}")
		var p unsafe.Pointer
		hr, _, _ := syswin.ProcCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsid)), 0, clsctxServer, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&p)))
		if int32(hr) < 0 || p == nil {
			return nil, syscall.Errno(uint32(hr))
		}
		return shellList{p}, nil
	}}
}
func (s shellList) release() { syswin.ComRelease(s.ptr) }
func (s shellList) method(slot uintptr) uintptr {
	return *(*uintptr)(unsafe.Add(*(*unsafe.Pointer)(s.ptr), slot*unsafe.Sizeof(slot)))
}
func (s shellList) hrInit() error {
	hr, _, _ := syswin.ComSyscall(s.method(3), uintptr(s.ptr))
	if int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	return nil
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

// nativeSetSkipTaskbar mirrors tao 0.37.3 src/platform_impl/windows/window.rs:1555-1564.
// It locks the OS thread for the COM call, balances CoInitializeSTA/CoUninitialize
// (defers unwind so Release always runs while COM is still initialized on the thread),
// calls ITaskbarList::HrInit, then DeleteTab (skip=true) or AddTab (skip=false).
func nativeSetSkipTaskbar(hwnd HWND, skip bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initialized, err := syswin.CoInitializeSTA()
	if err != nil {
		return err
	}
	if initialized {
		defer syswin.CoUninitialize()
	}
	list, err := NativeTaskbar().open()
	if err != nil {
		return err
	}
	defer list.release()
	if err := list.hrInit(); err != nil {
		return err
	}
	if skip {
		return list.deleteTab(hwnd)
	}
	return list.addTab(hwnd)
}
