// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/monitor/macos.rs.
//
// Ownership contract:
//   - The NSScreen is a reference that tao gives away. systemMacOS.WorkArea reads the frames and releases it.

package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// NSRectF64 mirrors AppKit NSRect (origin bottom-left, y upward).
type NSRectF64 struct {
	X, Y, Width, Height float64
}

// NSScreenInfo holds frame and visibleFrame read from a borrowed NSScreen.
type NSScreenInfo struct {
	Frame        NSRectF64
	VisibleFrame NSRectF64
}

// MonitorWorkAreaMacOS mirrors MonitorExt::work_area on macOS (src/monitor/macos.rs).
// Pass screen == nil when MonitorHandle::ns_screen() returns None.
// Falls back to monitor size/position if dpi scale conversion rejects scaleFactor.
func MonitorWorkAreaMacOS(screen *NSScreenInfo, m MonitorHandle) PhysicalRect {
	return monitorWorkAreaMacOS(screen, m, tauriruntime.PhysicalWorkArea)
}

func monitorWorkAreaMacOS(screen *NSScreenInfo, m MonitorHandle, layout MonitorLayout) PhysicalRect {
	if screen == nil {
		if layout == tauriruntime.CocoaVisibleOrigin {
			return PhysicalRect{Size: m.Size()}
		}
		return PhysicalRect{
			Size:     m.Size(),
			Position: m.Position(),
		}
	}
	sf := m.ScaleFactor()
	pos, err := m.Position().ToLogicalF64(sf)
	if err != nil {
		return PhysicalRect{Size: m.Size(), Position: m.Position()}
	}
	if layout == tauriruntime.CocoaVisibleOrigin {
		pos.X, pos.Y = screen.VisibleFrame.X, screen.VisibleFrame.Y
	} else {
		pos.X += screen.VisibleFrame.X - screen.Frame.X
		if layout != tauriruntime.CocoaMonitorY {
			pos.Y += (screen.Frame.Y + screen.Frame.Height) - (screen.VisibleFrame.Y + screen.VisibleFrame.Height)
		}
	}
	sz, err := dpi.LogicalSize{Width: screen.VisibleFrame.Width, Height: screen.VisibleFrame.Height}.ToPhysicalU32(sf)
	if err != nil {
		return PhysicalRect{Size: m.Size(), Position: m.Position()}
	}
	physPos, err := pos.ToPhysicalI32(sf)
	if err != nil {
		return PhysicalRect{Size: m.Size(), Position: m.Position()}
	}
	return PhysicalRect{
		Size:     sz,
		Position: physPos,
	}
}
