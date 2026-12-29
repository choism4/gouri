// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/icon.rs.

package tauri

import (
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauri/image"
)

// NewIconMenuItem creates a new menu item. icon may be nil.
func NewIconMenuItem(manager Manager, text string, enabled bool, icon *image.Image, accelerator *string) (*IconMenuItem, error) {
	return newIconMenuItem(manager, nil, text, enabled, icon, accelerator)
}

// NewIconMenuItemWithID creates a new menu item with the specified id. icon may be nil.
func NewIconMenuItemWithID(manager Manager, id, text string, enabled bool, icon *image.Image, accelerator *string) (*IconMenuItem, error) {
	return newIconMenuItem(manager, &id, text, enabled, icon, accelerator)
}

func newIconMenuItem(manager Manager, id *string, text string, enabled bool, icon *image.Image, accelerator *string) (*IconMenuItem, error) {
	native, err := menuIcon(manager, icon)
	if err != nil {
		return nil, err
	}
	defer closeMenuIcon(native)
	m := new(IconMenuItem)
	err = newOnMain(&m.menuHandle, manager, func(system menuSystem) (*muda.IconMenuItem, error) {
		a := parseAccelerator(system, accelerator)
		if id == nil {
			return muda.NewIconMenuItem(system, text, enabled, native, a), nil
		}
		return muda.NewIconMenuItemWithID(system, muda.NewMenuId(*id), text, enabled, native, a), nil
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// NewIconMenuItemWithNativeIcon creates a new icon menu item but with a native icon. nativeIcon may be nil.
func NewIconMenuItemWithNativeIcon(manager Manager, text string, enabled bool, nativeIcon *NativeIcon, accelerator *string) (*IconMenuItem, error) {
	return newNativeIconMenuItem(manager, nil, text, enabled, nativeIcon, accelerator)
}

// NewIconMenuItemWithIDAndNativeIcon creates a new icon menu item with the specified id but with a native
// icon. nativeIcon may be nil.
func NewIconMenuItemWithIDAndNativeIcon(manager Manager, id, text string, enabled bool, nativeIcon *NativeIcon, accelerator *string) (*IconMenuItem, error) {
	return newNativeIconMenuItem(manager, &id, text, enabled, nativeIcon, accelerator)
}

func newNativeIconMenuItem(manager Manager, id *string, text string, enabled bool, nativeIcon *NativeIcon, accelerator *string) (*IconMenuItem, error) {
	m := new(IconMenuItem)
	err := newOnMain(&m.menuHandle, manager, func(system menuSystem) (*muda.IconMenuItem, error) {
		a := parseAccelerator(system, accelerator)
		if id == nil {
			return muda.NewIconMenuItemWithNativeIcon(system, text, enabled, nativeIcon.inner(), a), nil
		}
		return muda.NewIconMenuItemWithIDAndNativeIcon(system, muda.NewMenuId(*id), text, enabled, nativeIcon.inner(), a), nil
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

type nativeIconItem interface {
	nativeMenuObject
	SetIcon(*muda.Icon) error
	SetIconTemplated(*muda.Icon) error
	IconIsTemplate() bool
	SetNativeIcon(*muda.NativeIconValue) error
}

func itemIconIsTemplate(h *menuHandle) (bool, error) {
	if h.inner != nil && h.inner.system.targetOS() != muda.TargetOSMacOS {
		return false, nil
	}
	return onMain(h, func(i *menuInner) bool { return i.native.(nativeIconItem).IconIsTemplate() })
}

func setItemIcon(h *menuHandle, icon *image.Image, template bool) error {
	app := h.AppHandle()
	if app == nil {
		return menuError(muda.ErrClosed)
	}
	native, err := menuIcon(app, icon)
	if err != nil {
		return err
	}
	defer closeMenuIcon(native)
	return doMain(h, func(i *menuInner) error {
		item := i.native.(nativeIconItem)
		if template && i.system.targetOS() == muda.TargetOSMacOS {
			return item.SetIconTemplated(native)
		}
		return item.SetIcon(native)
	})
}

func setItemNativeIcon(h *menuHandle, icon *NativeIcon) error {
	if h.inner != nil && h.inner.system.targetOS() != muda.TargetOSMacOS {
		return nil
	}
	return doMain(h, func(i *menuInner) error { return i.native.(nativeIconItem).SetNativeIcon(icon.inner()) })
}

// SetIcon changes this menu item icon or removes it.
func (m *IconMenuItem) SetIcon(icon *image.Image) error {
	return setItemIcon(&m.menuHandle, icon, false)
}

// SetIconTemplated replaces the icon and enables template drawing on macOS.
func (m *IconMenuItem) SetIconTemplated(icon *image.Image) error {
	return setItemIcon(&m.menuHandle, icon, true)
}

// IconIsTemplate reports whether macOS template drawing was requested.
func (m *IconMenuItem) IconIsTemplate() (bool, error) { return itemIconIsTemplate(&m.menuHandle) }

// SetNativeIcon changes this menu item icon to a native image or removes it. It does nothing on Windows and
// Linux.
func (m *IconMenuItem) SetNativeIcon(icon *NativeIcon) error {
	return setItemNativeIcon(&m.menuHandle, icon)
}
