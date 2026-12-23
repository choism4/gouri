// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/util.rs.
//
// Ownership contract:
//   - HMODULE returned by LoadLibraryW is cached process-wide (matching LazyLock
//     in upstream) and never freed.
//   - HMONITOR returned by MonitorFromWindow is borrowed and must not be freed.
//   - HDC returned by GetDC is acquired by HwndDPI and always released via
//     defer ReleaseDC(hwnd, hdc) right after GetDeviceCaps.

package tauriruntimewry

import (
	"unicode/utf16"
)

const (
	// UserDefaultScreenDPI mirrors USER_DEFAULT_SCREEN_DPI (96).
	UserDefaultScreenDPI uint32 = 96
	// MonitorDefaultToNearest mirrors MONITOR_DEFAULTTONEAREST (2).
	MonitorDefaultToNearest uint32 = 2
	// MDTEffectiveDPI mirrors MDT_EFFECTIVE_DPI (0).
	MDTEffectiveDPI uint32 = 0
	// LogPixelsX mirrors LOGPIXELSX (88).
	LogPixelsX int32 = 88
)

// EncodeWide mirrors util::encode_wide (UTF-16 with trailing NUL).
func EncodeWide(s string) []uint16 {
	return utf16.Encode([]rune(s + "\x00"))
}

// UtilSys abstracts the Win32 calls used by src/util.rs so tests run headlessly
// on every OS and verify exact call ordering.
type UtilSys interface {
	// LoadLibraryW loads a DLL and returns its module handle (0 on failure).
	LoadLibraryW(library string) uintptr
	// GetProcAddress resolves an exported symbol from module (0 on failure).
	GetProcAddress(module uintptr, name string) uintptr
	// CallGetDpiForWindow invokes user32!GetDpiForWindow.
	CallGetDpiForWindow(hwnd uintptr) uint32
	// CallGetDpiForMonitor invokes shcore!GetDpiForMonitor. Returns (dpiX, ok).
	CallGetDpiForMonitor(hMonitor uintptr, dpiType uint32) (uint32, bool)
	// CallGetSystemMetricsForDpi invokes user32!GetSystemMetricsForDpi.
	CallGetSystemMetricsForDpi(nIndex int32, dpi uint32) int32
	// MonitorFromWindow invokes user32!MonitorFromWindow.
	MonitorFromWindow(hwnd uintptr, flags uint32) uintptr
	// IsProcessDPIAware invokes user32!IsProcessDPIAware.
	IsProcessDPIAware() bool
	// GetDC invokes user32!GetDC (returns 0 on failure).
	GetDC(hwnd uintptr) uintptr
	// GetDeviceCaps invokes gdi32!GetDeviceCaps.
	GetDeviceCaps(hdc uintptr, index int32) int32
	// ReleaseDC invokes user32!ReleaseDC.
	ReleaseDC(hwnd, hdc uintptr) int32
	// GetSystemMetrics invokes user32!GetSystemMetrics.
	GetSystemMetrics(nIndex int32) int32
}

// GetFunctionImpl mirrors util::get_function_impl.
// library is loaded via LoadLibraryW; name must end with '\0'.
func GetFunctionImpl(sys UtilSys, library, function string) uintptr {
	if len(function) == 0 || function[len(function)-1] != 0 {
		return 0
	}
	module := sys.LoadLibraryW(library)
	if module == 0 {
		return 0
	}
	return sys.GetProcAddress(module, function[:len(function)-1])
}

// HwndDPI mirrors util::hwnd_dpi (src/util.rs:69-109).
// Fallback chain:
//  1. user32!GetDpiForWindow (Windows 10 1607+); 0 -> 96
//  2. shcore!GetDpiForMonitor (Windows 8.1+); invalid monitor / error -> 96
//  3. IsProcessDPIAware() -> GetDC / GetDeviceCaps(LOGPIXELSX) / ReleaseDC;
//     unaware or invalid HDC -> 96.
func HwndDPI(sys UtilSys, hwnd uintptr) uint32 {
	if GetFunctionImpl(sys, "user32.dll", "GetDpiForWindow\x00") != 0 {
		dpi := sys.CallGetDpiForWindow(hwnd)
		if dpi == 0 {
			return UserDefaultScreenDPI
		}
		return dpi
	}
	if GetFunctionImpl(sys, "shcore.dll", "GetDpiForMonitor\x00") != 0 {
		monitor := sys.MonitorFromWindow(hwnd, MonitorDefaultToNearest)
		if monitor == 0 {
			return UserDefaultScreenDPI
		}
		if dpiX, ok := sys.CallGetDpiForMonitor(monitor, MDTEffectiveDPI); ok {
			return dpiX
		}
		return UserDefaultScreenDPI
	}
	if sys.IsProcessDPIAware() {
		hdc := sys.GetDC(hwnd)
		if hdc == 0 {
			return UserDefaultScreenDPI
		}
		defer sys.ReleaseDC(hwnd, hdc)
		return uint32(sys.GetDeviceCaps(hdc, LogPixelsX))
	}
	return UserDefaultScreenDPI
}

// GetSystemMetricsForDPI mirrors util::get_system_metrics_for_dpi (src/util.rs:112-121).
func GetSystemMetricsForDPI(sys UtilSys, nIndex int32, dpi uint32) int32 {
	if GetFunctionImpl(sys, "user32.dll", "GetSystemMetricsForDpi\x00") != 0 {
		return sys.CallGetSystemMetricsForDpi(nIndex, dpi)
	}
	return sys.GetSystemMetrics(nIndex)
}
