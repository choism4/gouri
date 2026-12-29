// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/builders/icon.rs.

package tauri

import "github.com/choism4/gouri/internal/port/tauri/image"

// IconMenuItemBuilder is a builder type for IconMenuItem. It is a value: a setter returns a changed copy.
type IconMenuItemBuilder struct {
	id          *string
	text        string
	enabled     bool
	icon        *image.Image
	nativeIcon  *NativeIcon
	accelerator *string
	handler     func(*IconMenuItem, MenuEvent)
}

// NewIconMenuItemBuilder creates a new menu item builder.
func NewIconMenuItemBuilder(text string) IconMenuItemBuilder {
	return IconMenuItemBuilder{text: text, enabled: true}
}

// NewIconMenuItemBuilderWithID creates a new menu item builder with the specified id.
func NewIconMenuItemBuilderWithID(id, text string) IconMenuItemBuilder {
	return NewIconMenuItemBuilder(text).ID(id)
}

// ID sets the id for this menu item.
func (b IconMenuItemBuilder) ID(id string) IconMenuItemBuilder { b.id = &id; return b }

// Enabled sets the enabled state for this menu item.
func (b IconMenuItemBuilder) Enabled(enabled bool) IconMenuItemBuilder { b.enabled = enabled; return b }

// Accelerator sets the accelerator for this menu item.
func (b IconMenuItemBuilder) Accelerator(accelerator string) IconMenuItemBuilder {
	b.accelerator = &accelerator
	return b
}

// Icon sets the icon for this menu item, instead of a native icon.
func (b IconMenuItemBuilder) Icon(icon image.Image) IconMenuItemBuilder {
	b.icon, b.nativeIcon = &icon, nil
	return b
}

// NativeIcon sets a native icon for this menu item, instead of an icon.
func (b IconMenuItemBuilder) NativeIcon(icon NativeIcon) IconMenuItemBuilder {
	b.icon, b.nativeIcon = nil, &icon
	return b
}

// Handler sets this item's activation callback. The last registration
// for an ID wins. Clone the borrowed item to keep it after the call.
func (b IconMenuItemBuilder) Handler(fn func(*IconMenuItem, MenuEvent)) IconMenuItemBuilder {
	b.handler = fn
	return b
}

// Build builds the menu item.
func (b IconMenuItemBuilder) Build(manager Manager) (*IconMenuItem, error) {
	var item *IconMenuItem
	var err error
	if b.icon != nil {
		item, err = newIconMenuItem(manager, b.id, b.text, b.enabled, b.icon, b.accelerator)
	} else {
		item, err = newNativeIconMenuItem(manager, b.id, b.text, b.enabled, b.nativeIcon, b.accelerator)
	}
	if err == nil {
		registerMenuItemHandler(item, b.handler)
	}
	return item, err
}
