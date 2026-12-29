// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/platform_impl/windows/icon.rs.
//
// Upstream took that file from winit
// (https://github.com/rust-windowing/winit/blob/92fdf5ba85f920262a61cee4590f4a11ad5738d1/src/platform_impl/windows/icon.rs).

package windows

import (
	"fmt"
	"slices"

	"github.com/choism4/gouri/internal/port/muda"
	menus "github.com/choism4/gouri/internal/port/muda/platform_impl/windows"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// PlatformIcon is WinIcon. Upstream counts its owners with an Arc; here trayicon.Icon does, which closes
// it once.
type PlatformIcon struct {
	sys    Sys
	handle HICON
}

var _ trayicon.PlatformIcon = (*PlatformIcon)(nil)

func stockIcon(sys Sys, icon *muda.NativeIconValue) (*trayicon.Icon, error) {
	if icon == nil {
		return nil, nil
	}
	handle := menus.LoadStockIcon(sys, *icon)
	if handle == 0 {
		return nil, trayicon.ErrStockIconUnavailable
	}
	v := trayicon.NewIcon(&PlatformIcon{sys: sys, handle: handle}, nil)
	return &v, nil
}

// iconFromRGBA is WinIcon::from_rgba and RgbaIcon::into_windows_icon. It does not change rgba.
func iconFromRGBA(sys Sys, rgba []byte, width, height uint32) (trayicon.PlatformIcon, trayicon.BadIcon) {
	icon, err := trayicon.NewRgbaIconFromRGBA(rgba, width, height)
	if err != nil {
		return nil, err
	}
	pixels := icon.RGBA
	andMask := make([]byte, 0, len(pixels)/trayicon.PixelSize)
	for pixel := range slices.Chunk(pixels, trayicon.PixelSize) {
		andMask = append(andMask, pixel[3]-0xff) // invert alpha channel
		pixel[0], pixel[2] = pixel[2], pixel[0]  // BGRA
	}
	// Departure, for memory safety: Windows reads one bit per pixel, in rows of whole 16-bit words. For a
	// width of 1 that is more than the one byte per pixel that upstream gives it.
	if short := (int(width)+15)/16*2*int(height) - len(andMask); short > 0 {
		andMask = append(andMask, make([]byte, short)...)
	}
	handle, osError := sys.CreateIcon(int32(width), int32(height), 1, uint8(trayicon.PixelSize*8), andMask, pixels)
	return platformIcon(sys, handle, osError)
}

// platformIcon takes over handle, or returns the error if there is none.
func platformIcon(sys Sys, handle HICON, osError trayicon.OsError) (trayicon.PlatformIcon, trayicon.BadIcon) {
	if handle == 0 {
		return nil, trayicon.BadIconOsError{Err: osError}
	}
	return iconFromHandle(sys, handle), nil
}

// rawHandle is as_raw_handle, for an icon that may not be set. It is false if there is none.
func rawHandle(icon *trayicon.Icon) (HICON, bool) {
	if icon == nil {
		return 0, false
	}
	inner, ok := icon.Inner().(*PlatformIcon)
	if !ok {
		return 0, false
	}
	return inner.handle, true
}

// iconFromHandle is WinIcon::from_handle. It takes over the handle.
func iconFromHandle(sys Sys, handle HICON) *PlatformIcon {
	return &PlatformIcon{sys: sys, handle: handle}
}

// iconSize is the size for LoadImageW. 0 along with LR_DEFAULTSIZE means the default size.
func iconSize(size *[2]uint32) (int32, int32) {
	if size == nil {
		return 0, 0
	}
	return int32(size[0]), int32(size[1])
}

// iconFromPath is WinIcon::from_path.
func iconFromPath(sys Sys, path string, size *[2]uint32) (trayicon.PlatformIcon, trayicon.BadIcon) {
	width, height := iconSize(size)
	handle, osError := sys.LoadImageW(0, menus.ImageName{Path: encodeWide(path)}, IMAGE_ICON, width, height, LR_DEFAULTSIZE|LR_LOADFROMFILE)
	return platformIcon(sys, handle, osError)
}

// iconFromResourceInnerName is WinIcon::from_resource_inner_name.
func iconFromResourceInnerName(sys Sys, name menus.ImageName, size *[2]uint32) (trayicon.PlatformIcon, trayicon.BadIcon) {
	width, height := iconSize(size)
	handle, osError := sys.LoadImageW(sys.GetInstanceHandle(), name, IMAGE_ICON, width, height, LR_DEFAULTSIZE)
	return platformIcon(sys, handle, osError)
}

// iconFromResource is WinIcon::from_resource.
func iconFromResource(sys Sys, resourceID uint16, size *[2]uint32) (trayicon.PlatformIcon, trayicon.BadIcon) {
	return iconFromResourceInnerName(sys, menus.ImageName{Ordinal: resourceID}, size)
}

// iconFromResourceName is WinIcon::from_resource_name.
func iconFromResourceName(sys Sys, name string, size *[2]uint32) (trayicon.PlatformIcon, trayicon.BadIcon) {
	return iconFromResourceInnerName(sys, menus.ImageName{Path: encodeWide(name)}, size)
}

// Close is Drop of RaiiIcon.
func (i *PlatformIcon) Close() { i.sys.DestroyIcon(i.handle) }

// String is fmt::Debug.
func (i *PlatformIcon) String() string { return fmt.Sprintf("RaiiIcon { handle: 0x%x }", i.handle) }
