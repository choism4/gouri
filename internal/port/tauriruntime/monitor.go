// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime 2.12.4, src/monitor.rs.

package tauriruntime

import "github.com/choism4/gouri/internal/port/dpi"

// Monitor describes a monitor. It is a value: it does not follow the monitor.
type Monitor struct {
	// Name is a human-readable name, nil if the monitor doesn't exist anymore.
	Name *string
	// Size is the monitor's resolution.
	Size dpi.PhysicalSize
	// Position is the top-left corner relative to the larger full screen area.
	Position dpi.PhysicalPosition
	// WorkArea is the monitor's work area.
	WorkArea PhysicalRect
	// ScaleFactor maps logical pixels to physical pixels, and vice versa.
	ScaleFactor float64
}
