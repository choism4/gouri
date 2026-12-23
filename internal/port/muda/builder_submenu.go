// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/builders/submenu.rs.
//
// Note: Icon retains its own clone; call Close() if discarding the builder
// without calling Build().

package muda

import "fmt"

// SubmenuBuilder is a builder for Submenu.
type SubmenuBuilder struct {
	text       string
	enabled    bool
	id         *MenuId
	items      []IsMenuItem
	icon       *Icon
	nativeIcon *NativeIconValue
	styledText []StyledTextPart
}

// NewSubmenuBuilder returns a SubmenuBuilder with default values (enabled=true,
// empty text).
func NewSubmenuBuilder() *SubmenuBuilder {
	return &SubmenuBuilder{enabled: true}
}

// String matches Rust's fmt::Debug for SubmenuBuilder, emitting only text and
// enabled.
func (b *SubmenuBuilder) String() string {
	return fmt.Sprintf("SubmenuBuilder { text: %q, enabled: %t }", b.text, b.enabled)
}

// ID sets the submenu id.
func (b *SubmenuBuilder) ID(id MenuId) *SubmenuBuilder {
	cp := id
	b.id = &cp
	return b
}

// Text sets the submenu text.
func (b *SubmenuBuilder) Text(text string) *SubmenuBuilder {
	b.text = text
	return b
}

// Enabled enables or disables this submenu.
func (b *SubmenuBuilder) Enabled(enabled bool) *SubmenuBuilder {
	b.enabled = enabled
	return b
}

// Item adds an item to this submenu.
func (b *SubmenuBuilder) Item(item IsMenuItem) *SubmenuBuilder {
	b.items = append(b.items, item)
	return b
}

// Items appends items (copying the slice header) to this submenu.
func (b *SubmenuBuilder) Items(items []IsMenuItem) *SubmenuBuilder {
	b.items = append(b.items, items...)
	return b
}

// Icon sets an icon for this submenu (retaining its own clone and overriding
// any NativeIcon).
func (b *SubmenuBuilder) Icon(icon Icon) *SubmenuBuilder {
	if b.icon != nil {
		b.icon.Close()
		b.icon = nil
	}
	cp := icon.Clone()
	b.icon = &cp
	b.nativeIcon = nil
	return b
}

// NativeIcon sets a native icon for this submenu (overriding and closing any
// custom Icon).
func (b *SubmenuBuilder) NativeIcon(icon NativeIconValue) *SubmenuBuilder {
	if b.icon != nil {
		b.icon.Close()
		b.icon = nil
	}
	cp := icon
	b.nativeIcon = &cp
	return b
}

// StyledText sets the submenu label as styled text parts (copied), overriding
// any text set with Text.
func (b *SubmenuBuilder) StyledText(parts []StyledTextPart) *SubmenuBuilder {
	b.styledText = append([]StyledTextPart(nil), parts...)
	if parts != nil && b.styledText == nil {
		b.styledText = []StyledTextPart{}
	}
	return b
}

// Close releases any retained Icon held by the builder.
func (b *SubmenuBuilder) Close() {
	if b == nil || b.icon == nil {
		return
	}
	b.icon.Close()
	b.icon = nil
}

// Build constructs the Submenu using backend.
func (b *SubmenuBuilder) Build(backend PlatformBackend) (*Submenu, error) {
	var submenu *Submenu
	var err error
	if b.id != nil {
		submenu, err = NewSubmenuWithIDAndItems(backend, *b.id, b.text, b.enabled, b.items)
	} else {
		submenu, err = NewSubmenuWithItems(backend, b.text, b.enabled, b.items)
	}
	if err != nil {
		return nil, err
	}

	if b.icon != nil {
		submenu.SetIcon(b.icon)
	}
	if b.nativeIcon != nil {
		submenu.SetNativeIcon(b.nativeIcon)
	}
	if b.styledText != nil {
		submenu.SetStyledText(b.styledText)
	}

	return submenu, nil
}
