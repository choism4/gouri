// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/builders/check.rs.

package tauri

// CheckMenuItemBuilder is a builder type for CheckMenuItem. It is a value: a setter returns a changed copy.
type CheckMenuItemBuilder struct {
	id          *string
	text        string
	enabled     bool
	checked     bool
	accelerator *string
}

// NewCheckMenuItemBuilder creates a new menu item builder. As upstream the item is checked by default.
func NewCheckMenuItemBuilder(text string) CheckMenuItemBuilder {
	return CheckMenuItemBuilder{text: text, enabled: true, checked: true}
}

// NewCheckMenuItemBuilderWithID creates a new menu item builder with the specified id.
func NewCheckMenuItemBuilderWithID(id, text string) CheckMenuItemBuilder {
	return NewCheckMenuItemBuilder(text).ID(id)
}

// ID sets the id for this menu item.
func (b CheckMenuItemBuilder) ID(id string) CheckMenuItemBuilder { b.id = &id; return b }

// Enabled sets the enabled state for this menu item.
func (b CheckMenuItemBuilder) Enabled(enabled bool) CheckMenuItemBuilder {
	b.enabled = enabled
	return b
}

// Checked sets the checked state for this menu item.
func (b CheckMenuItemBuilder) Checked(checked bool) CheckMenuItemBuilder {
	b.checked = checked
	return b
}

// Accelerator sets the accelerator for this menu item.
func (b CheckMenuItemBuilder) Accelerator(accelerator string) CheckMenuItemBuilder {
	b.accelerator = &accelerator
	return b
}

// Build builds the menu item.
func (b CheckMenuItemBuilder) Build(manager Manager) (*CheckMenuItem, error) {
	return newCheckMenuItem(manager, b.id, b.text, b.enabled, b.checked, b.accelerator)
}
