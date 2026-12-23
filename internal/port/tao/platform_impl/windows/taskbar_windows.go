// SPDX-License-Identifier: Apache-2.0 OR MIT
package windows

import (
	syswin "github.com/choism4/gouri/internal/port/sys/win32"
	"syscall"
	"unsafe"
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
