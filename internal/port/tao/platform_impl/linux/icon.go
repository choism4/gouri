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
//   handle and must release it with UnrefPixbuf / g_object_unref.

package linux

import (
	"fmt"
	"math"

	"github.com/choism4/gouri/internal/port/tao"
)

// PlatformIcon translates tao's Linux PlatformIcon.
type PlatformIcon struct {
	raw       []byte
	width     int32
	height    int32
	rowStride int32
}

// FromRGBA translates PlatformIcon::from_rgba.
// Validates dimensions, RGBA byte length, and calculated row stride so that
// ToPixbuf never receives undersized storage or leaves pixels unwritten.
func FromRGBA(rgba []byte, width, height uint32) (PlatformIcon, tao.BadIcon) {
	if width == 0 || height == 0 {
		return PlatformIcon{}, tao.BadIconDimensionsZero{Width: width, Height: height}
	}
	if width > math.MaxInt32 || height > math.MaxInt32 {
		return PlatformIcon{}, tao.BadIconDimensionsMultiplyOverflow{Width: width, Height: height}
	}
	if len(rgba)%4 != 0 {
		return PlatformIcon{}, tao.BadIconByteCountNotDivisibleBy4{ByteCount: len(rgba)}
	}
	pixelCount := uint64(width) * uint64(height)
	if pixelCount > uint64(math.MaxUint32) {
		return PlatformIcon{}, tao.BadIconDimensionsMultiplyOverflow{Width: width, Height: height}
	}
	if uint64(len(rgba)/4) != pixelCount {
		return PlatformIcon{}, tao.BadIconDimensionsVsPixelCount{
			Width:        width,
			Height:       height,
			WidthXHeight: uint(pixelCount),
			PixelCount:   uint(len(rgba) / 4),
		}
	}
	rowStride := gdkKeySys.GdkPixbufCalculateRowstride(
		GDKColorspaceRGB,
		true,
		8,
		int32(width),
		int32(height),
	)
	rowBytes := int64(width) * 4
	if rowStride <= 0 || int64(rowStride) < rowBytes {
		return PlatformIcon{}, tao.BadIconOsError{
			Err: fmt.Errorf("invalid rowstride %d for %dx%d RGBA icon (rowBytes=%d)", rowStride, width, height, rowBytes),
		}
	}
	required := int64(height-1)*int64(rowStride) + rowBytes
	if int64(len(rgba)) < required {
		return PlatformIcon{}, tao.BadIconOsError{
			Err: fmt.Errorf("short RGBA buffer: got %d bytes, need %d for %dx%d stride %d", len(rgba), required, width, height, rowStride),
		}
	}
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
// Returns 0 if the icon dimensions, row stride, or pixel buffer are invalid.
// The caller owns any non-zero returned GdkPixbuf pointer and must release it
// with UnrefPixbuf (g_object_unref).
func (i PlatformIcon) ToPixbuf() uintptr {
	if i.width <= 0 || i.height <= 0 {
		return 0
	}
	rowBytes := int64(i.width) * 4
	if int64(i.rowStride) < rowBytes {
		return 0
	}
	required := int64(i.height-1)*int64(i.rowStride) + rowBytes
	if int64(len(i.raw)) < required {
		return 0
	}
	return gdkKeySys.GdkPixbufNewFromRGBA(i.raw, i.width, i.height, i.rowStride)
}
