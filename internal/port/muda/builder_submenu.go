// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/builders/submenu.rs.

package muda

import (
	"fmt"
	"slices"
)

// SubmenuBuilder is a builder for a Submenu. It owns its icon; see AboutMetadataBuilder. The items are
// borrowed until Build.
type SubmenuBuilder struct {
	text    string
	enabled bool
	id      *MenuId
	items   []IsMenuItem
	// icon is icon or native_icon of upstream, which are never both set.
	icon       *IconType
	styledText []StyledTextPart
}

// String is fmt::Debug.
func (b *SubmenuBuilder) String() string {
	return fmt.Sprintf("SubmenuBuilder { text: %s, enabled: %t }", rustDebugString(b.text), b.enabled)
}

// NewSubmenuBuilder returns a builder for an enabled submenu without text.
func NewSubmenuBuilder() *SubmenuBuilder {
	return &SubmenuBuilder{enabled: true}
}

// ID sets the identifier. Without it the item gets a new one.
func (b *SubmenuBuilder) ID(id MenuId) *SubmenuBuilder {
	b.id = &id
	return b
}

// Text sets the text.
func (b *SubmenuBuilder) Text(text string) *SubmenuBuilder {
	b.text = text
	return b
}

// Enabled enables or disables the submenu.
func (b *SubmenuBuilder) Enabled(enabled bool) *SubmenuBuilder {
	b.enabled = enabled
	return b
}

// StyledText sets the text in parts, each with its own style. It replaces Text.
func (b *SubmenuBuilder) StyledText(parts []StyledTextPart) *SubmenuBuilder {
	_, b.styledText = styledText(parts)
	return b
}

// Item adds an item at the end.
func (b *SubmenuBuilder) Item(item IsMenuItem) *SubmenuBuilder {
	b.items = append(b.items, item)
	return b
}

// Items adds items at the end, in order.
func (b *SubmenuBuilder) Items(items []IsMenuItem) *SubmenuBuilder {
	b.items = append(b.items, items...)
	return b
}

// Icon sets the icon, also a native one. The builder becomes another owner of icon.
func (b *SubmenuBuilder) Icon(icon Icon) *SubmenuBuilder { return b.setIcon(customIcon(&icon)) }

// NativeIcon sets a native icon, also a custom one.
func (b *SubmenuBuilder) NativeIcon(icon NativeIconValue) *SubmenuBuilder {
	return b.setIcon(nativeIcon(&icon))
}

func (b *SubmenuBuilder) setIcon(icon *IconType) *SubmenuBuilder {
	b.icon.Close()
	b.icon = icon
	return b
}

// Clone returns an independent builder with the same values.
func (b *SubmenuBuilder) Clone() *SubmenuBuilder {
	out := *b
	out.icon = b.icon.Clone()
	out.items = slices.Clone(b.items)
	return &out
}

// Close gives up a builder that will not be built. Afterwards it is as new.
func (b *SubmenuBuilder) Close() {
	b.icon.Close()
	*b = *NewSubmenuBuilder()
}

// Build creates the submenu. Like Close, it leaves the builder as new, also if it fails, because
// upstream consumes it.
func (b *SubmenuBuilder) Build(backend PlatformBackend) (*Submenu, error) {
	defer b.Close()
	submenu, err := newSubmenuInnerWithItems(backend, b.id, b.text, b.enabled, b.items)
	if err != nil {
		return nil, err
	}
	if b.icon != nil {
		if err := submenu.setIconInner(b.icon.Clone()); err != nil {
			submenu.Close()
			return nil, err
		}
	}
	if b.styledText != nil {
		_ = submenu.SetStyledText(b.styledText) // nobody else has the submenu yet
	}
	return submenu, nil
}
