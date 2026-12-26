// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/header/value.rs.

package http

import (
	"bytes"
	"errors"
	"fmt"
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
	raw       []byte
	sensitive bool
}

// ParseHeaderValue validates s using is_valid (visible ASCII, HTAB, or obs-text
// bytes >= 128), matching http::HeaderValue::from_str.
func ParseHeaderValue(s string) (HeaderValue, error) {
	return ParseHeaderValueBytes([]byte(s))
}

// HeaderValueFromStr is HeaderValue::from_str of http 1.6.0, which takes no text beyond ASCII any more. The clients of the
// plugins use it. ParseHeaderValue stays as it was in 1.5.0, for the responses and messages of applications that exist.
func HeaderValueFromStr(s string) (HeaderValue, error) {
	for i := range len(s) {
		if !isVisibleASCII(s[i]) {
			return HeaderValue{}, ErrInvalidHeaderValue
		}
	}
	return HeaderValue{raw: []byte(s)}, nil
}

// ParseHeaderValueBytes validates and copies b using is_valid, matching
// http::HeaderValue::from_bytes.
func ParseHeaderValueBytes(b []byte) (HeaderValue, error) {
	var bad bool
	for _, c := range b {
		if !isValidHeaderValueByte(c) {
			bad = true
		}
	}
	if bad {
		return HeaderValue{}, ErrInvalidHeaderValue
	}
	cp := make([]byte, len(b))
	copy(cp, b)
	return HeaderValue{raw: cp}, nil
}

// MustHeaderValue validates s using is_visible_ascii (matching
// HeaderValue::from_static) and panics on invalid bytes.
func MustHeaderValue(s string) HeaderValue {
	for i := 0; i < len(s); i++ {
		if !isVisibleASCII(s[i]) {
			panic(fmt.Sprintf("MustHeaderValue(%q): %v", s, ErrInvalidHeaderValue))
		}
	}
	return HeaderValue{raw: []byte(s)}
}

// ToStr returns the value as a string if it contains only visible ASCII bytes
// (32..=126) or HTAB, matching HeaderValue::to_str.
func (v HeaderValue) ToStr() (string, error) {
	var bad bool
	for _, b := range v.raw {
		if !isVisibleASCII(b) {
			bad = true
		}
	}
	if bad {
		return "", ErrHeaderValueToStr
	}
	return string(v.raw), nil
}

// Bytes returns a defensive copy of the underlying raw bytes.
func (v HeaderValue) Bytes() []byte {
	if v.raw == nil {
		return nil
	}
	cp := make([]byte, len(v.raw))
	copy(cp, v.raw)
	return cp
}

// Clone returns a deep copy of v preserving the sensitive flag.
func (v HeaderValue) Clone() HeaderValue {
	return HeaderValue{
		raw:       v.Bytes(),
		sensitive: v.sensitive,
	}
}

// Len returns the byte length of v.
func (v HeaderValue) Len() int { return len(v.raw) }

// IsEmpty reports whether v has length 0.
func (v HeaderValue) IsEmpty() bool { return len(v.raw) == 0 }

// IsSensitive reports whether v is marked sensitive.
func (v HeaderValue) IsSensitive() bool { return v.sensitive }

// SetSensitive marks whether v contains sensitive data.
func (v *HeaderValue) SetSensitive(sensitive bool) { v.sensitive = sensitive }

// Equal reports whether v and other have identical raw bytes.
func (v HeaderValue) Equal(other HeaderValue) bool { return bytes.Equal(v.raw, other.raw) }
