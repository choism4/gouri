// Copyright 2019-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from window-vibrancy 0.8.1, src/windows.rs: the system calls behind WindowsVibrancySys. No
// decision is made here.

package windowvibrancy

import (
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/win32"
)

var (
	procDwmEnableBlurBehindWindow     = win32.DwmapiDLL.NewProc("DwmEnableBlurBehindWindow")
	procSetWindowCompositionAttribute = win32.User32DLL.NewProc("SetWindowCompositionAttribute")
	procRtlGetVersion                 = syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetVersion")
)

type windows struct{}

// NativeWindows returns the real system. Nothing is loaded before its first use.
func NativeWindows() WindowsVibrancySys { return windows{} }

// osVersionInfo is OSVERSIONINFOW.
type osVersionInfo struct {
	size, major, minor, build, platform uint32
	servicePack                         [128]uint16
}

func (windows) OSVersion() WindowsVersion {
	v := osVersionInfo{size: uint32(unsafe.Sizeof(osVersionInfo{}))}
	_, _, _ = procRtlGetVersion.Call(uintptr(unsafe.Pointer(&v)))
	return WindowsVersion{Major: v.major, Minor: v.minor, Build: v.build}
}

type dwmBlurBehind struct {
	flags                 uint32
	enable                int32
	region                uintptr
	transitionOnMaximized int32
}

func (windows) DwmEnableBlurBehindWindow(hwnd uintptr, enable bool) {
	bb := dwmBlurBehind{flags: DwmBBEnable}
	if enable {
		bb.enable = 1
	}
	if procDwmEnableBlurBehindWindow.Find() == nil {
		_, _, _ = procDwmEnableBlurBehindWindow.Call(hwnd, uintptr(unsafe.Pointer(&bb)))
	}
}

func (windows) DwmSetWindowAttributeU32(hwnd uintptr, attr, value uint32) uint32 {
	if win32.ProcDwmSetWindowAttribute.Find() != nil {
		return 0x80004001 // E_NOTIMPL; upstream does not start without it
	}
	result, _, _ := win32.ProcDwmSetWindowAttribute.Call(hwnd, uintptr(attr), uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value))
	return uint32(result)
}

type windowCompositionAttribData struct {
	attrib uint32
	data   unsafe.Pointer
	size   uintptr
}

// SetWindowCompositionAttribute does nothing if the system does not have the function, as upstream.
func (windows) SetWindowCompositionAttribute(hwnd uintptr, attrib uint32, policy AccentPolicy) {
	if procSetWindowCompositionAttribute.Find() != nil {
		return
	}
	data := windowCompositionAttribData{attrib, unsafe.Pointer(&policy), unsafe.Sizeof(policy)}
	_, _, _ = procSetWindowCompositionAttribute.Call(hwnd, uintptr(unsafe.Pointer(&data)))
}
