// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/util.rs. Only the
// functions the translated modules need.

package windows

import (
	"errors"
	"sync/atomic"
)

func getClientRect(hwnd HWND) (RECT, error) {
	topLeft, ok := sys.ClientToScreen(hwnd, POINT{})
	if !ok {
		return RECT{}, errors.New("ClientToScreen failed")
	}
	rect, ok := sys.GetClientRect(hwnd)
	if !ok {
		return RECT{}, errors.New("GetClientRect failed")
	}

	rect.Left += topLeft.X
	rect.Top += topLeft.Y
	rect.Right += topLeft.X
	rect.Bottom += topLeft.Y

	return rect, nil
}

var cursorHidden atomic.Bool

func setCursorHidden(hidden bool) {
	if cursorHidden.Swap(hidden) != hidden {
		sys.ShowCursor(!hidden)
	}
}

func getCursorClip() (RECT, error) {
	rect, ok := sys.GetClipCursor()
	if !ok {
		return RECT{}, errors.New("GetClipCursor failed")
	}
	return rect, nil
}

// setCursorClip sets the cursor's clip rect, nil to remove it.
//
// Note that calling this will automatically dispatch a WM_MOUSEMOVE event.
func setCursorClip(rect *RECT) error {
	if !sys.ClipCursor(rect) {
		return errors.New("ClipCursor failed")
	}
	return nil
}

func getDesktopRect() RECT {
	left := sys.GetSystemMetrics(SM_XVIRTUALSCREEN)
	top := sys.GetSystemMetrics(SM_YVIRTUALSCREEN)
	return RECT{
		Left:   left,
		Top:    top,
		Right:  left + sys.GetSystemMetrics(SM_CXVIRTUALSCREEN),
		Bottom: top + sys.GetSystemMetrics(SM_CYVIRTUALSCREEN),
	}
}

func isFocused(window HWND) bool { return window == sys.GetActiveWindow() }
