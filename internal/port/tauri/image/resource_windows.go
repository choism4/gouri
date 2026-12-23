//go:build windows

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package image

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

func init() { iconSys = nativeWinIconSys{} }

var (
	iconUser32   = syscall.NewLazyDLL("user32.dll")
	iconGdi32    = syscall.NewLazyDLL("gdi32.dll")
	iconKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procIconGetSystemMetrics   = iconUser32.NewProc("GetSystemMetrics")
	procIconLoadImageW         = iconUser32.NewProc("LoadImageW")
	procIconDestroyIcon        = iconUser32.NewProc("DestroyIcon")
	procIconGetIconInfo        = iconUser32.NewProc("GetIconInfo")
	procIconCreateCompatibleDC = iconGdi32.NewProc("CreateCompatibleDC")
	procIconGetDIBits          = iconGdi32.NewProc("GetDIBits")
	procIconDeleteDC           = iconGdi32.NewProc("DeleteDC")
	procIconDeleteObject       = iconGdi32.NewProc("DeleteObject")
	procIconGetModuleHandleW   = iconKernel32.NewProc("GetModuleHandleW")
)

type nativeWinIconSys struct{}

func (nativeWinIconSys) GetSystemMetrics(index int32) int32 {
	r, _, _ := procIconGetSystemMetrics.Call(uintptr(uint32(index)))
	return int32(r)
}

func (nativeWinIconSys) GetModuleHandle() (uintptr, error) {
	r, _, lastErr := procIconGetModuleHandleW.Call(0)
	if r == 0 {
		if lastErr != nil && lastErr != syscall.Errno(0) {
			return 0, lastErr
		}
		return 0, fmt.Errorf("GetModuleHandleW returned null")
	}
	return r, nil
}

func (nativeWinIconSys) LoadImageIcon(module uintptr, resource IconResource, width, height int32, flags uint32) (uintptr, error) {
	var r uintptr
	var lastErr error
	if resource.isName {
		wide := encodeResourceName(resource.name)
		// Convert &wide[0] directly inside the Call argument list.
		r, _, lastErr = procIconLoadImageW.Call(
			module,
			uintptr(unsafe.Pointer(&wide[0])),
			uintptr(winImageIcon),
			uintptr(uint32(width)),
			uintptr(uint32(height)),
			uintptr(flags),
		)
		runtime.KeepAlive(wide)
	} else {
		r, _, lastErr = procIconLoadImageW.Call(
			module,
			uintptr(resource.id),
			uintptr(winImageIcon),
			uintptr(uint32(width)),
			uintptr(uint32(height)),
			uintptr(flags),
		)
	}
	if r == 0 {
		if lastErr != nil && lastErr != syscall.Errno(0) {
			return 0, lastErr
		}
		return 0, fmt.Errorf("LoadImageW returned null")
	}
	return r, nil
}

func (nativeWinIconSys) DestroyIcon(hicon uintptr) {
	_, _, _ = procIconDestroyIcon.Call(hicon)
}

func (nativeWinIconSys) GetIconInfo(hicon uintptr) (winIconInfo, error) {
	// ICONINFO layout on amd64/arm64 (32 bytes): fIcon(4), xHotspot(4), yHotspot(4), pad(4), hbmMask(8), hbmColor(8).
	var buf [32]byte
	r, _, lastErr := procIconGetIconInfo.Call(hicon, uintptr(unsafe.Pointer(&buf[0])))
	if int32(r) == 0 {
		if lastErr != nil && lastErr != syscall.Errno(0) {
			return winIconInfo{}, lastErr
		}
		return winIconInfo{}, fmt.Errorf("GetIconInfo failed")
	}
	return winIconInfo{
		hbmMask:  uintptr(binary.LittleEndian.Uint64(buf[16:24])),
		hbmColor: uintptr(binary.LittleEndian.Uint64(buf[24:32])),
	}, nil
}

func (nativeWinIconSys) CreateCompatibleDC() uintptr {
	r, _, _ := procIconCreateCompatibleDC.Call(0)
	return r
}

func (nativeWinIconSys) GetDIBits(hdc, hbm uintptr, lines uint32, dst []byte, width, height int32) (uint32, error) {
	// BITMAPINFOHEADER (40 bytes) + 1 RGBQUAD (4 bytes) = 44 bytes.
	var bmi [44]byte
	binary.LittleEndian.PutUint32(bmi[0:4], 40)
	binary.LittleEndian.PutUint32(bmi[4:8], uint32(width))
	binary.LittleEndian.PutUint32(bmi[8:12], uint32(height))
	binary.LittleEndian.PutUint16(bmi[12:14], 1)
	binary.LittleEndian.PutUint16(bmi[14:16], uint16(bytesPerPixel*8))
	binary.LittleEndian.PutUint32(bmi[16:20], winBIRGB)
	var dstPtr uintptr
	if len(dst) > 0 {
		dstPtr = uintptr(unsafe.Pointer(&dst[0]))
	}
	r, _, lastErr := procIconGetDIBits.Call(
		hdc,
		hbm,
		0,
		uintptr(lines),
		dstPtr,
		uintptr(unsafe.Pointer(&bmi[0])),
		uintptr(winDIBRGBColors),
	)
	runtime.KeepAlive(dst)
	if errno, ok := lastErr.(syscall.Errno); ok && errno == 0 {
		lastErr = nil
	}
	return uint32(r), lastErr
}

func (nativeWinIconSys) DeleteDC(hdc uintptr) {
	_, _, _ = procIconDeleteDC.Call(hdc)
}

func (nativeWinIconSys) DeleteObject(obj uintptr) {
	_, _, _ = procIconDeleteObject.Call(obj)
}
