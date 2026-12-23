// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// From muda 0.20.0 src/platform_impl/gtk/icon.rs.
package gtk

import (
	"errors"
	"github.com/choism4/gouri/internal/port/muda"
)

type platformIcon struct{ rgba muda.RgbaIcon }

func (*platformIcon) String() string { return "PlatformIcon" }
func (i *platformIcon) Close()       { i.rgba.RGBA = nil }
func (*Backend) IconFromRGBA(raw []byte, w, h uint32) (muda.PlatformIcon, muda.BadIcon) {
	return &platformIcon{muda.RgbaIcon{RGBA: raw, Width: w, Height: h}}, nil
}
func (b *Backend) iconImage(icon *muda.IconType) (uintptr, error) {
	if icon == nil || icon.Custom == nil {
		return 0, nil
	}
	r, ok := icon.Custom.RGBA()
	if !ok {
		return 0, errors.New("missing GTK icon pixels")
	}
	return b.pixbuf(r, true)
}
