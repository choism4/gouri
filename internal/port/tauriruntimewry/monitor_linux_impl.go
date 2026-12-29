// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/monitor/linux.rs.
//
// Ownership contract:
//   - GdkMonitor is borrowed from tao::monitor::MonitorHandle; never released.

package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// GdkWorkarea mirrors GdkRectangle returned by gdk_monitor_get_workarea.
type GdkWorkarea struct {
	X, Y, Width, Height int32
}

func gtkWorkArea(layout MonitorLayout, rect GdkWorkarea, scaleFactor float64) PhysicalRect {
	// 2.6.0 through 2.9.2 copied GDK pixels into a PhysicalRect.
	if layout == tauriruntime.GTKLogicalWorkArea {
		scaleFactor = 1
	}
	return MonitorWorkAreaLinux(rect, scaleFactor)
}

// MonitorWorkAreaLinux mirrors MonitorExt::work_area on Linux (src/monitor/linux.rs).
func MonitorWorkAreaLinux(rect GdkWorkarea, scaleFactor float64) PhysicalRect {
	sz, _ := dpi.LogicalSize{Width: float64(uint32(rect.Width)), Height: float64(uint32(rect.Height))}.ToPhysicalU32(scaleFactor)
	pos, _ := dpi.LogicalPosition{X: float64(rect.X), Y: float64(rect.Y)}.ToPhysicalI32(scaleFactor)
	return PhysicalRect{
		Size:     sz,
		Position: pos,
	}
}
