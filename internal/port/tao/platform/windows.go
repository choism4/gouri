// Copyright 2014-2021 The tao contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform/windows.rs.

package platform

import (
	"github.com/choism4/gouri/internal/port/dpi"
	winimpl "github.com/choism4/gouri/internal/port/tao/platform_impl/windows"
)

// HWND is tao::platform::windows::HWND.
type HWND = winimpl.HWND

// HMENU is tao::platform::windows::HMENU.
type HMENU = winimpl.HMENU

// EventLoopBuilderWindows exposes the Windows-specific event loop builder
// attributes from tao::platform::windows::EventLoopBuilderExtWindows.
type EventLoopBuilderWindows = winimpl.PlatformSpecificEventLoopAttributes

// WindowBuilderWindows exposes the Windows-specific window builder attributes
// from tao::platform::windows::WindowBuilderExtWindows.
type WindowBuilderWindows = winimpl.PlatformSpecificWindowBuilderAttributes

// IconType is tao::platform_impl::windows::IconType.
type IconType = winimpl.IconType

// WinIcon is tao::platform_impl::windows::WinIcon.
type WinIcon = winimpl.WinIcon

// WinIconFromPath is IconExtWindows::from_path (WinIcon::from_path).
func WinIconFromPath(path string, size *dpi.PhysicalSize) (*WinIcon, error) {
	return winimpl.WinIconFromPath(path, size)
}

// UnsetForWindow removes the window icon of the given type.
func UnsetForWindow(hwnd HWND, iconType IconType) {
	winimpl.UnsetForWindow(hwnd, iconType)
}
