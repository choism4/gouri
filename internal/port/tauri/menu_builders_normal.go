// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/builders/normal.rs.

package tauri

// MenuItemBuilder is a builder type for MenuItem. It is a value: a setter returns a changed copy.
type MenuItemBuilder struct {
	id          *string
	text        string
	enabled     bool
	accelerator *string
	handler     func(*MenuItem, MenuEvent)
}

// NewMenuItemBuilder creates a new menu item builder.
func NewMenuItemBuilder(text string) MenuItemBuilder {
	return MenuItemBuilder{text: text, enabled: true}
}

// NewMenuItemBuilderWithID creates a new menu item builder with the specified id.
func NewMenuItemBuilderWithID(id, text string) MenuItemBuilder {
	return NewMenuItemBuilder(text).ID(id)
}

// ID sets the id for this menu item.
func (b MenuItemBuilder) ID(id string) MenuItemBuilder { b.id = &id; return b }

// Enabled sets the enabled state for this menu item.
func (b MenuItemBuilder) Enabled(enabled bool) MenuItemBuilder { b.enabled = enabled; return b }

// Accelerator sets the accelerator for this menu item.
func (b MenuItemBuilder) Accelerator(accelerator string) MenuItemBuilder {
	b.accelerator = &accelerator
	return b
}

// Handler sets this item's activation callback. The last registration
// for an ID wins. Clone the borrowed item to keep it after the call.
func (b MenuItemBuilder) Handler(fn func(*MenuItem, MenuEvent)) MenuItemBuilder {
	b.handler = fn
	return b
}

// Build builds the menu item.
func (b MenuItemBuilder) Build(manager Manager) (*MenuItem, error) {
	item, err := newMenuItem(manager, b.id, b.text, b.enabled, b.accelerator)
	if err == nil {
		registerMenuItemHandler(item, b.handler)
	}
	return item, err
}
