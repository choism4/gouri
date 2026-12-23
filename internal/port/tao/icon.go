// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/icon.rs.
//
// Departure: upstream implements Error::source for BadIcon by returning
// Some(self). Go's errors.Unwrap would loop infinitely if Unwrap returned self,
// so Unwrap is only implemented on BadIconOsError.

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

const pixelSize = int(unsafe.Sizeof(Pixel{}))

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

type rgbaIcon struct {
	rgba   []byte
	width  uint32
	height uint32
}

// For platforms which don't have window icons (e.g. web).
type noIcon struct{}

// newRgbaIconFromRGBA validates 32bpp RGBA data and builds an rgbaIcon.
//
// The length of rgba must be divisible by 4, and width * height must equal
// len(rgba) / 4. Otherwise this returns a BadIcon error.
func newRgbaIconFromRGBA(rgba []byte, width, height uint32) (rgbaIcon, BadIcon) {
	if width == 0 || height == 0 {
		return rgbaIcon{}, BadIconDimensionsZero{Width: width, Height: height}
	}

	if len(rgba)%pixelSize != 0 {
		return rgbaIcon{}, BadIconByteCountNotDivisibleBy4{ByteCount: len(rgba)}
	}

	hi, widthXHeight := bits.Mul(uint(width), uint(height))
	if hi != 0 {
		return rgbaIcon{}, BadIconDimensionsMultiplyOverflow{Width: width, Height: height}
	}

	pixelCount := uint(len(rgba)) / uint(pixelSize)
	if pixelCount != widthXHeight {
		return rgbaIcon{}, BadIconDimensionsVsPixelCount{
			Width:        width,
			Height:       height,
			WidthXHeight: widthXHeight,
			PixelCount:   pixelCount,
		}
	}

	return rgbaIcon{
		rgba:   rgba,
		width:  width,
		height: height,
	}, nil
}

// newNoIconFromRGBA validates RGBA input without retaining pixel data.
func newNoIconFromRGBA(rgba []byte, width, height uint32) (noIcon, BadIcon) {
	if _, err := newRgbaIconFromRGBA(rgba, width, height); err != nil {
		return noIcon{}, err
	}
	return noIcon{}, nil
}

// PlatformIcon is the platform_impl::PlatformIcon interface consumed by Icon.
type PlatformIcon interface {
	fmt.Stringer
}

// IconBackend creates a platform-specific icon from validated or raw RGBA bytes.
type IconBackend interface {
	IconFromRGBA(rgba []byte, width, height uint32) (PlatformIcon, BadIcon)
}

// Icon is an icon used for the window titlebar, taskbar, etc.
type Icon struct {
	inner PlatformIcon
}

func (i Icon) String() string {
	if i.inner == nil {
		return "<nil>"
	}
	return i.inner.String()
}

// IconFromRGBA creates an Icon from 32bpp RGBA data via backend.
func IconFromRGBA(backend IconBackend, rgba []byte, width, height uint32) (Icon, BadIcon) {
	inner, err := backend.IconFromRGBA(rgba, width, height)
	if err != nil {
		return Icon{}, err
	}
	return Icon{inner: inner}, nil
}
