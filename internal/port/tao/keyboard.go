// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/keyboard.rs.
//
// This file includes material copied from or derived from:
// - UI Events KeyboardEvent key Values
//   https://www.w3.org/TR/2017/CR-uievents-key-20170601/
//   Copyright © 2017 W3C® (MIT, ERCIM, Keio, Beihang).
// - UI Events KeyboardEvent code Values
//   https://www.w3.org/TR/2017/CR-uievents-code-20170601/
//   Copyright © 2017 W3C® (MIT, ERCIM, Keio, Beihang).
//
// --------- BEGINNING OF W3C LICENSE --------------------------------------------------------------
//
// License
//
// By obtaining and/or copying this work, you (the licensee) agree that you have read, understood,
// and will comply with the following terms and conditions.
//
// Permission to copy, modify, and distribute this work, with or without modification, for any
// purpose and without fee or royalty is hereby granted, provided that you include the following on
// ALL copies of the work or portions thereof, including modifications:
//
// - The full text of this NOTICE in a location viewable to users of the redistributed or derivative
//   work.
// - Any pre-existing intellectual property disclaimers, notices, or terms and conditions. If none
//   exist, the W3C Software and Document Short Notice should be included.
// - Notice of any changes or modifications, through a copyright statement on the new code or
//   document such as "This software or document includes material copied from or derived from
//   [title and URI of the W3C document]. Copyright © [YEAR] W3C® (MIT, ERCIM, Keio, Beihang)."
//
// Disclaimers
//
// THIS WORK IS PROVIDED "AS IS", AND COPYRIGHT HOLDERS MAKE NO REPRESENTATIONS OR WARRANTIES,
// EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO, WARRANTIES OF MERCHANTABILITY OR FITNESS FOR
// ANY PARTICULAR PURPOSE OR THAT THE USE OF THE SOFTWARE OR DOCUMENT WILL NOT INFRINGE ANY THIRD
// PARTY PATENTS, COPYRIGHTS, TRADEMARKS OR OTHER RIGHTS.
//
// COPYRIGHT HOLDERS WILL NOT BE LIABLE FOR ANY DIRECT, INDIRECT, SPECIAL OR CONSEQUENTIAL DAMAGES
// ARISING OUT OF ANY USE OF THE SOFTWARE OR DOCUMENT.
//
// The name and trademarks of copyright holders may NOT be used in advertising or publicity
// pertaining to the work without specific, written prior permission. Title to copyright in this
// work will at all times remain with copyright holders.
//
// --------- END OF W3C LICENSE --------------------------------------------------------------------
//
// --------- BEGINNING OF W3C SHORT NOTICE ---------------------------------------------------------
//
// tao: https://github.com/tauri-apps/tao
//
// Copyright © 2021 World Wide Web Consortium, (Massachusetts Institute of Technology, European
// Research Consortium for Informatics and Mathematics, Keio University, Beihang). All Rights
// Reserved. This work is distributed under the W3C® Software License [1] in the hope that it will
// be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE.
//
// [1] http://www.w3.org/Consortium/Legal/copyright-software
//
// --------- END OF W3C SHORT NOTICE ---------------------------------------------------------------
//
// Platform scancode conversion tables belong to W6 (Windows) and M5 (macOS);
// KeyCode.ToScancode and KeyCodeFromScancode delegate to KeyCodeScancodeBackend.
// Enum tables for KeyCodeKind, keyCodeFromStr, and NamedKey are generated into
// keyboard_tables.go by gen_keyboard_tables.py.

package tao

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ModifiersState represents the current state of the keyboard modifiers.
// Each flag represents a modifier and is set if this modifier is active.
type ModifiersState uint32

// ModifiersState bit values matching upstream bitflags! in src/keyboard.rs:110.
const (
	// ModifiersStateShift is the "shift" key.
	ModifiersStateShift ModifiersState = 0b100 << 0
	// ModifiersStateControl is the "control" key.
	ModifiersStateControl ModifiersState = 0b100 << 3
	// ModifiersStateAlt is the "alt" key.
	ModifiersStateAlt ModifiersState = 0b100 << 6
	// ModifiersStateSuper is the "windows" key on PC and "command" key on Mac.
	ModifiersStateSuper ModifiersState = 0b100 << 9
)

// DefaultModifiersState returns ModifiersState::default() (empty).
func DefaultModifiersState() ModifiersState { return 0 }

// Contains reports whether every bit of other is set.
func (m ModifiersState) Contains(other ModifiersState) bool { return m&other == other }

// Intersects reports whether any bit of other is set.
func (m ModifiersState) Intersects(other ModifiersState) bool { return m&other != 0 }

// Set adds or removes other.
func (m *ModifiersState) Set(other ModifiersState, value bool) {
	if value {
		*m |= other
	} else {
		*m &^= other
	}
}

// ShiftKey returns true if the shift key is pressed.
func (m ModifiersState) ShiftKey() bool { return m.Intersects(ModifiersStateShift) }

// ControlKey returns true if the control key is pressed.
func (m ModifiersState) ControlKey() bool { return m.Intersects(ModifiersStateControl) }

// AltKey returns true if the alt key is pressed.
func (m ModifiersState) AltKey() bool { return m.Intersects(ModifiersStateAlt) }

// SuperKey returns true if the super key is pressed.
func (m ModifiersState) SuperKey() bool { return m.Intersects(ModifiersStateSuper) }

type modifiersStateJSON struct {
	ShiftKey   bool `json:"shift_key"`
	ControlKey bool `json:"control_key"`
	AltKey     bool `json:"alt_key"`
	SuperKey   bool `json:"super_key"`
}

// MarshalJSON matches modifiers_serde Serialize for ModifiersState.
func (m ModifiersState) MarshalJSON() ([]byte, error) {
	return json.Marshal(modifiersStateJSON{
		ShiftKey:   m.ShiftKey(),
		ControlKey: m.ControlKey(),
		AltKey:     m.AltKey(),
		SuperKey:   m.SuperKey(),
	})
}

// UnmarshalJSON matches modifiers_serde Deserialize for ModifiersState (with
// missing fields defaulting to false).
func (m *ModifiersState) UnmarshalJSON(data []byte) error {
	var s modifiersStateJSON
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	var out ModifiersState
	out.Set(ModifiersStateShift, s.ShiftKey)
	out.Set(ModifiersStateControl, s.ControlKey)
	out.Set(ModifiersStateAlt, s.AltKey)
	out.Set(ModifiersStateSuper, s.SuperKey)
	*m = out
	return nil
}

// NativeKeyCode contains the platform-native physical key identifier (scancode).
type NativeKeyCode interface {
	isNativeKeyCode()
	Equal(other NativeKeyCode) bool
	String() string
}

// NativeKeyCodeUnidentified is NativeKeyCode::Unidentified.
type NativeKeyCodeUnidentified struct{}

func (NativeKeyCodeUnidentified) isNativeKeyCode() {}
func (NativeKeyCodeUnidentified) Equal(other NativeKeyCode) bool {
	_, ok := other.(NativeKeyCodeUnidentified)
	return ok
}
func (NativeKeyCodeUnidentified) String() string { return "Unidentified" }

// NativeKeyCodeWindows is NativeKeyCode::Windows(u16).
type NativeKeyCodeWindows struct{ Code uint16 }

func (NativeKeyCodeWindows) isNativeKeyCode() {}
func (n NativeKeyCodeWindows) Equal(other NativeKeyCode) bool {
	o, ok := other.(NativeKeyCodeWindows)
	return ok && n == o
}
func (n NativeKeyCodeWindows) String() string { return fmt.Sprintf("Windows(%d)", n.Code) }

// NativeKeyCodeMacOS is NativeKeyCode::MacOS(u16).
type NativeKeyCodeMacOS struct{ Code uint16 }

func (NativeKeyCodeMacOS) isNativeKeyCode() {}
func (n NativeKeyCodeMacOS) Equal(other NativeKeyCode) bool {
	o, ok := other.(NativeKeyCodeMacOS)
	return ok && n == o
}
func (n NativeKeyCodeMacOS) String() string { return fmt.Sprintf("MacOS(%d)", n.Code) }

// NativeKeyCodeGtk is NativeKeyCode::Gtk(u16).
type NativeKeyCodeGtk struct{ Code uint16 }

func (NativeKeyCodeGtk) isNativeKeyCode() {}
func (n NativeKeyCodeGtk) Equal(other NativeKeyCode) bool {
	o, ok := other.(NativeKeyCodeGtk)
	return ok && n == o
}
func (n NativeKeyCodeGtk) String() string { return fmt.Sprintf("Gtk(%d)", n.Code) }

// NativeKeyCodeAndroid is NativeKeyCode::Android(i32) (KeyEvent.getKeyCode()).
type NativeKeyCodeAndroid struct{ Code int32 }

func (NativeKeyCodeAndroid) isNativeKeyCode() {}
func (n NativeKeyCodeAndroid) Equal(other NativeKeyCode) bool {
	o, ok := other.(NativeKeyCodeAndroid)
	return ok && n == o
}
func (n NativeKeyCodeAndroid) String() string { return fmt.Sprintf("Android(%d)", n.Code) }

// KeyCodeKind identifies a KeyCode variant in exact upstream order.
// Generated constants live in keyboard_tables.go.
type KeyCodeKind uint16

// KeyCodeScancodeBackend supplies platform scancode conversions (W6, M5).
type KeyCodeScancodeBackend interface {
	KeyCodeToScancode(code KeyCode) (uint32, bool)
	KeyCodeFromScancode(scancode uint32) KeyCode
}

// KeyCode represents the code of a physical key.
// The zero value is KeyCode::Unidentified(NativeKeyCode::Unidentified).
type KeyCode struct {
	kind   KeyCodeKind
	native NativeKeyCode
}

// NewKeyCode constructs a KeyCode for a fieldless KeyCodeKind variant.
// For KeyCodeKindUnidentified, use NewKeyCodeUnidentified to attach a native
// key code.
func NewKeyCode(kind KeyCodeKind) KeyCode {
	return KeyCode{kind: kind}
}

// NewKeyCodeUnidentified constructs KeyCode::Unidentified(native).
// A nil native code is normalized to NativeKeyCodeUnidentified{}.
func NewKeyCodeUnidentified(native NativeKeyCode) KeyCode {
	if native == nil {
		native = NativeKeyCodeUnidentified{}
	}
	if _, ok := native.(NativeKeyCodeUnidentified); ok {
		return KeyCode{kind: KeyCodeKindUnidentified}
	}
	return KeyCode{kind: KeyCodeKindUnidentified, native: native}
}

// Kind returns the KeyCode variant kind.
func (k KeyCode) Kind() KeyCodeKind { return k.kind }

// Native returns the NativeKeyCode attached to Unidentified; for all other
// variants (or when unset), returns NativeKeyCodeUnidentified{}.
func (k KeyCode) Native() NativeKeyCode {
	if k.kind != KeyCodeKindUnidentified || k.native == nil {
		return NativeKeyCodeUnidentified{}
	}
	return k.native
}

// Equal reports value equality matching upstream PartialEq for KeyCode.
func (k KeyCode) Equal(other KeyCode) bool {
	if k.kind != other.kind {
		return false
	}
	if k.kind != KeyCodeKindUnidentified {
		return true
	}
	return k.Native().Equal(other.Native())
}

// String implements fmt::Display for KeyCode (src/keyboard.rs:824).
// Upstream quirk: KeyCode::Unidentified(_) formats with literal quotes as
// `"Unidentified"` (`write!(f, "{:?}", "Unidentified")`).
func (k KeyCode) String() string {
	if k.kind == KeyCodeKindUnidentified {
		return `"Unidentified"`
	}
	if int(k.kind) < len(keyCodeNames) {
		return keyCodeNames[k.kind]
	}
	return fmt.Sprintf("KeyCode(%d)", k.kind)
}

// ToScancode delegates to backend (platform_keycode_to_scancode).
func (k KeyCode) ToScancode(backend KeyCodeScancodeBackend) (uint32, bool) {
	return backend.KeyCodeToScancode(k)
}

// KeyCodeFromScancode delegates to backend (platform_keycode_from_scancode).
func KeyCodeFromScancode(backend KeyCodeScancodeBackend, scancode uint32) KeyCode {
	return backend.KeyCodeFromScancode(scancode)
}

// ParseKeyCode matches <KeyCode as FromStr>::from_str (src/keyboard.rs:674).
// Matches case-insensitively via strings.ToUpper; preserves upstream aliases
// including "NUMSUBSTRACT"/"NUMPADSUBSTRACT" and "\\" -> IntlBackslash.
// Unknown strings return KeyCode::Unidentified(NativeKeyCode::Unidentified)
// with a nil error, matching upstream Ok(KeyCode::Unidentified(...)).
func ParseKeyCode(acceleratorString string) (KeyCode, error) {
	if kind, ok := keyCodeFromStr[strings.ToUpper(acceleratorString)]; ok {
		return KeyCode{kind: kind}, nil
	}
	return NewKeyCodeUnidentified(NativeKeyCodeUnidentified{}), nil
}

// NamedKey identifies a non-character, non-dead, non-unidentified Key variant
// in exact upstream order. Generated constants live in keyboard_tables.go.
type NamedKey uint16

// Key represents the meaning of a keypress (tao::keyboard::Key).
// Closed set: KeyCharacter, KeyUnidentified, KeyDead, KeyNamed.
// Do not compare with ==; use Equal().
type Key interface {
	isKey()
	// ToText matches Key::to_text (src/keyboard.rs:1568).
	ToText() (string, bool)
	Equal(other Key) bool
	String() string
}

// KeyCharacter is Key::Character(str).
type KeyCharacter struct{ Text string }

func (KeyCharacter) isKey()                   {}
func (k KeyCharacter) ToText() (string, bool) { return k.Text, true }
func (k KeyCharacter) Equal(other Key) bool {
	o, ok := other.(KeyCharacter)
	return ok && k.Text == o.Text
}
func (k KeyCharacter) String() string { return fmt.Sprintf("Character(%q)", k.Text) }

// KeyFromString matches impl From<&str> for Key (src/keyboard.rs:1581).
func KeyFromString(src string) Key { return KeyCharacter{Text: src} }

// KeyUnidentified is Key::Unidentified(NativeKeyCode).
type KeyUnidentified struct{ Native NativeKeyCode }

func (KeyUnidentified) isKey()                 {}
func (KeyUnidentified) ToText() (string, bool) { return "", false }
func (k KeyUnidentified) Equal(other Key) bool {
	o, ok := other.(KeyUnidentified)
	if !ok {
		return false
	}
	kn := k.Native
	if kn == nil {
		kn = NativeKeyCodeUnidentified{}
	}
	on := o.Native
	if on == nil {
		on = NativeKeyCodeUnidentified{}
	}
	return kn.Equal(on)
}
func (k KeyUnidentified) String() string {
	n := k.Native
	if n == nil {
		n = NativeKeyCodeUnidentified{}
	}
	return fmt.Sprintf("Unidentified(%s)", n.String())
}

// KeyDead is Key::Dead(Option<char>).
type KeyDead struct{ Char *rune }

func (KeyDead) isKey()                 {}
func (KeyDead) ToText() (string, bool) { return "", false }
func (k KeyDead) Equal(other Key) bool {
	o, ok := other.(KeyDead)
	if !ok {
		return false
	}
	if k.Char == nil || o.Char == nil {
		return k.Char == o.Char
	}
	return *k.Char == *o.Char
}
func (k KeyDead) String() string {
	if k.Char == nil {
		return "Dead(None)"
	}
	return fmt.Sprintf("Dead(%q)", *k.Char)
}

// KeyNamed wraps a NamedKey variant of Key.
type KeyNamed struct{ Key NamedKey }

func (KeyNamed) isKey() {}

// ToText returns text for Enter, Backspace, Tab, Space, and Escape, and
// ("", false) for all other named keys (src/keyboard.rs:1568).
func (k KeyNamed) ToText() (string, bool) {
	switch k.Key {
	case NamedKeyEnter:
		return "\r", true
	case NamedKeyBackspace:
		return "\x08", true
	case NamedKeyTab:
		return "\t", true
	case NamedKeySpace:
		return " ", true
	case NamedKeyEscape:
		return "\x1b", true
	default:
		return "", false
	}
}

func (k KeyNamed) Equal(other Key) bool {
	o, ok := other.(KeyNamed)
	return ok && k.Key == o.Key
}

func (k KeyNamed) String() string {
	if int(k.Key) < len(namedKeyNames) {
		return namedKeyNames[k.Key]
	}
	return fmt.Sprintf("Key(%d)", k.Key)
}

// KeyLocation represents the location of a physical key.
type KeyLocation int

// KeyLocation variants in exact upstream order (src/keyboard.rs:1591).
const (
	KeyLocationStandard KeyLocation = iota
	KeyLocationLeft
	KeyLocationRight
	KeyLocationNumpad
)
