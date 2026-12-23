// Copyright 2019 The keyboard-types contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from keyboard-types 0.8.3, src/key.rs.

package keyboardtypes

import (
	"unicode"
	"unicode/utf8"
)

// Key represents the value received from a keypress: either a Character
// string or a NamedKey.
type Key interface {
	isKey()
	String() string
	Equal(other Key) bool
	// LegacyCharCode returns the legacy DOM charCode value.
	LegacyCharCode() uint32
	// LegacyKeyCode returns the legacy DOM keyCode value.
	LegacyKeyCode() uint32
}

// KeyCharacter is Key::Character(String).
type KeyCharacter struct{ Value string }

func (KeyCharacter) isKey()           {}
func (k KeyCharacter) String() string { return k.Value }
func (k KeyCharacter) Equal(other Key) bool {
	o, ok := other.(KeyCharacter)
	return ok && k.Value == o.Value
}

// LegacyCharCode implements Key::legacy_charcode for Character.
func (k KeyCharacter) LegacyCharCode() uint32 {
	if k.Value == "" {
		return 0
	}
	r, _ := utf8.DecodeRuneInString(k.Value)
	return uint32(r)
}

// LegacyKeyCode implements Key::legacy_keycode for Character.
func (k KeyCharacter) LegacyKeyCode() uint32 {
	if len(k.Value) != 1 {
		return 0
	}
	x := k.Value[0]
	switch {
	case x == ' ':
		return 32
	case x >= '0' && x <= '9':
		return uint32(x)
	case x >= 'a' && x <= 'z':
		return uint32(x - 'a' + 'A')
	case x >= 'A' && x <= 'Z':
		return uint32(x)
	case x == ';' || x == ':':
		return 186
	case x == '=' || x == '+':
		return 187
	case x == ',' || x == '<':
		return 188
	case x == '-' || x == '_':
		return 189
	case x == '.' || x == '>':
		return 190
	case x == '/' || x == '?':
		return 191
	case x == '`' || x == '~':
		return 192
	case x == '[' || x == '{':
		return 219
	case x == '\\' || x == '|':
		return 220
	case x == ']' || x == '}':
		return 221
	case x == '\'' || x == '"':
		return 222
	default:
		return 0
	}
}

// KeyNamed is Key::Named(NamedKey).
type KeyNamed struct{ Value NamedKey }

func (KeyNamed) isKey()           {}
func (k KeyNamed) String() string { return k.Value.String() }
func (k KeyNamed) Equal(other Key) bool {
	o, ok := other.(KeyNamed)
	return ok && k.Value == o.Value
}

// LegacyCharCode returns 0 for named keys.
func (KeyNamed) LegacyCharCode() uint32 { return 0 }

// LegacyKeyCode implements Key::legacy_keycode for NamedKey.
func (k KeyNamed) LegacyKeyCode() uint32 {
	switch k.Value {
	case NamedKeyBackspace:
		return 8
	case NamedKeyTab:
		return 9
	case NamedKeyEnter:
		return 13
	case NamedKeyShift:
		return 16
	case NamedKeyControl:
		return 17
	case NamedKeyAlt:
		return 18
	case NamedKeyCapsLock:
		return 20
	case NamedKeyEscape:
		return 27
	case NamedKeyPageUp:
		return 33
	case NamedKeyPageDown:
		return 34
	case NamedKeyEnd:
		return 35
	case NamedKeyHome:
		return 36
	case NamedKeyArrowLeft:
		return 37
	case NamedKeyArrowUp:
		return 38
	case NamedKeyArrowRight:
		return 39
	case NamedKeyArrowDown:
		return 40
	case NamedKeyDelete:
		return 46
	default:
		return 0
	}
}

// KeyFromNamedKey matches impl From<NamedKey> for Key.
func KeyFromNamedKey(k NamedKey) Key { return KeyNamed{Value: k} }

// DefaultKey returns Key::default() (Key::Named(NamedKey::Unidentified)).
func DefaultKey() Key { return KeyNamed{Value: DefaultNamedKey()} }

// UnrecognizedKeyError is returned when parsing an unrecognized Key string.
type UnrecognizedKeyError struct{}

func (UnrecognizedKeyError) Error() string { return "Unrecognized key" }

// ParseKey implements FromStr for Key (src/key.rs:34).
func ParseKey(s string) (Key, error) {
	if isKeyString(s) {
		return KeyCharacter{Value: s}, nil
	}
	nk, err := ParseNamedKey(s)
	if err != nil {
		return nil, UnrecognizedKeyError{}
	}
	return KeyNamed{Value: nk}, nil
}

// isKeyString matches keyboard-types 0.8.3 src/key.rs:129:
// s.chars().all(|c| !c.is_control()) && s.chars().skip(1).all(|c| !c.is_ascii())
func isKeyString(s string) bool {
	idx := 0
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
		if idx >= 1 && r < 0x80 {
			return false
		}
		idx++
	}
	return true
}
