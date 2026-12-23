// Copyright 2019 The keyboard-types contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from keyboard-types 0.8.3, src/named_key.rs and src/lib.rs (Default).
// Variant constants and string tables are generated into named_key_tables.go by
// gen_tables.py.

package keyboardtypes

import "fmt"

// NamedKey represents a named (non-character) key value.
type NamedKey uint16

// DefaultNamedKey returns NamedKey::default() (NamedKeyUnidentified).
func DefaultNamedKey() NamedKey { return NamedKeyUnidentified }

// UnrecognizedNamedKeyError is returned when parsing an unknown NamedKey string.
type UnrecognizedNamedKeyError struct{}

func (UnrecognizedNamedKeyError) Error() string { return "Unrecognized key" }

// String implements Display for NamedKey.
func (k NamedKey) String() string {
	if int(k) < len(namedKeyNames) {
		return namedKeyNames[k]
	}
	return fmt.Sprintf("NamedKey(%d)", k)
}

// ParseNamedKey implements case-sensitive FromStr for NamedKey.
func ParseNamedKey(s string) (NamedKey, error) {
	if k, ok := namedKeyFromStr[s]; ok {
		return k, nil
	}
	return 0, UnrecognizedNamedKeyError{}
}
