// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/monitor/windows.rs.
//
// Ownership contract:
//   - HMONITOR passed to GetMonitorInfoW is borrowed from MonitorHandle; never released.

package tauriruntimewry

import "github.com/choism4/gouri/internal/port/dpi"

// MonitorRect mirrors Win32 RECT for MONITORINFO.rcWork.
type MonitorRect struct {
	Left, Top, Right, Bottom int32
}

// MonitorInfoSys abstracts user32!GetMonitorInfoW.
type MonitorInfoSys interface {
	GetMonitorInfoW(hMonitor uintptr) (rcWork MonitorRect, ok bool)
}

// MonitorWorkAreaWindows mirrors MonitorExt::work_area on Windows (src/monitor/windows.rs).
func MonitorWorkAreaWindows(sys MonitorInfoSys, hMonitor uintptr, m MonitorHandle) PhysicalRect {
	if rcWork, ok := sys.GetMonitorInfoW(hMonitor); ok {
		return PhysicalRect{
			Size: dpi.PhysicalSize{
				Width:  uint32(rcWork.Right - rcWork.Left),
				Height: uint32(rcWork.Bottom - rcWork.Top),
			},
			Position: dpi.PhysicalPosition{
				X: rcWork.Left,
				Y: rcWork.Top,
			},
		}
	}
	return PhysicalRect{
		Size:     m.Size(),
		Position: m.Position(),
	}
}
