// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/icon.rs.
//
// Ownership:
// - PlatformIcon owns its copied Go `raw` RGBA byte slice (copied in FromRGBA
//   so caller mutation cannot alias the icon buffer).
// - ToPixbuf allocates a new GdkPixbuf* with refcount 1 via GdkPixbufNewFromRGBA
//   (copying bytes into GdkPixbuf-owned storage); the caller owns the returned
//   handle and must release it with gdkKeySys.GObjectUnref / g_object_unref.

package linux

import "github.com/choism4/gouri/internal/port/tao"

// PlatformIcon translates tao's Linux PlatformIcon.
type PlatformIcon struct {
	raw       []byte
	width     int32
	height    int32
	rowStride int32
}

// FromRGBA translates PlatformIcon::from_rgba.
func FromRGBA(rgba []byte, width, height uint32) (PlatformIcon, tao.BadIcon) {
	rowStride := gdkKeySys.GdkPixbufCalculateRowstride(
		GDKColorspaceRGB,
		true,
		8,
		int32(width),
		int32(height),
	)
	cp := make([]byte, len(rgba))
	copy(cp, rgba)
	return PlatformIcon{
		raw:       cp,
		width:     int32(width),
		height:    int32(height),
		rowStride: rowStride,
	}, nil
}

// Width returns the icon width in pixels.
func (i PlatformIcon) Width() int32 { return i.width }

// Height returns the icon height in pixels.
func (i PlatformIcon) Height() int32 { return i.height }

// RowStride returns the calculated GdkPixbuf row stride in bytes.
func (i PlatformIcon) RowStride() int32 { return i.rowStride }

// ToPixbuf translates From<PlatformIcon> for Pixbuf.
// The caller owns the returned GdkPixbuf pointer and must release it with g_object_unref.
func (i PlatformIcon) ToPixbuf() uintptr {
	return gdkKeySys.GdkPixbufNewFromRGBA(i.raw, i.width, i.height, i.rowStride)
}
