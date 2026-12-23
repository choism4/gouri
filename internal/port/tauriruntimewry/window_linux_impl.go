// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/window/linux.rs.
//
// Ownership contract:
//   - GtkWindow is borrowed from tao::window::Window; never released.

package tauriruntimewry

import "github.com/choism4/gouri/internal/port/dpi"

// WindowLinuxSys abstracts the GTK and tao window calls used by src/window/linux.rs.
type WindowLinuxSys interface {
	SetSensitive(gtkWindow uintptr, enabled bool)
	IsSensitive(gtkWindow uintptr) bool
	CurrentMonitor() (workArea PhysicalRect, ok bool)
	OuterSize() dpi.PhysicalSize
	SetOuterPosition(pos dpi.PhysicalPosition)
}

// WindowSetEnabledLinux mirrors WindowExt::set_enabled on Linux.
func WindowSetEnabledLinux(sys WindowLinuxSys, gtkWindow uintptr, enabled bool) {
	sys.SetSensitive(gtkWindow, enabled)
}

// WindowIsEnabledLinux mirrors WindowExt::is_enabled on Linux.
func WindowIsEnabledLinux(sys WindowLinuxSys, gtkWindow uintptr) bool {
	return sys.IsSensitive(gtkWindow)
}

// WindowCenterLinux mirrors WindowExt::center on Linux.
func WindowCenterLinux(sys WindowLinuxSys) {
	workArea, ok := sys.CurrentMonitor()
	if !ok {
		return
	}
	newPos := CalculateWindowCenterPosition(sys.OuterSize(), workArea)
	sys.SetOuterPosition(newPos)
}
