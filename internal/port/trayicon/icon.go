// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/icon.rs.
//
// Upstream took this file from winit
// (https://github.com/rust-windowing/winit/blob/92fdf5ba85f920262a61cee4590f4a11ad5738d1/src/icon.rs).
//
// Left out: Icon::from_path, Icon::from_resource, Icon::from_resource_name, and
// Icon::from_handle, which exist only on Windows. That backend builds them via NewIcon.

package trayicon

import (
	"fmt"
	"unsafe"
)

// Pixel is the 32bpp RGBA pixel layout used by Icon validation.
type Pixel struct {
	R, G, B, A uint8
}

// PixelSize is mem::size_of::<Pixel>() (4 bytes).
const PixelSize = int(unsafe.Sizeof(Pixel{}))

// BadIcon is an error produced when using IconFromRGBA with invalid arguments.
type BadIcon interface {
	error
	isBadIcon()
}

// BadIconByteCountNotDivisibleBy4 is BadIcon::ByteCountNotDivisibleBy4.
type BadIconByteCountNotDivisibleBy4 struct {
	ByteCount int
}

func (BadIconByteCountNotDivisibleBy4) isBadIcon() {}
func (e BadIconByteCountNotDivisibleBy4) Error() string {
	return fmt.Sprintf(
		"The length of the `rgba` argument (%d) isn't divisible by 4, making it impossible to interpret as 32bpp RGBA pixels.",
		e.ByteCount,
	)
}

// BadIconDimensionsVsPixelCount is BadIcon::DimensionsVsPixelCount.
type BadIconDimensionsVsPixelCount struct {
	Width        uint32
	Height       uint32
	WidthXHeight uint64
	PixelCount   uint64
}

func (BadIconDimensionsVsPixelCount) isBadIcon() {}
func (e BadIconDimensionsVsPixelCount) Error() string {
	return fmt.Sprintf(
		"The specified dimensions (%dx%d) don't match the number of pixels supplied by the `rgba` argument (%d). For those dimensions, the expected pixel count is %d.",
		e.Width, e.Height, e.PixelCount, e.WidthXHeight,
	)
}

// BadIconOsError is BadIcon::OsError.
type BadIconOsError struct {
	Err OsError
}

func (BadIconOsError) isBadIcon() {}
func (e BadIconOsError) Error() string {
	return "OS error when instantiating the icon: " + osErrorDebug(e.Err)
}

// Unwrap returns the underlying OS error (matching Error::source).
func (e BadIconOsError) Unwrap() error { return e.Err }

// RgbaIcon holds validated, owned 32bpp RGBA pixel data.
type RgbaIcon struct {
	RGBA   []byte
	Width  uint32
	Height uint32
}

// Clone returns a deep copy of r.
func (r RgbaIcon) Clone() RgbaIcon {
	var cp []byte
	if r.RGBA != nil {
		cp = make([]byte, len(r.RGBA))
		copy(cp, r.RGBA)
	}
	return RgbaIcon{RGBA: cp, Width: r.Width, Height: r.Height}
}

// NoIcon is for platforms which don't retain RGBA pixel data.
type NoIcon struct{}

// NewRgbaIconFromRGBA validates 32bpp RGBA data matching tray-icon 0.25.1
// RgbaIcon::from_rgba and copies rgba. Memory-safety departure (documented in
// port/ARCHITECTURE.md): uses uint64 multiplication so dimensions like
// 65536x65536 with no pixels return BadIconDimensionsVsPixelCount instead of
// wrapping in u32 release builds.
func NewRgbaIconFromRGBA(rgba []byte, width, height uint32) (RgbaIcon, BadIcon) {
	if len(rgba)%PixelSize != 0 {
		return RgbaIcon{}, BadIconByteCountNotDivisibleBy4{ByteCount: len(rgba)}
	}
	pixelCount := uint64(len(rgba)) / uint64(PixelSize)
	expected := uint64(width) * uint64(height)
	if pixelCount != expected {
		return RgbaIcon{}, BadIconDimensionsVsPixelCount{
			Width:        width,
			Height:       height,
			WidthXHeight: expected,
			PixelCount:   pixelCount,
		}
	}
	owned := make([]byte, len(rgba))
	copy(owned, rgba)
	return RgbaIcon{RGBA: owned, Width: width, Height: height}, nil
}

// NewNoIconFromRGBA validates RGBA input without retaining pixel data.
func NewNoIconFromRGBA(rgba []byte, width, height uint32) (NoIcon, BadIcon) {
	if _, err := NewRgbaIconFromRGBA(rgba, width, height); err != nil {
		return NoIcon{}, err
	}
	return NoIcon{}, nil
}

// PlatformIcon is the platform_impl::PlatformIcon interface consumed by Icon.
type PlatformIcon interface {
	fmt.Stringer
	Close()
}

// IconBackend creates a platform icon from validated RGBA bytes.
type IconBackend interface {
	IconFromRGBA(rgba []byte, width, height uint32) (PlatformIcon, BadIcon)
}

// Icon is a reference-counted owner of a platform icon (mirroring muda.Icon).
// A plain Go copy shares the same owner; Clone creates an additional owner.
// The platform icon is closed once the last owner closes.
type Icon struct {
	ref *owner[iconValue]
}

type iconValue struct {
	inner PlatformIcon
	rgba  *RgbaIcon
}

// NewIcon takes ownership of a platform icon. rgba, if non-nil, is copied.
func NewIcon(inner PlatformIcon, rgba *RgbaIcon) Icon {
	if inner == nil {
		return Icon{}
	}
	value := iconValue{inner: inner}
	if rgba != nil {
		cp := rgba.Clone()
		value.rgba = &cp
	}
	return Icon{ref: newOwner(value, func(v *iconValue) { v.inner.Close() })}
}

// Clone returns another owner, or a zero Icon if closed.
func (i Icon) Clone() Icon { return Icon{ref: i.ref.clone()} }

// Close gives up this owner. Repeated calls are no-ops.
func (i Icon) Close() { i.ref.close() }

// Inner returns the underlying platform icon, or nil if closed.
func (i Icon) Inner() PlatformIcon {
	var inner PlatformIcon
	i.ref.with(func(v *iconValue) { inner = v.inner })
	return inner
}

// RGBA returns a copy of the source pixels, if created from RGBA.
func (i Icon) RGBA() (RgbaIcon, bool) {
	var rgba *RgbaIcon
	i.ref.with(func(v *iconValue) { rgba = v.rgba })
	if rgba == nil {
		return RgbaIcon{}, false
	}
	return rgba.Clone(), true
}

// String formats Icon matching fmt::Debug.
func (i Icon) String() string {
	out := "<closed>"
	i.ref.with(func(v *iconValue) { out = v.inner.String() })
	return out
}

// IconFromRGBA validates rgba, passes a fresh copy to backend, and retains a
// separate RGBA copy on the returned Icon.
func IconFromRGBA(backend IconBackend, rgba []byte, width, height uint32) (Icon, BadIcon) {
	validated, err := NewRgbaIconFromRGBA(rgba, width, height)
	if err != nil {
		return Icon{}, err
	}
	backendCopy := validated.Clone()
	inner, err := backend.IconFromRGBA(backendCopy.RGBA, width, height)
	if err != nil {
		return Icon{}, err
	}
	return NewIcon(inner, &validated), nil
}
