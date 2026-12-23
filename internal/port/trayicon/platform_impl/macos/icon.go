// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/platform_impl/macos/icon.rs.

package macos

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"strings"

	"github.com/choism4/gouri/internal/port/trayicon"
)

// PlatformIcon is platform_impl::PlatformIcon. It has no native object: an NSImage is made for each use.
type PlatformIcon struct {
	rgba trayicon.RgbaIcon
}

// IconFromRGBA is PlatformIcon::from_rgba.
func (b *Backend) IconFromRGBA(rgba []byte, width, height uint32) (trayicon.PlatformIcon, trayicon.BadIcon) {
	icon, err := trayicon.NewRgbaIconFromRGBA(rgba, width, height)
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

// toPNG returns a trayicon.PngEncodingError for an icon without width or height, as upstream.
func (i *PlatformIcon) toPNG() ([]byte, error) {
	width, height := i.getSize()
	var out bytes.Buffer
	if err := png.Encode(&out, rgbaImage{&image.NRGBA{
		Pix:    i.rgba.RGBA,
		Stride: int(width) * 4,
		Rect:   image.Rect(0, 0, int(width), int(height)),
	}}); err != nil {
		return nil, trayicon.PngEncodingError{Err: err}
	}
	return out.Bytes(), nil
}
