// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/normal.rs.

package tauri

import "github.com/choism4/gouri/internal/port/muda"

// Predefined items have a label but no enabled setter. Submenus also support
// enablement, and normal, check and icon items add accelerators.
type nativeLabel interface {
	nativeMenuObject
	Text() string
	SetText(string) error
}

type nativeText interface {
	nativeLabel
	IsEnabled() bool
	SetEnabled(bool) error
}

type nativeTextItem interface {
	nativeText
	SetAccelerator(*muda.Accelerator) error
}

func itemText(h *menuHandle) (string, error) {
	return onMain(h, func(i *menuInner) string { return i.native.(nativeLabel).Text() })
}

func setItemText(h *menuHandle, text string) error {
	return doMain(h, func(i *menuInner) error { return i.native.(nativeLabel).SetText(text) })
}

func itemEnabled(h *menuHandle) (bool, error) {
	return onMain(h, func(i *menuInner) bool { return i.native.(nativeText).IsEnabled() })
}

func setItemEnabled(h *menuHandle, enabled bool) error {
	return doMain(h, func(i *menuInner) error { return i.native.(nativeText).SetEnabled(enabled) })
}

// textItem has the methods that normal.rs, check.rs and icon.rs all have.
type textItem struct{ menuHandle }

// Text gets the text for this menu item.
func (m *textItem) Text() (string, error) { return itemText(&m.menuHandle) }

// SetText sets the text for this menu item. text could optionally contain an & before a character to assign
// this character as the mnemonic for this menu item. To display a & without assigning a mnemonic, use &&.
func (m *textItem) SetText(text string) error { return setItemText(&m.menuHandle, text) }

// IsEnabled gets whether this menu item is enabled or not.
func (m *textItem) IsEnabled() (bool, error) { return itemEnabled(&m.menuHandle) }

// SetEnabled enables or disables this menu item.
func (m *textItem) SetEnabled(enabled bool) error { return setItemEnabled(&m.menuHandle, enabled) }

// SetAccelerator sets this menu item accelerator. As upstream one that cannot be parsed is none.
func (m *textItem) SetAccelerator(accelerator *string) error {
	return doMain(&m.menuHandle, func(i *menuInner) error {
		return i.native.(nativeTextItem).SetAccelerator(parseAccelerator(i.system, accelerator))
	})
}

// NewMenuItem creates a new menu item.
func NewMenuItem(manager Manager, text string, enabled bool, accelerator *string) (*MenuItem, error) {
	return newMenuItem(manager, nil, text, enabled, accelerator)
}

// NewMenuItemWithID creates a new menu item with the specified id.
// The adapter can release its click handler when the last owner closes the item.
func NewMenuItemWithID(manager Manager, id, text string, enabled bool, accelerator *string, dropped ...func(string)) (*MenuItem, error) {
	item, err := newMenuItem(manager, &id, text, enabled, accelerator)
	if err == nil {
		item.inner.dropped = dropped
	}
	return item, err
}

func newMenuItem(manager Manager, id *string, text string, enabled bool, accelerator *string) (*MenuItem, error) {
	m := new(MenuItem)
	err := newOnMain(&m.menuHandle, manager, func(system menuSystem) (*muda.MenuItem, error) {
		a := parseAccelerator(system, accelerator)
		if id == nil {
			return muda.NewMenuItem(system, text, enabled, a), nil
		}
		return muda.NewMenuItemWithID(system, muda.NewMenuId(*id), text, enabled, a), nil
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}
