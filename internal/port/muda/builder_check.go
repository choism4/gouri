// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/builders/check.rs.

package muda

// CheckMenuItemBuilder is a builder for a CheckMenuItem.
type CheckMenuItemBuilder struct {
	text        string
	enabled     bool
	id          *MenuId
	checked     bool
	accelerator *MenuAccelerator
	styledText  []StyledTextPart
}

// NewCheckMenuItemBuilder returns a builder for an enabled check menu item without text.
func NewCheckMenuItemBuilder() *CheckMenuItemBuilder {
	return &CheckMenuItemBuilder{enabled: true}
}

// ID sets the identifier. Without it the item gets a new one.
func (b *CheckMenuItemBuilder) ID(id MenuId) *CheckMenuItemBuilder {
	b.id = &id
	return b
}

// Text sets the text.
func (b *CheckMenuItemBuilder) Text(text string) *CheckMenuItemBuilder {
	b.text = text
	return b
}

// Enabled enables or disables the check menu item.
func (b *CheckMenuItemBuilder) Enabled(enabled bool) *CheckMenuItemBuilder {
	b.enabled = enabled
	return b
}

// Checked checks or unchecks the check menu item.
func (b *CheckMenuItemBuilder) Checked(checked bool) *CheckMenuItemBuilder {
	b.checked = checked
	return b
}

// Accelerator sets an accelerator or, with nil, removes it, whichever kind it had.
func (b *CheckMenuItemBuilder) Accelerator(accelerator *Accelerator) *CheckMenuItemBuilder {
	b.accelerator = physicalAccelerator(accelerator)
	return b
}

// AcceleratorString is Accelerator for a string. An error closes the builder.
func (b *CheckMenuItemBuilder) AcceleratorString(os TargetOS, accelerator string) (*CheckMenuItemBuilder, error) {
	parsed, err := ParseAcceleratorFor(accelerator, os)
	if err != nil {
		b.Close()
		return nil, err
	}
	return b.Accelerator(&parsed), nil
}

// KeyAccelerator sets an accelerator with a logical key or, with nil, removes it, whichever kind it had.
func (b *CheckMenuItemBuilder) KeyAccelerator(accelerator *KeyAccelerator) *CheckMenuItemBuilder {
	b.accelerator = logicalAccelerator(accelerator)
	return b
}

// KeyAcceleratorString is KeyAccelerator for a string. An error closes the builder.
func (b *CheckMenuItemBuilder) KeyAcceleratorString(os TargetOS, accelerator string) (*CheckMenuItemBuilder, error) {
	parsed, err := ParseKeyAcceleratorFor(accelerator, os)
	if err != nil {
		b.Close()
		return nil, err
	}
	return b.KeyAccelerator(&parsed), nil
}

// StyledText sets the text in parts, each with its own style. It replaces Text.
func (b *CheckMenuItemBuilder) StyledText(parts []StyledTextPart) *CheckMenuItemBuilder {
	_, b.styledText = styledText(parts)
	return b
}

// Clone returns an independent builder with the same values.
func (b *CheckMenuItemBuilder) Clone() *CheckMenuItemBuilder {
	out := *b
	return &out
}

// Close gives up a builder that will not be built. Afterwards it is as new.
func (b *CheckMenuItemBuilder) Close() {
	*b = *NewCheckMenuItemBuilder()
}

// Build creates the item. Like Close, it leaves the builder as new, because upstream consumes it. An
// accelerator the platform refuses is not an error, as in upstream.
func (b *CheckMenuItemBuilder) Build(backend PlatformBackend) *CheckMenuItem {
	defer b.Close()
	item := newCheckMenuItemInner(backend, b.id, b.text, b.enabled, b.checked, nil)
	if b.accelerator != nil {
		_ = item.setAcceleratorInner(b.accelerator)
	}
	if b.styledText != nil {
		_ = item.SetStyledText(b.styledText) // nobody else has the item yet
	}
	return item
}
