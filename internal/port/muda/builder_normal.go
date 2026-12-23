// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/builders/normal.rs.

package muda

// MenuItemBuilder is a builder for MenuItem.
type MenuItemBuilder struct {
	text        string
	enabled     bool
	id          *MenuId
	accelerator *MenuAccelerator
	styledText  []StyledTextPart
}

// NewMenuItemBuilder returns a MenuItemBuilder with default values
// (enabled=true, empty text).
func NewMenuItemBuilder() *MenuItemBuilder {
	return &MenuItemBuilder{enabled: true}
}

// ID sets the menu item id.
func (b *MenuItemBuilder) ID(id MenuId) *MenuItemBuilder {
	cp := id
	b.id = &cp
	return b
}

// Text sets the menu item text.
func (b *MenuItemBuilder) Text(text string) *MenuItemBuilder {
	b.text = text
	return b
}

// Enabled enables or disables this menu item.
func (b *MenuItemBuilder) Enabled(enabled bool) *MenuItemBuilder {
	b.enabled = enabled
	return b
}

// Accelerator sets a physical accelerator (overriding any KeyAccelerator).
func (b *MenuItemBuilder) Accelerator(accelerator *Accelerator) *MenuItemBuilder {
	if accelerator == nil {
		b.accelerator = nil
		return b
	}
	cp := *accelerator
	b.accelerator = &MenuAccelerator{Physical: &cp}
	return b
}

// AcceleratorString parses accelerator for os and sets a physical accelerator.
func (b *MenuItemBuilder) AcceleratorString(os TargetOS, accelerator string) (*MenuItemBuilder, error) {
	acc, err := ParseAcceleratorFor(accelerator, os)
	if err != nil {
		return nil, err
	}
	return b.Accelerator(&acc), nil
}

// KeyAccelerator sets a logical KeyAccelerator (overriding any Accelerator).
func (b *MenuItemBuilder) KeyAccelerator(accelerator *KeyAccelerator) *MenuItemBuilder {
	if accelerator == nil {
		b.accelerator = nil
		return b
	}
	cp := *accelerator
	b.accelerator = &MenuAccelerator{Logical: &cp}
	return b
}

// KeyAcceleratorString parses accelerator for os and sets a logical
// KeyAccelerator.
func (b *MenuItemBuilder) KeyAcceleratorString(os TargetOS, accelerator string) (*MenuItemBuilder, error) {
	acc, err := ParseKeyAcceleratorFor(accelerator, os)
	if err != nil {
		return nil, err
	}
	return b.KeyAccelerator(&acc), nil
}

// StyledText sets the menu item label as styled text parts (copied),
// overriding any text set with Text.
func (b *MenuItemBuilder) StyledText(parts []StyledTextPart) *MenuItemBuilder {
	b.styledText = append([]StyledTextPart(nil), parts...)
	if parts != nil && b.styledText == nil {
		b.styledText = []StyledTextPart{}
	}
	return b
}

// Build constructs the MenuItem using backend.
// Matches upstream MenuItemBuilder::build by ignoring SetAccelerator errors.
func (b *MenuItemBuilder) Build(backend PlatformBackend) *MenuItem {
	var item *MenuItem
	if b.id != nil {
		item = NewMenuItemWithID(backend, *b.id, b.text, b.enabled, nil)
	} else {
		item = NewMenuItem(backend, b.text, b.enabled, nil)
	}

	if b.accelerator != nil {
		if b.accelerator.Physical != nil {
			_ = item.SetAccelerator(b.accelerator.Physical)
		} else if b.accelerator.Logical != nil {
			_ = item.SetKeyAccelerator(b.accelerator.Logical)
		}
	}

	if b.styledText != nil {
		item.SetStyledText(b.styledText)
	}

	return item
}
