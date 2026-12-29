// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/header/value.rs.

package http

import (
	"errors"
	"fmt"

	"github.com/choism4/gouri/internal/port/semver"
)

var (
	// ErrInvalidHeaderValue matches http::header::InvalidHeaderValue (src/header/value.rs:577).
	ErrInvalidHeaderValue = errors.New("failed to parse header value")
	// ErrHeaderValueToStr matches http::header::ToStrError (src/header/value.rs:585).
	ErrHeaderValueToStr = errors.New("failed to convert header to a str")
)

func isVisibleASCII(b byte) bool {
	// http 1.5.0 src/header/value.rs:558-560
	return (b >= 32 && b < 127) || b == '\t'
}

func isValidHeaderValueByte(b byte) bool {
	// http 1.5.0 src/header/value.rs:563-565
	return (b >= 32 && b != 127) || b == '\t'
}

// HeaderValue models http::header::HeaderValue (opaque bytes validated against
// is_valid, with a sensitivity flag).
type HeaderValue struct {
	// HTTP header values are opaque octets. A Go string keeps the bytes
	// immutable while a copy of this value owns its own sensitivity flag.
	raw       string
	present   bool // distinguish a parsed empty value from the zero value in Bytes
	sensitive bool
}

// ParseHeaderValue validates s using is_valid (visible ASCII, HTAB, or obs-text
// bytes >= 128), matching http::HeaderValue::from_str through http 1.5.
func ParseHeaderValue(s string) (HeaderValue, error) {
	return parseHeaderValue(s)
}

// TextHeaderParser applies the linked http crate's validation to string
// inputs. Its zero value follows 1.6.0. Byte-oriented inputs always use
// ParseHeaderValueBytes.
type TextHeaderParser struct{ allowNonASCII bool }

func TextHeadersForVersion(version string) TextHeaderParser {
	v, err := semver.ParseVersion(version)
	return TextHeaderParser{allowNonASCII: err == nil && v.Major == 1 && v.Minor < 6}
}

func (p TextHeaderParser) Parse(s string) (HeaderValue, error) {
	if p.allowNonASCII {
		return ParseHeaderValue(s)
	}
	return HeaderValueFromStr(s)
}

// HeaderValueFromStr follows http 1.6.0 for clients without a lockfile.
func HeaderValueFromStr(s string) (HeaderValue, error) {
	for i := range len(s) {
		if !isVisibleASCII(s[i]) {
			return HeaderValue{}, ErrInvalidHeaderValue
		}
	}
	return HeaderValue{raw: s, present: true}, nil
}

// ParseHeaderValueBytes validates and copies b using is_valid, matching
// http::HeaderValue::from_bytes.
func ParseHeaderValueBytes(b []byte) (HeaderValue, error) {
	return parseHeaderValue(b)
}

func parseHeaderValue[T string | []byte](input T) (HeaderValue, error) {
	for i := range len(input) {
		if !isValidHeaderValueByte(input[i]) {
			return HeaderValue{}, ErrInvalidHeaderValue
		}
	}
	return HeaderValue{raw: string(input), present: true}, nil
}

// MustHeaderValue validates s using is_visible_ascii (matching
// HeaderValue::from_static) and panics on invalid bytes.
func MustHeaderValue(s string) HeaderValue {
	for i := 0; i < len(s); i++ {
		if !isVisibleASCII(s[i]) {
			panic(fmt.Sprintf("MustHeaderValue(%q): %v", s, ErrInvalidHeaderValue))
		}
	}
	return HeaderValue{raw: s, present: true}
}

// ToStr returns the value as a string if it contains only visible ASCII bytes
// (32..=126) or HTAB, matching HeaderValue::to_str.
func (v HeaderValue) ToStr() (string, error) {
	for i := range len(v.raw) {
		if !isVisibleASCII(v.raw[i]) {
			return "", ErrHeaderValueToStr
		}
	}
	return v.raw, nil
}

// RawString returns the original bytes without UTF-8 or ASCII validation.
// Use ToStr for http::HeaderValue::to_str semantics.
func (v HeaderValue) RawString() string { return v.raw }

// Bytes returns a defensive copy of the underlying raw bytes.
func (v HeaderValue) Bytes() []byte {
	if !v.present {
		return nil
	}
	return []byte(v.raw)
}

// Clone shares immutable bytes, as in http::HeaderValue, and copies the flag.
func (v HeaderValue) Clone() HeaderValue { return v }

// Len returns the byte length of v.
func (v HeaderValue) Len() int { return len(v.raw) }

// IsEmpty reports whether v has length 0.
func (v HeaderValue) IsEmpty() bool { return len(v.raw) == 0 }

// IsSensitive reports whether v is marked sensitive.
func (v HeaderValue) IsSensitive() bool { return v.sensitive }

// SetSensitive marks whether v contains sensitive data.
func (v *HeaderValue) SetSensitive(sensitive bool) { v.sensitive = sensitive }

// Equal reports whether v and other have identical raw bytes.
func (v HeaderValue) Equal(other HeaderValue) bool { return v.raw == other.raw }
