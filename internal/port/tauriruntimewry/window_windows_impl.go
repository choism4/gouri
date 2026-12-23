// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/window/windows.rs.
//
// Ownership contract:
//   - HWND is borrowed from tao::window::Window; never released.
//   - Surface buffer acquired in WindowDrawSurfaceWindows is presented once and
//     dropped before returning.
//
// Departure per port/ARCHITECTURE.md (Panics rule):
//   - WindowDrawSurfaceWindows returns an error if surface resize or buffer
//     acquisition fails instead of panicking on unwrap().

package tauriruntimewry

import "github.com/choism4/gouri/internal/port/dpi"

// SoftwareSurface abstracts softbuffer::Surface for WindowDrawSurfaceWindows.
type SoftwareSurface interface {
	Resize(width, height uint32) error
	BufferMut() ([]uint32, error)
	Present() error
}

// WindowWinSys abstracts the Win32 and tao window calls used by src/window/windows.rs.
type WindowWinSys interface {
	EnableWindow(hwnd uintptr, enabled bool)
	IsWindowEnabled(hwnd uintptr) bool
	CurrentMonitor() (workArea PhysicalRect, ok bool)
	OuterSize() dpi.PhysicalSize
	InnerSize() dpi.PhysicalSize
	IsDecorated() bool
	DwmExtendedFrameBounds(hwnd uintptr) (rect MonitorRect, ok bool)
	SetOuterPosition(pos dpi.PhysicalPosition)
}

// WindowSetEnabledWindows mirrors WindowExt::set_enabled on Windows.
func WindowSetEnabledWindows(sys WindowWinSys, hwnd uintptr, enabled bool) {
	sys.EnableWindow(hwnd, enabled)
}

// WindowIsEnabledWindows mirrors WindowExt::is_enabled on Windows.
func WindowIsEnabledWindows(sys WindowWinSys, hwnd uintptr) bool {
	return sys.IsWindowEnabled(hwnd)
}

// WindowCenterWindows mirrors WindowExt::center on Windows (src/window/windows.rs:22-44).
// Uses DWMWA_EXTENDED_FRAME_BOUNDS height when the window is decorated and the
// DWM query succeeds.
func WindowCenterWindows(sys WindowWinSys, hwnd uintptr) {
	workArea, ok := sys.CurrentMonitor()
	if !ok {
		return
	}
	windowSize := sys.OuterSize()
	if sys.IsDecorated() {
		if rect, ok := sys.DwmExtendedFrameBounds(hwnd); ok {
			windowSize.Height = uint32(rect.Bottom - rect.Top)
		}
	}
	newPos := CalculateWindowCenterPosition(windowSize, workArea)
	sys.SetOuterPosition(newPos)
}

// WindowDrawSurfaceWindows mirrors WindowExt::draw_surface on Windows
// (src/window/windows.rs:46-67). Packs RGB as 0x00RRGGBB (alpha ignored, matching upstream).
func WindowDrawSurfaceWindows(sys WindowWinSys, surface SoftwareSurface, backgroundColor *RGBA) error {
	size := sys.InnerSize()
	if size.Width == 0 || size.Height == 0 {
		return nil
	}
	if err := surface.Resize(size.Width, size.Height); err != nil {
		return err
	}
	buf, err := surface.BufferMut()
	if err != nil {
		return err
	}
	var color uint32
	if backgroundColor != nil {
		color = uint32(backgroundColor.B) | (uint32(backgroundColor.G) << 8) | (uint32(backgroundColor.R) << 16)
	}
	for i := range buf {
		buf[i] = color
	}
	_ = surface.Present()
	return nil
}
