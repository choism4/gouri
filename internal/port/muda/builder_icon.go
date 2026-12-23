// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/builders/icon.rs.

package muda

// IconMenuItemBuilder is a builder for an IconMenuItem. It owns its icon; see AboutMetadataBuilder.
type IconMenuItemBuilder struct {
	text        string
	enabled     bool
	id          *MenuId
	accelerator *MenuAccelerator
	// icon is icon or native_icon of upstream, which are never both set.
	icon       *IconType
	styledText []StyledTextPart
}

// NewIconMenuItemBuilder returns a builder for an enabled icon menu item without text.
func NewIconMenuItemBuilder() *IconMenuItemBuilder {
	return &IconMenuItemBuilder{enabled: true}
}

// ID sets the identifier. Without it the item gets a new one.
func (b *IconMenuItemBuilder) ID(id MenuId) *IconMenuItemBuilder {
	b.id = &id
	return b
}

// Text sets the text.
func (b *IconMenuItemBuilder) Text(text string) *IconMenuItemBuilder {
	b.text = text
	return b
}

// Enabled enables or disables the icon menu item.
func (b *IconMenuItemBuilder) Enabled(enabled bool) *IconMenuItemBuilder {
	b.enabled = enabled
	return b
}

// Accelerator sets an accelerator or, with nil, removes it, whichever kind it had.
func (b *IconMenuItemBuilder) Accelerator(accelerator *Accelerator) *IconMenuItemBuilder {
	b.accelerator = physicalAccelerator(accelerator)
	return b
}

// AcceleratorString is Accelerator for a string. An error closes the builder.
func (b *IconMenuItemBuilder) AcceleratorString(os TargetOS, accelerator string) (*IconMenuItemBuilder, error) {
	parsed, err := ParseAcceleratorFor(accelerator, os)
	if err != nil {
		b.Close()
		return nil, err
	}
	return b.Accelerator(&parsed), nil
}

// KeyAccelerator sets an accelerator with a logical key or, with nil, removes it, whichever kind it had.
func (b *IconMenuItemBuilder) KeyAccelerator(accelerator *KeyAccelerator) *IconMenuItemBuilder {
	b.accelerator = logicalAccelerator(accelerator)
	return b
}

// KeyAcceleratorString is KeyAccelerator for a string. An error closes the builder.
func (b *IconMenuItemBuilder) KeyAcceleratorString(os TargetOS, accelerator string) (*IconMenuItemBuilder, error) {
	parsed, err := ParseKeyAcceleratorFor(accelerator, os)
	if err != nil {
		b.Close()
		return nil, err
	}
	return b.KeyAccelerator(&parsed), nil
}

// StyledText sets the text in parts, each with its own style. It replaces Text.
func (b *IconMenuItemBuilder) StyledText(parts []StyledTextPart) *IconMenuItemBuilder {
	_, b.styledText = styledText(parts)
	return b
}

// Icon sets the icon or, with nil, removes the icon, also a native one. The builder becomes another owner of icon.
func (b *IconMenuItemBuilder) Icon(icon *Icon) *IconMenuItemBuilder {
	return b.setIcon(customIcon(icon))
}

// NativeIcon sets a native icon or, with nil, removes the icon, also a custom one.
func (b *IconMenuItemBuilder) NativeIcon(icon *NativeIconValue) *IconMenuItemBuilder {
	return b.setIcon(nativeIcon(icon))
}

func (b *IconMenuItemBuilder) setIcon(icon *IconType) *IconMenuItemBuilder {
	b.icon.Close()
	b.icon = icon
	return b
}

// Clone returns an independent builder with the same values.
func (b *IconMenuItemBuilder) Clone() *IconMenuItemBuilder {
	out := *b
	out.icon = b.icon.Clone()
	return &out
}

// Close gives up a builder that will not be built. Afterwards it is as new.
func (b *IconMenuItemBuilder) Close() {
	b.icon.Close()
	*b = *NewIconMenuItemBuilder()
}

// Build creates the item. Like Close, it leaves the builder as new, because upstream consumes it. An
// accelerator the platform refuses is not an error, as in upstream.
func (b *IconMenuItemBuilder) Build(backend PlatformBackend) *IconMenuItem {
	defer b.Close()
	item := newIconMenuItemInner(backend, b.id, b.text, b.enabled, b.icon.Clone(), nil)
	if b.accelerator != nil {
		_ = item.setAcceleratorInner(b.accelerator)
	}
	if b.styledText != nil {
		_ = item.SetStyledText(b.styledText) // nobody else has the item yet
	}
	return item
}
