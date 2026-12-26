// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/check.rs.

package tauri

import "github.com/choism4/gouri/internal/port/muda"

// NewCheckMenuItem creates a new menu item.
func NewCheckMenuItem(manager Manager, text string, enabled, checked bool, accelerator *string) (*CheckMenuItem, error) {
	return newCheckMenuItem(manager, nil, text, enabled, checked, accelerator)
}

// NewCheckMenuItemWithID creates a new menu item with the specified id.
// The adapter can release its click handler when the last owner closes the item.
func NewCheckMenuItemWithID(manager Manager, id, text string, enabled, checked bool, accelerator *string, dropped ...func(string)) (*CheckMenuItem, error) {
	item, err := newCheckMenuItem(manager, &id, text, enabled, checked, accelerator)
	if err == nil {
		item.inner.dropped = dropped
	}
	return item, err
}

func newCheckMenuItem(manager Manager, id *string, text string, enabled, checked bool, accelerator *string) (*CheckMenuItem, error) {
	m := new(CheckMenuItem)
	err := newOnMain(&m.menuHandle, manager, func(system menuSystem) (*muda.CheckMenuItem, error) {
		a := parseAccelerator(system, accelerator)
		if id == nil {
			return muda.NewCheckMenuItem(system, text, enabled, checked, a), nil
		}
		return muda.NewCheckMenuItemWithID(system, muda.NewMenuId(*id), text, enabled, checked, a), nil
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// IsChecked gets whether this check menu item is checked or not.
func (m *CheckMenuItem) IsChecked() (bool, error) {
	return onMain(&m.menuHandle, func(i *menuInner) bool { return i.native.(*muda.CheckMenuItem).IsChecked() })
}

// SetChecked checks or unchecks this check menu item.
func (m *CheckMenuItem) SetChecked(checked bool) error {
	return doMain(&m.menuHandle, func(i *menuInner) error { return i.native.(*muda.CheckMenuItem).SetChecked(checked) })
}
