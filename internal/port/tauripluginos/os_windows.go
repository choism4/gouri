// SPDX-License-Identifier: MIT
//
// Translated from os_info 3.15.0, src/windows/winapi.rs, sys-locale 0.3.2, src/windows.rs, and gethostname 1.1.0,
// src/lib.rs.

package tauripluginos

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	kernel32                        = syscall.NewLazyDLL("kernel32.dll")
	procGetUserPreferredUILanguages = kernel32.NewProc("GetUserPreferredUILanguages")
	procGetComputerNameExW          = kernel32.NewProc("GetComputerNameExW")
	procRtlGetVersion               = syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetVersion")
)

func version() string {
	var info struct { // OSVERSIONINFOEXW
		size, major, minor, build, platform uint32
		servicePack                         [128]uint16
		packMajor, packMinor, suite         uint16
		product, reserved                   byte
	}
	info.size = uint32(unsafe.Sizeof(info))
	if status, _, _ := procRtlGetVersion.Call(uintptr(unsafe.Pointer(&info))); status != 0 {
		return "Unknown"
	}
	return fmt.Sprintf("%d.%d.%d", info.major, info.minor, info.build)
}

func locale() *string {
	const languageName = 8 // MUI_LANGUAGE_NAME
	var count, size uint32
	call := func(buffer *uint16) bool {
		ok, _, _ := procGetUserPreferredUILanguages.Call(languageName, uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(buffer)), uintptr(unsafe.Pointer(&size)))
		return ok != 0
	}
	if !call(nil) || size == 0 {
		return nil
	}
	buffer := make([]uint16, size)
	if !call(&buffer[0]) {
		return nil
	}
	if first := syscall.UTF16ToString(buffer); first != "" { // the list has a NUL after each name
		return &first
	}
	return nil
}

func hostname() string {
	const physicalDNSHostname = 5 // ComputerNamePhysicalDnsHostname
	var size uint32
	_, _, _ = procGetComputerNameExW.Call(physicalDNSHostname, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return ""
	}
	buffer := make([]uint16, size)
	if ok, _, _ := procGetComputerNameExW.Call(physicalDNSHostname, uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&size))); ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buffer)
}
