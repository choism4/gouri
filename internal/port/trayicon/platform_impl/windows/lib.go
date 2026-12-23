// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1: the functions that src/icon.rs and src/lib.rs have on Windows only.
// They are methods upstream; the package of those types does not know this one, so here they belong to
// the backend, or are functions.

package windows

import (
	"github.com/choism4/gouri/internal/port/trayicon"
)

// IconFromPath is Icon::from_path. size is width and height, nil for the default. The file may have
// another size; then Windows scales.
func (b *Backend) IconFromPath(path string, size *[2]uint32) (trayicon.Icon, trayicon.BadIcon) {
	return newIcon(iconFromPath(b.sys, path, size))
}

// IconFromResource is Icon::from_resource, for an icon in the program file.
func (b *Backend) IconFromResource(ordinal uint16, size *[2]uint32) (trayicon.Icon, trayicon.BadIcon) {
	return newIcon(iconFromResource(b.sys, ordinal, size))
}

// IconFromResourceName is Icon::from_resource_name, the same by name.
func (b *Backend) IconFromResourceName(name string, size *[2]uint32) (trayicon.Icon, trayicon.BadIcon) {
	return newIcon(iconFromResourceName(b.sys, name, size))
}

// IconFromHandle is Icon::from_handle. The icon owns the HICON from now on and destroys it.
func (b *Backend) IconFromHandle(handle HICON) trayicon.Icon {
	return trayicon.NewIcon(iconFromHandle(b.sys, handle), nil)
}

func newIcon(inner trayicon.PlatformIcon, err trayicon.BadIcon) (trayicon.Icon, trayicon.BadIcon) {
	if err != nil {
		return trayicon.Icon{}, err
	}
	return trayicon.NewIcon(inner, nil), nil
}

// WindowHandle is TrayIcon::window_handle: the hidden window of the icon, valid until the icon is closed.
func WindowHandle(tray *trayicon.TrayIcon) (hwnd HWND, err error) {
	err = tray.WithPlatform(func(p trayicon.PlatformTrayIcon) { hwnd = p.(*TrayIcon).Hwnd() })
	return hwnd, err
}
