// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/builders/normal.rs.

package muda

// MenuItemBuilder is a builder for a MenuItem.
type MenuItemBuilder struct {
	text        string
	enabled     bool
	id          *MenuId
	accelerator *MenuAccelerator
	styledText  []StyledTextPart
}

// NewMenuItemBuilder returns a builder for an enabled menu item without text.
func NewMenuItemBuilder() *MenuItemBuilder {
	return &MenuItemBuilder{enabled: true}
}

// ID sets the identifier. Without it the item gets a new one.
func (b *MenuItemBuilder) ID(id MenuId) *MenuItemBuilder {
	b.id = &id
	return b
}

// Text sets the text.
func (b *MenuItemBuilder) Text(text string) *MenuItemBuilder {
	b.text = text
	return b
}

// Enabled enables or disables the menu item.
func (b *MenuItemBuilder) Enabled(enabled bool) *MenuItemBuilder {
	b.enabled = enabled
	return b
}

// Accelerator sets an accelerator or, with nil, removes it, whichever kind it had.
func (b *MenuItemBuilder) Accelerator(accelerator *Accelerator) *MenuItemBuilder {
	b.accelerator = physicalAccelerator(accelerator)
	return b
}

// AcceleratorString is Accelerator for a string. An error closes the builder.
func (b *MenuItemBuilder) AcceleratorString(os TargetOS, accelerator string) (*MenuItemBuilder, error) {
	parsed, err := ParseAcceleratorFor(accelerator, os)
	if err != nil {
		b.Close()
		return nil, err
	}
	return b.Accelerator(&parsed), nil
}

// KeyAccelerator sets an accelerator with a logical key or, with nil, removes it, whichever kind it had.
func (b *MenuItemBuilder) KeyAccelerator(accelerator *KeyAccelerator) *MenuItemBuilder {
	b.accelerator = logicalAccelerator(accelerator)
	return b
}

// KeyAcceleratorString is KeyAccelerator for a string. An error closes the builder.
func (b *MenuItemBuilder) KeyAcceleratorString(os TargetOS, accelerator string) (*MenuItemBuilder, error) {
	parsed, err := ParseKeyAcceleratorFor(accelerator, os)
	if err != nil {
		b.Close()
		return nil, err
	}
	return b.KeyAccelerator(&parsed), nil
}

// StyledText sets the text in parts, each with its own style. It replaces Text.
func (b *MenuItemBuilder) StyledText(parts []StyledTextPart) *MenuItemBuilder {
	_, b.styledText = styledText(parts)
	return b
}

// Clone returns an independent builder with the same values.
func (b *MenuItemBuilder) Clone() *MenuItemBuilder {
	out := *b
	return &out
}

// Close gives up a builder that will not be built. Afterwards it is as new.
func (b *MenuItemBuilder) Close() {
	*b = *NewMenuItemBuilder()
}

// Build creates the item. Like Close, it leaves the builder as new, because upstream consumes it. An
// accelerator the platform refuses is not an error, as in upstream.
func (b *MenuItemBuilder) Build(backend PlatformBackend) *MenuItem {
	defer b.Close()
	item := newMenuItemInner(backend, b.id, b.text, b.enabled, nil)
	if b.accelerator != nil {
		_ = item.setAcceleratorInner(b.accelerator)
	}
	if b.styledText != nil {
		_ = item.SetStyledText(b.styledText) // nobody else has the item yet
	}
	return item
}
