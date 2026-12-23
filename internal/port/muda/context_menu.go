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

// ContextMenu is implemented by *Menu and *Submenu.
type ContextMenu interface {
	AsMenu() (*Menu, bool)
	AsSubmenu() (*Submenu, bool)
	SnapshotHandle() MenuSnapshotHandle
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
