// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// From tray-icon 0.25.1 src/platform_impl/gtk/icon.rs.
package gtk

import (
	"errors"
	"github.com/choism4/gouri/internal/port/trayicon"
	"image"
	"image/png"
	"io"
)

type platformIcon struct{ pixels trayicon.RgbaIcon }

func (*platformIcon) String() string { return "PlatformIcon" }
func (i *platformIcon) Close()       { i.pixels.RGBA = nil }
func (*Backend) IconFromRGBA(raw []byte, w, h uint32) (trayicon.PlatformIcon, trayicon.BadIcon) {
	return &platformIcon{trayicon.RgbaIcon{RGBA: raw, Width: w, Height: h}}, nil
}
func writePNG(w io.Writer, icon *trayicon.Icon) error {
	p, ok := icon.RGBA()
	if !ok || p.Width == 0 || p.Height == 0 || uint64(p.Width)*uint64(p.Height) != uint64(len(p.RGBA))/4 {
		return errors.New("invalid tray icon")
	}
	return png.Encode(w, &image.NRGBA{Pix: p.RGBA, Stride: 4 * int(p.Width), Rect: image.Rect(0, 0, int(p.Width), int(p.Height))})
}
