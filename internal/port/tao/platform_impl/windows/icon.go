// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/icon.rs (IconType,
// WinIcon::as_raw_handle, WinIcon::from_path, WinIcon::set_for_window,
// unset_for_window).

package windows

import (
	"fmt"
	"sync"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// IconType is tao::platform_impl::windows::IconType.
type IconType uintptr

const (
	IconTypeSmall IconType = IconType(ICON_SMALL)
	IconTypeBig   IconType = IconType(ICON_BIG)
)

// WinIcon is tao::platform_impl::windows::WinIcon.
//
// Call Close to destroy the underlying HICON once it is no longer in use.
type WinIcon struct {
	handle HICON
	once   sync.Once
}

// WinIconFromPath is WinIcon::from_path.
//
// A nil size passes (0, 0) together with LR_DEFAULTSIZE so Windows selects the
// default icon dimensions.
func WinIconFromPath(path string, size *dpi.PhysicalSize) (*WinIcon, error) {
	widePath := encodeWide(path)
	var width, height int32
	if size != nil {
		width = int32(size.Width)
		height = int32(size.Height)
	}
	handle, err := sys.LoadImage(
		0,
		widePath,
		IMAGE_ICON,
		width,
		height,
		LR_DEFAULTSIZE|LR_LOADFROMFILE,
	)
	if err != nil {
		return nil, tao.BadIconOsError{Err: err}
	}
	return &WinIcon{handle: handle}, nil
}

// AsRawHandle is WinIcon::as_raw_handle.
func (i *WinIcon) AsRawHandle() HICON {
	if i == nil {
		return 0
	}
	return i.handle
}

// String implements fmt.Stringer (fmt::Debug for WinIcon).
func (i *WinIcon) String() string {
	if i == nil {
		return "WinIcon(0x0)"
	}
	return fmt.Sprintf("WinIcon(%#x)", i.handle)
}

// SetForWindow is WinIcon::set_for_window.
func (i *WinIcon) SetForWindow(hwnd HWND, iconType IconType) {
	sys.SendMessage(hwnd, WM_SETICON, uintptr(iconType), i.AsRawHandle())
}

// Close destroys the owned HICON once.
func (i *WinIcon) Close() {
	if i == nil {
		return
	}
	i.once.Do(func() {
		if i.handle != 0 {
			sys.DestroyIcon(i.handle)
			i.handle = 0
		}
	})
}

// UnsetForWindow is tao::platform_impl::windows::unset_for_window.
func UnsetForWindow(hwnd HWND, iconType IconType) {
	sys.SendMessage(hwnd, WM_SETICON, uintptr(iconType), 0)
}
