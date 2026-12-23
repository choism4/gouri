// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/icon.rs.
//
// Departures:
// - Upstream implements Error::source for BadIcon by returning Some(self).
//   Go's errors.Unwrap would loop infinitely if Unwrap returned self, so
//   Unwrap is only implemented on BadIconOsError.
// - BadIconOsError formats Err with %v instead of Rust's {:?}.
// - NewRgbaIconFromRGBA copies rgba so platform backends (e.g. Windows
//   in-place RGBA->BGRA swap) cannot mutate the caller's slice.

package tao

import (
	"fmt"
	"math/bits"
	"unsafe"
)

// Pixel is the 32bpp RGBA pixel layout used by Icon validation.
type Pixel struct {
	R, G, B, A uint8
}

const PixelSize = int(unsafe.Sizeof(Pixel{}))

// BadIcon is an error produced when using IconFromRGBA with invalid arguments.
type BadIcon interface {
	error
	isBadIcon()
}

// BadIconByteCountNotDivisibleBy4 is produced when the length of the rgba
// argument isn't divisible by 4, thus rgba can't be safely interpreted as 32bpp
// RGBA pixels.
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

// BadIconDimensionsVsPixelCount is produced when the number of pixels
// (rgba.len() / 4) isn't equal to width * height.
type BadIconDimensionsVsPixelCount struct {
	Width        uint32
	Height       uint32
	WidthXHeight uint
	PixelCount   uint
}

func (BadIconDimensionsVsPixelCount) isBadIcon() {}

func (e BadIconDimensionsVsPixelCount) Error() string {
	return fmt.Sprintf(
		"The specified dimensions (%dx%d) don't match the number of pixels supplied by the `rgba` argument (%d). For those dimensions, the expected pixel count is %d.",
		e.Width, e.Height, e.PixelCount, e.WidthXHeight,
	)
}

// BadIconDimensionsZero is produced when the provided icon width or height is
// equal to zero.
type BadIconDimensionsZero struct {
	Width  uint32
	Height uint32
}

func (BadIconDimensionsZero) isBadIcon() {}

func (e BadIconDimensionsZero) Error() string {
	return fmt.Sprintf(
		"The specified dimensions (%dx%d) must be greater than zero.",
		e.Width, e.Height,
	)
}

// BadIconDimensionsMultiplyOverflow is produced when multiplying the provided
// icon width and height overflows usize.
type BadIconDimensionsMultiplyOverflow struct {
	Width  uint32
	Height uint32
}

func (BadIconDimensionsMultiplyOverflow) isBadIcon() {}

func (e BadIconDimensionsMultiplyOverflow) Error() string {
	return fmt.Sprintf(
		"The specified dimensions multiplication has overflowed (%dx%d).",
		e.Width, e.Height,
	)
}

// BadIconOsError is produced when underlying OS functionality failed to create
// the icon.
type BadIconOsError struct {
	Err error
}

func (BadIconOsError) isBadIcon() {}

func (e BadIconOsError) Error() string {
	return fmt.Sprintf("OS error when instantiating the icon: %v", e.Err)
}

func (e BadIconOsError) Unwrap() error { return e.Err }

// RgbaIcon holds validated, caller-isolated 32bpp RGBA pixel data.
type RgbaIcon struct {
	RGBA   []byte
	Width  uint32
	Height uint32
}

// NoIcon is for platforms which don't have window icons (e.g. web, iOS).
type NoIcon struct{}

// NewRgbaIconFromRGBA validates 32bpp RGBA data and builds an RgbaIcon owning
// a copy of rgba.
//
// The length of rgba must be divisible by 4, and width * height must equal
// len(rgba) / 4. Otherwise this returns a BadIcon error.
func NewRgbaIconFromRGBA(rgba []byte, width, height uint32) (RgbaIcon, BadIcon) {
	if width == 0 || height == 0 {
		return RgbaIcon{}, BadIconDimensionsZero{Width: width, Height: height}
	}

	if len(rgba)%PixelSize != 0 {
		return RgbaIcon{}, BadIconByteCountNotDivisibleBy4{ByteCount: len(rgba)}
	}

	hi, widthXHeight := bits.Mul(uint(width), uint(height))
	if hi != 0 {
		return RgbaIcon{}, BadIconDimensionsMultiplyOverflow{Width: width, Height: height}
	}

	pixelCount := uint(len(rgba)) / uint(PixelSize)
	if pixelCount != widthXHeight {
		return RgbaIcon{}, BadIconDimensionsVsPixelCount{
			Width:        width,
			Height:       height,
			WidthXHeight: widthXHeight,
			PixelCount:   pixelCount,
		}
	}

	owned := make([]byte, len(rgba))
	copy(owned, rgba)
	return RgbaIcon{
		RGBA:   owned,
		Width:  width,
		Height: height,
	}, nil
}

// NewNoIconFromRGBA validates RGBA input without retaining pixel data.
func NewNoIconFromRGBA(rgba []byte, width, height uint32) (NoIcon, BadIcon) {
	if _, err := NewRgbaIconFromRGBA(rgba, width, height); err != nil {
		return NoIcon{}, err
	}
	return NoIcon{}, nil
}

// PlatformIcon is the platform_impl::PlatformIcon interface consumed by Icon.
// Close releases any native icon resource (e.g. owned HICON on Windows). It
// is invoked by Icon.Close only once the last cloned Icon handle is released.
type PlatformIcon interface {
	fmt.Stringer
	Close()
}

// IconBackend creates a platform-specific icon from RGBA bytes.
type IconBackend interface {
	IconFromRGBA(rgba []byte, width, height uint32) (PlatformIcon, BadIcon)
}

// Icon is a reference-counted handle to a platform icon used for the window
// titlebar, taskbar, etc. (matching upstream Arc<Owned<HICON>>).
//
// Call Clone() when sharing ownership across multiple lifetimes; each cloned
// handle owns one reference and must be closed once with Close(). A plain Go
// value copy is the same handle, NOT a second owner: closing any plain copy
// closes that handle, and using another copy after it is closed is invalid.
// Wrapping the same PlatformIcon with NewIcon twice creates two independent
// reference counts. The platform Close runs only when the final reference is
// released.
type Icon struct {
	inner  PlatformIcon
	ref    *sharedRef
	handle *handleState
}

// NewIcon wraps a platform icon with reference count 1.
// Wrapping the same PlatformIcon twice creates two independent counts.
func NewIcon(inner PlatformIcon) Icon {
	if inner == nil {
		return Icon{}
	}
	return Icon{inner: inner, ref: newSharedRef(), handle: &handleState{}}
}

// Clone returns a new Icon handle sharing the same underlying PlatformIcon.
// Calling Clone on a zero or already-closed handle returns a zero Icon{} and
// never raises the reference count from zero.
func (i Icon) Clone() Icon {
	if i.inner == nil || i.handle == nil || i.handle.released.Load() {
		return Icon{}
	}
	if !i.ref.retain() {
		return Icon{}
	}
	return Icon{inner: i.inner, ref: i.ref, handle: &handleState{}}
}

// Inner returns the underlying platform icon.
func (i Icon) Inner() PlatformIcon {
	return i.inner
}

// Close releases this handle's reference. The underlying platform icon is
// closed once the final reference is released. Repeated calls on the same
// handle (including plain Go copies) are atomic no-ops.
func (i *Icon) Close() {
	if i == nil || i.inner == nil || i.handle == nil || i.handle.released.Swap(true) {
		return
	}
	i.ref.release(i.inner.Close)
}

func (i Icon) String() string {
	if i.inner == nil {
		return "<nil>"
	}
	return i.inner.String()
}

// IconFromRGBA creates an Icon from 32bpp RGBA data via backend.
// A copy of rgba is passed to backend so platforms may transform it in place
// without mutating the caller's slice.
func IconFromRGBA(backend IconBackend, rgba []byte, width, height uint32) (Icon, BadIcon) {
	owned := make([]byte, len(rgba))
	copy(owned, rgba)
	inner, err := backend.IconFromRGBA(owned, width, height)
	if err != nil {
		return Icon{}, err
	}
	return NewIcon(inner), nil
}
