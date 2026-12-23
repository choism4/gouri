// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/builders/icon.rs.
//
// Note: Icon retains its own clone; call Close() if discarding the builder
// without calling Build().

package muda

// IconMenuItemBuilder is a builder for IconMenuItem.
type IconMenuItemBuilder struct {
	text        string
	enabled     bool
	id          *MenuId
	accelerator *MenuAccelerator
	icon        *Icon
	nativeIcon  *NativeIconValue
	styledText  []StyledTextPart
}

// NewIconMenuItemBuilder returns an IconMenuItemBuilder with default values
// (enabled=true, empty text).
func NewIconMenuItemBuilder() *IconMenuItemBuilder {
	return &IconMenuItemBuilder{enabled: true}
}

// ID sets the icon menu item id.
func (b *IconMenuItemBuilder) ID(id MenuId) *IconMenuItemBuilder {
	cp := id
	b.id = &cp
	return b
}

// Text sets the icon menu item text.
func (b *IconMenuItemBuilder) Text(text string) *IconMenuItemBuilder {
	b.text = text
	return b
}

// Enabled enables or disables this icon menu item.
func (b *IconMenuItemBuilder) Enabled(enabled bool) *IconMenuItemBuilder {
	b.enabled = enabled
	return b
}

// Icon sets a custom icon (retaining its own clone and clearing any
// NativeIcon).
func (b *IconMenuItemBuilder) Icon(icon *Icon) *IconMenuItemBuilder {
	if b.icon != nil {
		b.icon.Close()
		b.icon = nil
	}
	if icon != nil {
		cp := icon.Clone()
		b.icon = &cp
	}
	b.nativeIcon = nil
	return b
}

// NativeIcon sets a native icon (copying the value and clearing/closing any
// custom Icon).
func (b *IconMenuItemBuilder) NativeIcon(icon *NativeIconValue) *IconMenuItemBuilder {
	if b.icon != nil {
		b.icon.Close()
		b.icon = nil
	}
	if icon == nil {
		b.nativeIcon = nil
		return b
	}
	cp := *icon
	b.nativeIcon = &cp
	return b
}

// Accelerator sets a physical accelerator (overriding any KeyAccelerator).
func (b *IconMenuItemBuilder) Accelerator(accelerator *Accelerator) *IconMenuItemBuilder {
	if accelerator == nil {
		b.accelerator = nil
		return b
	}
	cp := *accelerator
	b.accelerator = &MenuAccelerator{Physical: &cp}
	return b
}

// AcceleratorString parses accelerator for os and sets a physical accelerator.
func (b *IconMenuItemBuilder) AcceleratorString(os TargetOS, accelerator string) (*IconMenuItemBuilder, error) {
	acc, err := ParseAcceleratorFor(accelerator, os)
	if err != nil {
		return nil, err
	}
	return b.Accelerator(&acc), nil
}

// KeyAccelerator sets a logical KeyAccelerator (overriding any Accelerator).
func (b *IconMenuItemBuilder) KeyAccelerator(accelerator *KeyAccelerator) *IconMenuItemBuilder {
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
func (b *IconMenuItemBuilder) KeyAcceleratorString(os TargetOS, accelerator string) (*IconMenuItemBuilder, error) {
	acc, err := ParseKeyAcceleratorFor(accelerator, os)
	if err != nil {
		return nil, err
	}
	return b.KeyAccelerator(&acc), nil
}

// StyledText sets the menu item label as styled text parts (copied),
// overriding any text set with Text.
func (b *IconMenuItemBuilder) StyledText(parts []StyledTextPart) *IconMenuItemBuilder {
	b.styledText = append([]StyledTextPart(nil), parts...)
	if parts != nil && b.styledText == nil {
		b.styledText = []StyledTextPart{}
	}
	return b
}

// Close releases any retained Icon held by the builder.
func (b *IconMenuItemBuilder) Close() {
	if b == nil || b.icon == nil {
		return
	}
	b.icon.Close()
	b.icon = nil
}

// Build constructs the IconMenuItem using backend.
// Matches upstream IconMenuItemBuilder::build by ignoring SetAccelerator errors.
func (b *IconMenuItemBuilder) Build(backend PlatformBackend) *IconMenuItem {
	var item *IconMenuItem
	if b.id != nil {
		if b.icon != nil {
			item = NewIconMenuItemWithID(backend, *b.id, b.text, b.enabled, b.icon, nil)
		} else {
			item = NewIconMenuItemWithIDAndNativeIcon(backend, *b.id, b.text, b.enabled, b.nativeIcon, nil)
		}
	} else if b.icon != nil {
		item = NewIconMenuItem(backend, b.text, b.enabled, b.icon, nil)
	} else {
		item = NewIconMenuItemWithNativeIcon(backend, b.text, b.enabled, b.nativeIcon, nil)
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
