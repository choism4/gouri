// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/window/mod.rs.

package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// RGBA mirrors tao::window::RGBA.
type RGBA = tao.RGBA

// WindowExt mirrors tauri_runtime_wry::window::WindowExt.
type WindowExt interface {
	SetEnabled(enabled bool)
	IsEnabled() bool
	Center()
}

// MobileWindowSetEnabled mirrors #[cfg(mobile)] WindowExt::set_enabled (no-op).
func MobileWindowSetEnabled(bool) {}

// MobileWindowIsEnabled mirrors #[cfg(mobile)] WindowExt::is_enabled (always true).
func MobileWindowIsEnabled() bool { return true }

// CalculateWindowCenterPosition mirrors window::calculate_window_center_position
// (src/window/mod.rs:64-73).
func CalculateWindowCenterPosition(windowSize dpi.PhysicalSize, workArea PhysicalRect) dpi.PhysicalPosition {
	return dpi.PhysicalPosition{
		X: (int32(workArea.Size.Width)-int32(windowSize.Width))/2 + workArea.Position.X,
		Y: (int32(workArea.Size.Height)-int32(windowSize.Height))/2 + workArea.Position.Y,
	}
}
