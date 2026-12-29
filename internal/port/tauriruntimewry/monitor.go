// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/monitor/mod.rs.
//
// Uses existing internal/port/dpi types in place of tauri_runtime::dpi::PhysicalRect
// (being translated concurrently in choism4/port-tauri-runtime).

package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// PhysicalRect mirrors tauri_runtime::dpi::PhysicalRect<i32, u32>.
type PhysicalRect = tauriruntime.PhysicalRect

// MonitorLayout selects the work area used by the application.
type MonitorLayout = tauriruntime.MonitorLayout

// MonitorHandle is the minimal subset of tao::monitor::MonitorHandle used by
// src/monitor/*.rs and src/window/*.rs.
type MonitorHandle interface {
	Size() dpi.PhysicalSize
	Position() dpi.PhysicalPosition
	ScaleFactor() float64
}

// MonitorExt mirrors tauri_runtime_wry::monitor::MonitorExt.
type MonitorExt interface {
	WorkArea() PhysicalRect
}

// MobileWorkArea mirrors the #[cfg(mobile)] MonitorExt impl (src/monitor/mod.rs:28-36).
func MobileWorkArea(m MonitorHandle) PhysicalRect {
	return PhysicalRect{
		Size:     m.Size(),
		Position: m.Position(),
	}
}
