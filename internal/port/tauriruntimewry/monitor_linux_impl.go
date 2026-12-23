// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/monitor/linux.rs.
//
// Ownership contract:
//   - GdkMonitor is borrowed from tao::monitor::MonitorHandle; never released.

package tauriruntimewry

import "github.com/choism4/gouri/internal/port/dpi"

// GdkWorkarea mirrors GdkRectangle returned by gdk_monitor_get_workarea.
type GdkWorkarea struct {
	X, Y, Width, Height int32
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
