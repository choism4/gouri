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
	"sync"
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

type resolvedSym struct {
	once sync.Once
	addr uintptr
}

// UtilResolver mirrors the three LazyLock statics in src/util.rs
// (GET_DPI_FOR_WINDOW, GET_DPI_FOR_MONITOR, GET_SYSTEM_METRICS_FOR_DPI),
// resolving each (library, function) pair at most once including misses (0).
type UtilResolver struct {
	sys UtilSys
	mu  sync.Mutex
	// Cached LazyLock-equivalent slots keyed by library+"\x00"+function.
	syms map[string]*resolvedSym
}

// NewUtilResolver constructs a caching resolver over sys.
func NewUtilResolver(sys UtilSys) *UtilResolver {
	return &UtilResolver{
		sys:  sys,
		syms: make(map[string]*resolvedSym),
	}
}

func (r *UtilResolver) getFunction(library, function string) uintptr {
	if r == nil || r.sys == nil {
		return 0
	}
	key := library + "\x00" + function
	r.mu.Lock()
	slot, ok := r.syms[key]
	if !ok {
		slot = &resolvedSym{}
		r.syms[key] = slot
	}
	r.mu.Unlock()
	slot.once.Do(func() {
		slot.addr = GetFunctionImpl(r.sys, library, function)
	})
	return slot.addr
}

// GetDpiForWindowFunc mirrors static GET_DPI_FOR_WINDOW (cached once, including 0).
func (r *UtilResolver) GetDpiForWindowFunc() uintptr {
	return r.getFunction("user32.dll", "GetDpiForWindow\x00")
}

// GetDpiForMonitorFunc mirrors static GET_DPI_FOR_MONITOR (cached once, including 0).
func (r *UtilResolver) GetDpiForMonitorFunc() uintptr {
	return r.getFunction("shcore.dll", "GetDpiForMonitor\x00")
}

// GetSystemMetricsForDPIFunc mirrors static GET_SYSTEM_METRICS_FOR_DPI (cached once, including 0).
func (r *UtilResolver) GetSystemMetricsForDPIFunc() uintptr {
	return r.getFunction("user32.dll", "GetSystemMetricsForDpi\x00")
}

// HwndDPI mirrors util::hwnd_dpi (src/util.rs:69-109) with cached symbol resolution.
func (r *UtilResolver) HwndDPI(hwnd uintptr) uint32 {
	if r.GetDpiForWindowFunc() != 0 {
		dpi := r.sys.CallGetDpiForWindow(hwnd)
		if dpi == 0 {
			return UserDefaultScreenDPI
		}
		return dpi
	}
	if r.GetDpiForMonitorFunc() != 0 {
		monitor := r.sys.MonitorFromWindow(hwnd, MonitorDefaultToNearest)
		if monitor == 0 {
			return UserDefaultScreenDPI
		}
		if dpiX, ok := r.sys.CallGetDpiForMonitor(monitor, MDTEffectiveDPI); ok {
			return dpiX
		}
		return UserDefaultScreenDPI
	}
	if r.sys.IsProcessDPIAware() {
		hdc := r.sys.GetDC(hwnd)
		if hdc == 0 {
			return UserDefaultScreenDPI
		}
		defer r.sys.ReleaseDC(hwnd, hdc)
		return uint32(r.sys.GetDeviceCaps(hdc, LogPixelsX))
	}
	return UserDefaultScreenDPI
}

// GetSystemMetricsForDPI mirrors util::get_system_metrics_for_dpi with cached symbol resolution.
func (r *UtilResolver) GetSystemMetricsForDPI(nIndex int32, dpi uint32) int32 {
	if r.GetSystemMetricsForDPIFunc() != 0 {
		return r.sys.CallGetSystemMetricsForDpi(nIndex, dpi)
	}
	return r.sys.GetSystemMetrics(nIndex)
}

// HwndDPI mirrors util::hwnd_dpi (src/util.rs:69-109).
// Prefer UtilResolver.HwndDPI when calling repeatedly so LoadLibraryW and
// GetProcAddress execute only once per symbol (including missing symbols).
func HwndDPI(sys UtilSys, hwnd uintptr) uint32 {
	return NewUtilResolver(sys).HwndDPI(hwnd)
}

// GetSystemMetricsForDPI mirrors util::get_system_metrics_for_dpi (src/util.rs:112-121).
// Prefer UtilResolver.GetSystemMetricsForDPI when calling repeatedly.
func GetSystemMetricsForDPI(sys UtilSys, nIndex int32, dpi uint32) int32 {
	return NewUtilResolver(sys).GetSystemMetricsForDPI(nIndex, dpi)
}
