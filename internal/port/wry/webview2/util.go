// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webview2/util.rs.
//
// get_function_impl / get_function! / GET_DPI_FOR_WINDOW / GET_DPI_FOR_MONITOR
// are represented by Sys.HasGetDpiForWindow / HasGetDpiForMonitor so the logic
// stays free of build tags and testable on any OS.

package webview2

// BaseDPI is util::BASE_DPI (96).
const BaseDPI uint32 = 96

// DPIToScaleFactor is util::dpi_to_scale_factor.
func DPIToScaleFactor(dpi uint32) float64 {
	return float64(dpi) / float64(BaseDPI)
}

// HWNDDPI is util::hwnd_dpi (src/webview2/util.rs:73-116).
//
// Fallback chain matches upstream verbatim:
//  1. GetDpiForWindow (0 returns BaseDPI)
//  2. MonitorFromWindow + GetDpiForMonitor (invalid monitor or non-S_OK returns BaseDPI)
//  3. GetDC + IsProcessDPIAware + GetDeviceCaps(LOGPIXELSX) (unaware or invalid DC returns BaseDPI)
//
// Upstream quirk: util.rs:95-108 does not call ReleaseDC on the HDC returned by
// GetDC. That behavior is matched here so call-order tests see the exact calls.
func HWNDDPI(sys Sys, hwnd HWND) uint32 {
	if sys.HasGetDpiForWindow() {
		// Windows 10 Anniversary Update (1607) or later.
		dpi := sys.GetDpiForWindow(hwnd)
		if dpi == 0 {
			return BaseDPI // 0 is returned if hwnd is invalid
		}
		return dpi
	}
	if sys.HasGetDpiForMonitor() {
		// Windows 8.1 or later.
		monitor := sys.MonitorFromWindow(hwnd, MONITOR_DEFAULTTONEAREST)
		if monitor == 0 {
			return BaseDPI
		}
		dpiX, _, hr := sys.GetDpiForMonitor(monitor, MDT_EFFECTIVE_DPI)
		if hr == S_OK {
			return dpiX
		}
		return BaseDPI
	}
	hdc := sys.GetDC(hwnd)
	if hdc == 0 {
		return BaseDPI
	}
	// Windows Vista or later.
	if sys.IsProcessDPIAware() {
		// If the process is DPI aware, scaling is handled by the application.
		return uint32(sys.GetDeviceCaps(hdc, LOGPIXELSX))
	}
	// If the process is DPI unaware, scaling is performed by the OS.
	return BaseDPI
}
