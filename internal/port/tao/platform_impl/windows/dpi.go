// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/dpi.rs.
//
// Departure from upstream panics: HwndDPI returns an error when GetDC returns
// null instead of panicking.

package windows

import (
	"errors"
	"sync"
)

// baseDPI is BASE_DPI (USER_DEFAULT_SCREEN_DPI).
const baseDPI uint32 = 96

var dpiAwarenessOnce sync.Once

// BecomeDpiAware is become_dpi_aware. It tries Per-Monitor V2, then
// Per-Monitor V1, then SetProcessDpiAwareness, then SetProcessDPIAware, once
// per process.
func BecomeDpiAware() {
	dpiAwarenessOnce.Do(func() {
		if ok, supported := sys.SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_V2); supported {
			// We are on Windows 10 Anniversary Update (1607) or later.
			if !ok {
				// V2 only works with Windows 10 Creators Update (1703). Try using the older
				// V1 if we can't set V2.
				_, _ = sys.SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR)
			}
		} else if _, supported := sys.SetProcessDpiAwareness(PROCESS_PER_MONITOR_DPI_AWARE); supported {
			// We are on Windows 8.1 or later.
		} else if _, supported := sys.SetProcessDPIAware(); supported {
			// We are on Vista or later.
		}
	})
}

// EnableNonClientDpiScaling is enable_non_client_dpi_scaling.
func EnableNonClientDpiScaling(hwnd HWND) {
	_, _ = sys.EnableNonClientDpiScaling(hwnd)
}

// GetMonitorDPI is get_monitor_dpi.
func GetMonitorDPI(hmonitor MonitorHandle) (uint32, bool) {
	dpiX, _, ok, supported := sys.GetDpiForMonitor(hmonitor, MDT_EFFECTIVE_DPI)
	if supported && ok {
		// MSDN says that "the values of *dpiX and *dpiY are identical. You only need to
		// record one of the values to determine the DPI and respond appropriately".
		return dpiX, true
	}
	return 0, false
}

func dpiToScaleFactor(dpi uint32) float64 { return float64(dpi) / float64(baseDPI) }

// ErrGetDCFailed is returned by HwndDPI when GetDC returns null. Upstream panics.
var ErrGetDCFailed = errors.New("[tao] `GetDC` returned null!")

// HwndDPI is hwnd_dpi.
func HwndDPI(hwnd HWND) (uint32, error) {
	if dpi, supported := sys.GetDpiForWindow(hwnd); supported {
		// We are on Windows 10 Anniversary Update (1607) or later.
		if dpi == 0 {
			return USER_DEFAULT_SCREEN_DPI, nil // 0 is returned if hwnd is invalid
		}
		return dpi, nil
	}
	if sys.HasGetDpiForMonitor() {
		// We are on Windows 8.1 or later.
		return hwndDPIFromMonitor(hwnd), nil
	}
	// We are on Vista or later.
	if sys.IsProcessDPIAware() {
		hdc := sys.GetDC(hwnd)
		if hdc == 0 {
			return 0, ErrGetDCFailed
		}
		// If the process is DPI aware, then scaling must be handled by the application using
		// this DPI value.
		dpi := uint32(sys.GetDeviceCaps(hdc, LOGPIXELSX))
		sys.ReleaseDC(hwnd, hdc)
		return dpi, nil
	}
	// If the process is DPI unaware, then scaling is performed by the OS; we thus return
	// 96 (scale factor 1.0) to prevent the window from being re-scaled by both the
	// application and the WM.
	return USER_DEFAULT_SCREEN_DPI, nil
}

func hwndDPIFromMonitor(hwnd HWND) uint32 {
	monitor := sys.MonitorFromWindow(hwnd, MONITOR_DEFAULTTONEAREST)
	if monitor == 0 {
		return USER_DEFAULT_SCREEN_DPI
	}
	if dpi, ok := GetMonitorDPI(monitor); ok {
		return dpi
	}
	return USER_DEFAULT_SCREEN_DPI
}
