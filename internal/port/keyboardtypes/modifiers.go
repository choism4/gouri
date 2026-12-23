// Copyright 2019 The keyboard-types contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from keyboard-types 0.8.3, src/modifiers.rs.

package keyboardtypes

// Modifiers represents pressed modifier keys.
type Modifiers uint32

// Modifiers bit values matching keyboard-types 0.8.3 src/modifiers.rs.
const (
	ModifiersAlt        Modifiers = 0x01
	ModifiersAltGraph   Modifiers = 0x02
	ModifiersCapsLock   Modifiers = 0x04
	ModifiersControl    Modifiers = 0x08
	ModifiersFn         Modifiers = 0x10
	ModifiersFnLock     Modifiers = 0x20
	ModifiersMeta       Modifiers = 0x40
	ModifiersNumLock    Modifiers = 0x80
	ModifiersScrollLock Modifiers = 0x100
	ModifiersShift      Modifiers = 0x200
	ModifiersSymbol     Modifiers = 0x400
	ModifiersSymbolLock Modifiers = 0x800
	// ModifiersHyper is deprecated in the spec; use ModifiersMeta instead.
	ModifiersHyper Modifiers = 0x1000
	// ModifiersSuper is deprecated in the spec; use ModifiersMeta instead.
	ModifiersSuper Modifiers = 0x2000
)

// Contains reports whether every bit of other is set.
func (m Modifiers) Contains(other Modifiers) bool { return m&other == other }

// Intersects reports whether any bit of other is set.
func (m Modifiers) Intersects(other Modifiers) bool { return m&other != 0 }

// Set adds or removes other.
func (m *Modifiers) Set(other Modifiers, value bool) {
	if value {
		*m |= other
	} else {
		*m &^= other
	}
}

// Shift returns true if a shift key is pressed.
func (m Modifiers) Shift() bool { return m.Contains(ModifiersShift) }

// Ctrl returns true if a control key is pressed.
func (m Modifiers) Ctrl() bool { return m.Contains(ModifiersControl) }

// Alt returns true if an alt key is pressed.
func (m Modifiers) Alt() bool { return m.Contains(ModifiersAlt) }

// Meta returns true if a meta key is pressed.
func (m Modifiers) Meta() bool { return m.Contains(ModifiersMeta) }
