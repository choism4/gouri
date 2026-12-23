// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/window/macos.rs.
//
// Ownership contract (critical):
//   - NSWindow (`window`) is borrowed from tao::window::Window; never released.
//   - In WindowSetEnabledMacOS(false), InitSheetWindow creates an owned sheet
//     (+1 retain count). We always Release(sheet) via defer (including on any
//     early return) after BeginSheet hands ownership to AppKit (matching
//     Retained dropping at end of set_enabled in upstream).
//   - AttachedSheet() returns a borrowed/autoreleased NSWindow; EndSheet is
//     called without releasing it.
//
// Departure per port/ARCHITECTURE.md (Panics rule):
//   - Returns ErrNotMainThread instead of panicking when !sys.IsMainThread().
//
// Upstream quirk preserved verbatim:
//   - Calling set_enabled(false) twice attaches a new sheet on each call.

package tauriruntimewry

import "errors"

// ErrNotMainThread is returned when WindowSetEnabledMacOS(false) runs off the main thread.
var ErrNotMainThread = errors.New("`Window::set_enabled` can only be called on the main thread")

// ErrSheetAllocFailed is returned when InitSheetWindow returns 0.
var ErrSheetAllocFailed = errors.New("failed to allocate sheet NSWindow")

// WindowMacSys abstracts the AppKit calls used by src/window/macos.rs.
type WindowMacSys interface {
	IsMainThread() bool
	Frame(nsWindow uintptr) NSRectF64
	// InitSheetWindow allocates and initializes an owned NSWindow (+1 retain count).
	InitSheetWindow(frame NSRectF64) uintptr
	SetAlphaValue(nsWindow uintptr, alpha float64)
	BeginSheet(nsWindow, sheet uintptr)
	// Release releases an owned Objective-C object created by InitSheetWindow.
	Release(obj uintptr)
	// AttachedSheet returns a borrowed sheet pointer (0 if none attached).
	AttachedSheet(nsWindow uintptr) uintptr
	EndSheet(nsWindow, sheet uintptr)
	Center(nsWindow uintptr)
}

// WindowSetEnabledMacOS mirrors WindowExt::set_enabled on macOS (src/window/macos.rs:12-32).
func WindowSetEnabledMacOS(sys WindowMacSys, nsWindow uintptr, enabled bool) error {
	if !enabled {
		frame := sys.Frame(nsWindow)
		if !sys.IsMainThread() {
			return ErrNotMainThread
		}
		sheet := sys.InitSheetWindow(frame)
		if sheet == 0 {
			return ErrSheetAllocFailed
		}
		defer sys.Release(sheet)
		sys.SetAlphaValue(sheet, 0.5)
		sys.BeginSheet(nsWindow, sheet)
		return nil
	}
	if attached := sys.AttachedSheet(nsWindow); attached != 0 {
		sys.EndSheet(nsWindow, attached)
	}
	return nil
}

// WindowIsEnabledMacOS mirrors WindowExt::is_enabled on macOS (src/window/macos.rs:34-37).
func WindowIsEnabledMacOS(sys WindowMacSys, nsWindow uintptr) bool {
	return sys.AttachedSheet(nsWindow) == 0
}

// WindowCenterMacOS mirrors WindowExt::center on macOS (src/window/macos.rs:39-42).
func WindowCenterMacOS(sys WindowMacSys, nsWindow uintptr) {
	sys.Center(nsWindow)
}
