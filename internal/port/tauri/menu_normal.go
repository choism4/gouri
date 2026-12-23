// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/normal.rs.

package tauri

import "github.com/choism4/gouri/internal/port/muda"

// nativeText and nativeTextItem are what the native items have in common.
type nativeText interface {
	nativeMenuObject
	Text() string
	SetText(string) error
	IsEnabled() bool
	SetEnabled(bool) error
}

type nativeTextItem interface {
	nativeText
	SetAccelerator(*muda.Accelerator) error
}

func itemText[N interface {
	nativeMenuObject
	Text() string
}](h *menuHandle[N]) (string, error) {
	return onMain(h, func(i *menuInner[N]) string { return i.native.Text() })
}

func setItemText[N interface {
	nativeMenuObject
	SetText(string) error
}](h *menuHandle[N], text string) error {
	return doMain(h, func(i *menuInner[N]) error { return i.native.SetText(text) })
}

func itemEnabled[N nativeText](h *menuHandle[N]) (bool, error) {
	return onMain(h, func(i *menuInner[N]) bool { return i.native.IsEnabled() })
}

func setItemEnabled[N nativeText](h *menuHandle[N], enabled bool) error {
	return doMain(h, func(i *menuInner[N]) error { return i.native.SetEnabled(enabled) })
}

// textItem has the methods that normal.rs, check.rs and icon.rs all have.
type textItem[N nativeTextItem] struct{ menuHandle[N] }

// Text gets the text for this menu item.
func (m *textItem[N]) Text() (string, error) { return itemText(&m.menuHandle) }

// SetText sets the text for this menu item. text could optionally contain an & before a character to assign
// this character as the mnemonic for this menu item. To display a & without assigning a mnemonic, use &&.
func (m *textItem[N]) SetText(text string) error { return setItemText(&m.menuHandle, text) }

// IsEnabled gets whether this menu item is enabled or not.
func (m *textItem[N]) IsEnabled() (bool, error) { return itemEnabled(&m.menuHandle) }

// SetEnabled enables or disables this menu item.
func (m *textItem[N]) SetEnabled(enabled bool) error { return setItemEnabled(&m.menuHandle, enabled) }

// SetAccelerator sets this menu item accelerator. As upstream one that cannot be parsed is none.
func (m *textItem[N]) SetAccelerator(accelerator *string) error {
	return doMain(&m.menuHandle, func(i *menuInner[N]) error {
		return i.native.SetAccelerator(parseAccelerator(i.system, accelerator))
	})
}

// NewMenuItem creates a new menu item.
func NewMenuItem(manager Manager, text string, enabled bool, accelerator *string) (*MenuItem, error) {
	return newMenuItem(manager, nil, text, enabled, accelerator)
}

// NewMenuItemWithID creates a new menu item with the specified id.
func NewMenuItemWithID(manager Manager, id, text string, enabled bool, accelerator *string) (*MenuItem, error) {
	return newMenuItem(manager, &id, text, enabled, accelerator)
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
