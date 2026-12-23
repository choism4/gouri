// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/macos/icon.rs.

package macos

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"

	"github.com/choism4/gouri/internal/port/muda"
)

// PlatformIcon is platform_impl::PlatformIcon. It has no native object: an NSImage is made for each use.
type PlatformIcon struct {
	rgba muda.RgbaIcon
}

// IconFromRGBA is PlatformIcon::from_rgba.
func (b *Backend) IconFromRGBA(rgba []byte, width, height uint32) (muda.PlatformIcon, muda.BadIcon) {
	icon, err := muda.NewRgbaIconFromRGBA(rgba, width, height)
	if err != nil {
		return nil, err
	}
	return &PlatformIcon{rgba: icon}, nil
}

// Close does nothing.
func (i *PlatformIcon) Close() {}

// String is fmt::Debug.
func (i *PlatformIcon) String() string {
	return fmt.Sprintf("PlatformIcon(RgbaIcon { rgba: %s, width: %d, height: %d })",
		strings.ReplaceAll(fmt.Sprint(i.rgba.RGBA), " ", ", "), i.rgba.Width, i.rgba.Height)
}

func (i *PlatformIcon) getSize() (width, height uint32) { return i.rgba.Width, i.rgba.Height }

// rgbaImage keeps the encoder from dropping the alpha channel of an opaque image.
type rgbaImage struct{ *image.NRGBA }

func (rgbaImage) Opaque() bool { return false }

// toPNG returns an error where upstream panics: for an icon without pixels, or one so large that the
// check of its size overflowed.
func (i *PlatformIcon) toPNG() ([]byte, error) {
	width, height := i.getSize()
	if pixels := len(i.rgba.RGBA) / 4; pixels == 0 || uint64(width)*uint64(height) != uint64(pixels) {
		return nil, fmt.Errorf("an icon of %d by %d pixels cannot be an image", width, height)
	}
	var out bytes.Buffer
	err := png.Encode(&out, rgbaImage{&image.NRGBA{
		Pix:    i.rgba.RGBA,
		Stride: int(width) * 4,
		Rect:   image.Rect(0, 0, int(width), int(height)),
	}})
	return out.Bytes(), err
}

// toNSImage returns a new NSImage, to be released. A fixedHeight of 0 is None. The error is where
// upstream panics.
func (i *PlatformIcon) toNSImage(kit appKit, fixedHeight float64) (id, error) {
	data, err := i.toPNG()
	if err != nil {
		return 0, err
	}
	width, height := i.getSize()
	size := nsSize{float64(width), float64(height)}
	if fixedHeight != 0 {
		size = nsSize{float64(width) / (float64(height) / fixedHeight), fixedHeight}
	}
	nsImage := kit.send(kit.send(kit.class("NSImage"), "alloc"), "initWithData:", data)
	if nsImage == 0 {
		return 0, errors.New("AppKit does not accept the image of the icon")
	}
	kit.send(nsImage, "setSize:", size)
	return nsImage, nil
}
