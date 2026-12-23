// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/context_menu.rs.
//
// Upstream quirk preserved: ContextMenu::as_submenu_unchecked at line 151
// returns &Menu and calls self.as_menu().expect("Not a Submenu") instead of
// self.as_submenu(). AsSubmenuUnchecked preserves that exact behavior while
// returning an error instead of panicking.

package muda

import "errors"

// ContextMenu is implemented by *Menu and *Submenu. Upstream also has the functions that show the menu
// on one system each; those are left to the platform slices, which find the native menu with WithPlatform
// and the children GTK asks for with Items.
type ContextMenu interface {
	// AsMenu and AsSubmenu return the menu itself, not another owner.
	AsMenu() (*Menu, bool)
	AsSubmenu() (*Submenu, bool)
	// SnapshotHandle returns a view of the menu for other goroutines, to be closed.
	SnapshotHandle() MenuSnapshotHandle
	// Items returns the items, each to be closed.
	Items() []MenuItemKind
	// WithPlatform calls fn with the native menu, which stays alive until fn returns and cannot be changed
	// until then. See Menu.WithPlatform.
	WithPlatform(fn func(PlatformContainer)) error
	// CloneContextMenu returns another owner, or nil if this one is closed.
	CloneContextMenu() ContextMenu
	Close()
}

// ContextMenuAsMenuUnchecked returns *Menu or an error where upstream panics.
func ContextMenuAsMenuUnchecked(cm ContextMenu) (*Menu, error) {
	if m, ok := cm.AsMenu(); ok {
		return m, nil
	}
	return nil, errors.New("Not a Menu")
}

// ContextMenuAsSubmenuUnchecked matches upstream ContextMenu::as_submenu_unchecked
// (src/context_menu.rs:151), which calls AsMenu() and returns an error with
// message "Not a Submenu" where upstream panics.
func ContextMenuAsSubmenuUnchecked(cm ContextMenu) (*Menu, error) {
	if m, ok := cm.AsMenu(); ok {
		return m, nil
	}
	return nil, errors.New("Not a Submenu")
}
