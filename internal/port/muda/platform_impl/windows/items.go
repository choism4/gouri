// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0: the functions that src/items/menu.rs, src/items/submenu.rs,
// src/context_menu.rs and src/icon.rs have on Windows only. They are methods upstream; the package of
// those types does not know this one, so here they are functions.
//
// All of them belong to the thread that made the menu. A closed menu gives muda.ErrClosed, and one that is
// being changed muda.ErrBusy, where upstream panics: windows get messages inside of these calls, and a
// handler can call back. Without an error to return it is the zero value.

package windows

import (
	"errors"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
)

// ErrNotAWindowOfThisThread means that Windows refused to put a subclass on the window: it is gone or
// belongs to another thread. Upstream ignores that and shows a menu whose items do nothing.
var ErrNotAWindowOfThisThread = errors.New("The window is gone or belongs to another thread")

// withMenu calls fn with the native menu, which stays alive until fn returns. It is platform.borrow().
func withMenu(menu *muda.Menu, fn func(*PlatformMenu) error) error {
	return during(menu.WithPlatform, fn)
}

// withMenuMut is withMenu for platform.borrow_mut().
func withMenuMut(menu *muda.Menu, fn func(*PlatformMenu) error) error {
	return during(menu.WithPlatformMut, fn)
}

func during(borrow func(func(muda.PlatformContainer)) error, fn func(*PlatformMenu) error) error {
	var err error
	if refused := borrow(func(c muda.PlatformContainer) { err = fn(c.(*PlatformMenu)) }); refused != nil {
		return refused
	}
	return err
}

// contextMenu is what menus and submenus can do as a ContextMenu.
type contextMenu interface {
	Hpopupmenu() HMENU
	ShowContextMenu(w *window, position dpi.Position) (muda.PlatformItemRef, bool)
	AttachMenuSubclassForHwnd(hwnd HWND)
	DetachMenuSubclassFromHwnd(hwnd HWND)
	system() Sys
}

func withContextMenu(menu muda.ContextMenu, fn func(contextMenu)) {
	_ = menu.WithPlatform(func(c muda.PlatformContainer) { fn(c.(contextMenu)) })
}

// InitForHwnd is Menu::init_for_hwnd: it adds the menu to a window. The message loop has to call
// TranslateAcceleratorW with Haccel for the accelerators to work.
func InitForHwnd(menu *muda.Menu, hwnd HWND) error {
	return withMenuMut(menu, func(m *PlatformMenu) error { return m.InitForHwnd(hwnd) })
}

// InitForHwndWithTheme is Menu::init_for_hwnd_with_theme. The theme is that of the menu bar only.
func InitForHwndWithTheme(menu *muda.Menu, hwnd HWND, theme muda.MenuTheme) error {
	return withMenuMut(menu, func(m *PlatformMenu) error { return m.InitForHwndWithTheme(hwnd, theme) })
}

// SetThemeForHwnd is Menu::set_theme_for_hwnd.
func SetThemeForHwnd(menu *muda.Menu, hwnd HWND, theme muda.MenuTheme) error {
	return withMenu(menu, func(m *PlatformMenu) error { return m.SetThemeForHwnd(hwnd, theme) })
}

// Haccel is Menu::haccel. It is 0 if no item has an accelerator, and changes with them.
func Haccel(menu *muda.Menu) (table HACCEL) {
	_ = withMenu(menu, func(m *PlatformMenu) error { table = m.Haccel(); return nil })
	return table
}

// RemoveForHwnd is Menu::remove_for_hwnd.
func RemoveForHwnd(menu *muda.Menu, hwnd HWND) error {
	return withMenuMut(menu, func(m *PlatformMenu) error { return m.RemoveForHwnd(hwnd) })
}

// HideForHwnd is Menu::hide_for_hwnd.
func HideForHwnd(menu *muda.Menu, hwnd HWND) error {
	return withMenu(menu, func(m *PlatformMenu) error { return m.HideForHwnd(hwnd) })
}

// ShowForHwnd is Menu::show_for_hwnd.
func ShowForHwnd(menu *muda.Menu, hwnd HWND) error {
	return withMenu(menu, func(m *PlatformMenu) error { return m.ShowForHwnd(hwnd) })
}

// IsVisibleOnHwnd is Menu::is_visible_on_hwnd.
func IsVisibleOnHwnd(menu *muda.Menu, hwnd HWND) (visible bool) {
	_ = withMenu(menu, func(m *PlatformMenu) error { visible = m.IsVisibleOnHwnd(hwnd); return nil })
	return visible
}

// Hpopupmenu is ContextMenu::hpopupmenu. The handle is valid until the menu is closed.
func Hpopupmenu(menu muda.ContextMenu) (popup HMENU) {
	withContextMenu(menu, func(c contextMenu) { popup = c.Hpopupmenu() })
	return popup
}

// ShowContextMenuForHwnd is ContextMenu::show_context_menu_for_hwnd. position is relative to the client
// area, and nil is where the cursor is. It returns when the menu is closed again: true if an item was
// selected. Windows dispatches messages meanwhile.
func ShowContextMenuForHwnd(menu muda.ContextMenu, hwnd HWND, position dpi.Position) (selected bool) {
	var w *window
	var item muda.PlatformItemRef
	withContextMenu(menu, func(c contextMenu) {
		// TrackPopupMenu refuses a window that cannot be watched.
		if w = watch(c.system(), hwnd); w != nil {
			item, selected = c.ShowContextMenu(w, position)
		}
	})
	if w == nil {
		return false
	}
	defer w.release()
	// The menu is free again, so a handler may change or close it.
	return dispatchSelection(w, item, selected)
}

// AttachMenuSubclassForHwnd is ContextMenu::attach_menu_subclass_for_hwnd: clicks on the menu that
// reach the window become events. It is for a menu that something else shows, such as a tray icon.
func AttachMenuSubclassForHwnd(menu muda.ContextMenu, hwnd HWND) {
	withContextMenu(menu, func(c contextMenu) { c.AttachMenuSubclassForHwnd(hwnd) })
}

// DetachMenuSubclassFromHwnd is ContextMenu::detach_menu_subclass_from_hwnd.
func DetachMenuSubclassFromHwnd(menu muda.ContextMenu, hwnd HWND) {
	withContextMenu(menu, func(c contextMenu) { c.DetachMenuSubclassFromHwnd(hwnd) })
}

// IconFromPath is Icon::from_path. size is width and height, nil for the default. The file may have
// another size; then Windows scales.
func (b *Backend) IconFromPath(path string, size *[2]uint32) (muda.Icon, muda.BadIcon) {
	return newIcon(iconFromPath(b.sys, path, size))
}

// IconFromResource is Icon::from_resource, for an icon in the program file.
func (b *Backend) IconFromResource(ordinal uint16, size *[2]uint32) (muda.Icon, muda.BadIcon) {
	return newIcon(iconFromResource(b.sys, ordinal, size))
}

func newIcon(inner muda.PlatformIcon, err muda.BadIcon) (muda.Icon, muda.BadIcon) {
	if err != nil {
		return muda.Icon{}, err
	}
	return muda.NewIcon(inner, nil), nil
}
