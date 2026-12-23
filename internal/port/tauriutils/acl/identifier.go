// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4, src/acl/identifier.rs.
// Missing: schemars JsonSchema impl and proc_macro2 ToTokens codegen impl.

package acl

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	identifierSeparator        byte = ':'
	pluginPrefix                    = "tauri-plugin-"
	corePluginIdentifierPrefix      = "core:"

	// https://doc.rust-lang.org/cargo/reference/manifest.html#the-name-field
	maxLenPrefix     = 64 - len(pluginPrefix)
	maxLenBase       = 64
	maxLenIdentifier = maxLenPrefix + 1 + maxLenBase
)

// Identifier is a plugin or permission identifier (e.g. "core:default", "sample:allow-ping-scoped").
type Identifier struct {
	inner     string
	separator byte // 0 means None (NonZeroU8 in Rust).
}

// Get returns the identifier string.
func (id Identifier) Get() string {
	return id.inner
}

// String implements fmt.Stringer.
func (id Identifier) String() string {
	return id.inner
}

// GetBase returns the identifier without prefix.
func (id Identifier) GetBase() string {
	if id.separator == 0 {
		return id.inner
	}
	return id.inner[int(id.separator)+1:]
}

// GetPrefix returns the prefix of the identifier, if present.
func (id Identifier) GetPrefix() (string, bool) {
	if id.separator == 0 {
		return "", false
	}
	return id.inner[0:int(id.separator)], true
}

// IntoInner returns the raw identifier string and its separator index (0 if none).
func (id Identifier) IntoInner() (string, byte) {
	return id.inner, id.separator
}

type validByteKind uint8

const (
	validByteSeparator validByteKind = iota
	validByteChar
)

type validByte struct {
	kind validByteKind
	b    byte
}

func isASCIIAlphanumeric(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func validByteAlphaNumeric(b byte) (validByte, bool) {
	if isASCIIAlphanumeric(b) {
		return validByte{kind: validByteChar, b: b}, true
	}
	return validByte{}, false
}

func validByteAlphaNumericHyphen(b byte) (validByte, bool) {
	if isASCIIAlphanumeric(b) || b == '-' {
		return validByte{kind: validByteChar, b: b}, true
	}
	return validByte{}, false
}

func (v validByte) next(next byte) (validByte, bool) {
	if v.kind == validByteChar && v.b == '-' && next == identifierSeparator {
		return validByte{}, false
	}
	if v.kind == validByteSeparator && next == '-' {
		return validByte{}, false
	}
	if next == identifierSeparator {
		return validByte{kind: validByteSeparator}, true
	}
	if v.kind == validByteSeparator {
		return validByteAlphaNumeric(next)
	}
	// Upstream matches Byte('-'), Byte('_'), and Byte(_) identically.
	return validByteAlphaNumericHyphen(next)
}

// ParseIdentifierErrorKind identifies the specific identifier validation failure.
type ParseIdentifierErrorKind uint8

const (
	ParseIdentifierStartsWithTauriPlugin ParseIdentifierErrorKind = iota + 1
	ParseIdentifierEmpty
	ParseIdentifierHumongous
	ParseIdentifierInvalidFormat
	ParseIdentifierMultipleSeparators
	ParseIdentifierTrailingHyphen
	ParseIdentifierPrefixWithoutBase
)

// ParseIdentifierError is returned by ParseIdentifier.
type ParseIdentifierError struct {
	Kind ParseIdentifierErrorKind
	Len  int
}

func (e *ParseIdentifierError) Error() string {
	switch e.Kind {
	case ParseIdentifierStartsWithTauriPlugin:
		return "identifiers cannot start with " + pluginPrefix
	case ParseIdentifierEmpty:
		return "identifiers cannot be empty"
	case ParseIdentifierHumongous:
		return fmt.Sprintf("identifiers cannot be longer than %d, found %d", maxLenIdentifier, e.Len)
	case ParseIdentifierInvalidFormat:
		return "identifiers can only include lowercase ASCII, hyphens which are not leading or trailing, and a single colon if using a prefix"
	case ParseIdentifierMultipleSeparators:
		// Upstream prints IDENTIFIER_SEPARATOR as a u8 (58), not ':'.
		return fmt.Sprintf("identifiers can only include a single separator '%d'", identifierSeparator)
	case ParseIdentifierTrailingHyphen:
		return "identifiers cannot have a trailing hyphen"
	case ParseIdentifierPrefixWithoutBase:
		return "identifiers cannot have a prefix without a base"
	default:
		return "invalid identifier"
	}
}

// ParseIdentifier validates value and returns an Identifier.
// Matches TryFrom<String> for Identifier in tauri-utils 2.10.4 src/acl/identifier.rs.
func ParseIdentifier(value string) (Identifier, error) {
	if strings.HasPrefix(value, pluginPrefix) {
		return Identifier{}, &ParseIdentifierError{Kind: ParseIdentifierStartsWithTauriPlugin}
	}
	if len(value) == 0 {
		return Identifier{}, &ParseIdentifierError{Kind: ParseIdentifierEmpty}
	}
	if len(value) > maxLenIdentifier {
		return Identifier{}, &ParseIdentifierError{Kind: ParseIdentifierHumongous, Len: len(value)}
	}

	isCoreIdentifier := strings.HasPrefix(value, corePluginIdentifierPrefix)

	prev, ok := validByteAlphaNumeric(value[0])
	if !ok {
		return Identifier{}, &ParseIdentifierError{Kind: ParseIdentifierInvalidFormat}
	}

	var separator byte
	for idx := 1; idx < len(value); idx++ {
		next, ok := prev.next(value[idx])
		if !ok {
			return Identifier{}, &ParseIdentifierError{Kind: ParseIdentifierInvalidFormat}
		}
		if next.kind == validByteChar {
			prev = next
		} else {
			if separator == 0 || isCoreIdentifier {
				separator = byte(idx)
				prev = validByte{kind: validByteSeparator}
			} else {
				return Identifier{}, &ParseIdentifierError{Kind: ParseIdentifierMultipleSeparators}
			}
		}
	}

	if prev.kind == validByteSeparator {
		return Identifier{}, &ParseIdentifierError{Kind: ParseIdentifierPrefixWithoutBase}
	}
	if prev.kind == validByteChar && prev.b == '-' {
		return Identifier{}, &ParseIdentifierError{Kind: ParseIdentifierTrailingHyphen}
	}

	return Identifier{inner: value, separator: separator}, nil
}

// MarshalJSON implements json.Marshaler.
func (id Identifier) MarshalJSON() ([]byte, error) {
	return json.Marshal(id.inner)
}

// UnmarshalJSON implements json.Unmarshaler with upstream error wrapping.
func (id *Identifier) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	parsed, err := ParseIdentifier(raw)
	if err != nil {
		return fmt.Errorf("invalid plugin or permission identifier '%s': %w", raw, err)
	}
	*id = parsed
	return nil
}
