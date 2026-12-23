// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/windows/icon.rs.
//
// Upstream took that file from winit
// (https://github.com/rust-windowing/winit/blob/92fdf5ba85f920262a61cee4590f4a11ad5738d1/src/platform_impl/windows/icon.rs).

package windows

import (
	"fmt"
	"slices"

	"github.com/choism4/gouri/internal/port/muda"
)

// PlatformIcon is WinIcon. Upstream counts its owners with an Arc; here muda.Icon does, which closes
// it once.
type PlatformIcon struct {
	sys    Sys
	handle HICON
}

var _ muda.PlatformIcon = (*PlatformIcon)(nil)

// iconFromRGBA is WinIcon::from_rgba and RgbaIcon::into_windows_icon. It does not change rgba.
func iconFromRGBA(sys Sys, rgba []byte, width, height uint32) (muda.PlatformIcon, muda.BadIcon) {
	icon, err := muda.NewRgbaIconFromRGBA(rgba, width, height)
	if err != nil {
		return nil, err
	}
	pixels := icon.RGBA
	andMask := make([]byte, 0, len(pixels)/muda.PixelSize)
	for pixel := range slices.Chunk(pixels, muda.PixelSize) {
		andMask = append(andMask, pixel[3]-0xff) // invert alpha channel
		pixel[0], pixel[2] = pixel[2], pixel[0]  // BGRA
	}
	// Windows reads one bit per pixel, in rows of whole 16-bit words. For a width of 1 that is more than
	// one byte per pixel.
	if short := (int(width)+15)/16*2*int(height) - len(andMask); short > 0 {
		andMask = append(andMask, make([]byte, short)...)
	}
	handle, osError := sys.CreateIcon(int32(width), int32(height), 1, uint8(muda.PixelSize*8), andMask, pixels)
	return platformIcon(sys, handle, osError)
}

// platformIcon takes over handle, or returns the error if there is none.
func platformIcon(sys Sys, handle HICON, osError muda.OsError) (muda.PlatformIcon, muda.BadIcon) {
	if handle == 0 {
		return nil, muda.BadIconOsError{Err: osError}
	}
	return &PlatformIcon{sys: sys, handle: handle}, nil
}

// iconSize is what 0 along with LR_DEFAULTSIZE means: the default size.
func iconSize(size *[2]uint32) (int32, int32) {
	if size == nil {
		return 0, 0
	}
	return int32(size[0]), int32(size[1])
}

// iconFromPath is WinIcon::from_path.
func iconFromPath(sys Sys, path string, size *[2]uint32) (muda.PlatformIcon, muda.BadIcon) {
	width, height := iconSize(size)
	handle, osError := sys.LoadImageW(0, ImageName{Path: encodeWide(path)}, IMAGE_ICON, width, height, LR_DEFAULTSIZE|LR_LOADFROMFILE)
	return platformIcon(sys, handle, osError)
}

// iconFromResource is WinIcon::from_resource.
func iconFromResource(sys Sys, ordinal uint16, size *[2]uint32) (muda.PlatformIcon, muda.BadIcon) {
	width, height := iconSize(size)
	handle, osError := sys.LoadImageW(sys.GetInstanceHandle(), ImageName{Ordinal: ordinal}, IMAGE_ICON, width, height, LR_DEFAULTSIZE)
	return platformIcon(sys, handle, osError)
}

// toHBITMAP returns a new bitmap of 16 by 16 pixels, or 0. The caller owns it.
func (i *PlatformIcon) toHBITMAP() HBITMAP {
	sys := i.sys
	hdc := sys.CreateCompatibleDC(0)
	const width, height = 16, 16
	info := BITMAPINFO{BmiHeader: BITMAPINFOHEADER{
		BiSize:        40,
		BiWidth:       width,
		BiHeight:      height,
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: BI_RGB,
	}}
	screen := sys.GetDC(0)
	bitmap := sys.CreateDIBSection(screen, &info, DIB_RGB_COLORS)
	sys.ReleaseDC(0, screen)

	old := sys.SelectObject(hdc, bitmap)
	sys.DrawIconEx(hdc, 0, 0, i.handle, width, height, DI_NORMAL)
	sys.SelectObject(hdc, old)
	sys.DeleteDC(hdc)
	return bitmap
}

// Close is Drop of RaiiIcon.
func (i *PlatformIcon) Close() {
	if i.handle == 0 {
		return
	}
	handle := i.handle
	i.handle = 0
	i.sys.DestroyIcon(handle)
}

// String is fmt::Debug.
func (i *PlatformIcon) String() string {
	return fmt.Sprintf("RaiiIcon { handle: 0x%x }", i.handle)
}
