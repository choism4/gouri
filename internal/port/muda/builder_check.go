// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/builders/check.rs.

package muda

// CheckMenuItemBuilder is a builder for CheckMenuItem.
type CheckMenuItemBuilder struct {
	text        string
	enabled     bool
	checked     bool
	accelerator *MenuAccelerator
	id          *MenuId
	styledText  []StyledTextPart
}

// NewCheckMenuItemBuilder returns a CheckMenuItemBuilder with default values
// (enabled=true, checked=false, empty text).
func NewCheckMenuItemBuilder() *CheckMenuItemBuilder {
	return &CheckMenuItemBuilder{enabled: true}
}

// ID sets the check menu item id.
func (b *CheckMenuItemBuilder) ID(id MenuId) *CheckMenuItemBuilder {
	cp := id
	b.id = &cp
	return b
}

// Text sets the check menu item text.
func (b *CheckMenuItemBuilder) Text(text string) *CheckMenuItemBuilder {
	b.text = text
	return b
}

// Enabled enables or disables this check menu item.
func (b *CheckMenuItemBuilder) Enabled(enabled bool) *CheckMenuItemBuilder {
	b.enabled = enabled
	return b
}

// Checked checks or unchecks this check menu item.
func (b *CheckMenuItemBuilder) Checked(checked bool) *CheckMenuItemBuilder {
	b.checked = checked
	return b
}

// Accelerator sets a physical accelerator (overriding any KeyAccelerator).
func (b *CheckMenuItemBuilder) Accelerator(accelerator *Accelerator) *CheckMenuItemBuilder {
	if accelerator == nil {
		b.accelerator = nil
		return b
	}
	cp := *accelerator
	b.accelerator = &MenuAccelerator{Physical: &cp}
	return b
}

// AcceleratorString parses accelerator for os and sets a physical accelerator.
func (b *CheckMenuItemBuilder) AcceleratorString(os TargetOS, accelerator string) (*CheckMenuItemBuilder, error) {
	acc, err := ParseAcceleratorFor(accelerator, os)
	if err != nil {
		return nil, err
	}
	return b.Accelerator(&acc), nil
}

// KeyAccelerator sets a logical KeyAccelerator (overriding any Accelerator).
func (b *CheckMenuItemBuilder) KeyAccelerator(accelerator *KeyAccelerator) *CheckMenuItemBuilder {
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
func (b *CheckMenuItemBuilder) KeyAcceleratorString(os TargetOS, accelerator string) (*CheckMenuItemBuilder, error) {
	acc, err := ParseKeyAcceleratorFor(accelerator, os)
	if err != nil {
		return nil, err
	}
	return b.KeyAccelerator(&acc), nil
}

// StyledText sets the menu item label as styled text parts (copied),
// overriding any text set with Text.
func (b *CheckMenuItemBuilder) StyledText(parts []StyledTextPart) *CheckMenuItemBuilder {
	b.styledText = append([]StyledTextPart(nil), parts...)
	if parts != nil && b.styledText == nil {
		b.styledText = []StyledTextPart{}
	}
	return b
}

// Build constructs the CheckMenuItem using backend.
// Matches upstream CheckMenuItemBuilder::build by ignoring SetAccelerator errors.
func (b *CheckMenuItemBuilder) Build(backend PlatformBackend) *CheckMenuItem {
	var item *CheckMenuItem
	if b.id != nil {
		item = NewCheckMenuItemWithID(backend, *b.id, b.text, b.enabled, b.checked, nil)
	} else {
		item = NewCheckMenuItem(backend, b.text, b.enabled, b.checked, nil)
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
