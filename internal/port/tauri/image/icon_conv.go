// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/image/mod.rs (TryFrom<Image<'_>> for
// muda::Icon and tray_icon::Icon).

package image

import (
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// ToMudaIcon mirrors <muda::Icon as TryFrom<Image<'_>>>::try_from
// (src/image/mod.rs:428).
func ToMudaIcon(backend muda.IconBackend, img Image) (muda.Icon, error) {
	if err := CheckRGBASize(img); err != nil {
		return muda.Icon{}, err
	}
	owned := img.ToOwned()
	icon, bad := muda.IconFromRGBA(backend, owned.RGBA(), owned.Width(), owned.Height())
	if bad != nil {
		return muda.Icon{}, bad
	}
	return icon, nil
}

// ToTrayIcon mirrors <tray_icon::Icon as TryFrom<Image<'_>>>::try_from
// (src/image/mod.rs:438).
func ToTrayIcon(backend trayicon.IconBackend, img Image) (trayicon.Icon, error) {
	if err := CheckRGBASize(img); err != nil {
		return trayicon.Icon{}, err
	}
	owned := img.ToOwned()
	icon, bad := trayicon.IconFromRGBA(backend, owned.RGBA(), owned.Width(), owned.Height())
	if bad != nil {
		return trayicon.Icon{}, bad
	}
	return icon, nil
}
