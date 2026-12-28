// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/header/name.rs.

package http

import (
	"errors"
	"fmt"
)

const maxHeaderNameLen = (1 << 16) - 1 // http 1.5.0 src/header/mod.rs:142

// InvalidHeaderName matches http::header::InvalidHeaderName (src/header/name.rs:1488).
type InvalidHeaderName struct{}

func (InvalidHeaderName) Error() string { return "invalid HTTP header name" }

// ErrInvalidHeaderName is the sentinel error for InvalidHeaderName.
var ErrInvalidHeaderName = errors.New("invalid HTTP header name")

// headerChars matches HEADER_CHARS in http 1.5.0 src/header/name.rs:1006-1041.
// Every byte >= 128 maps to 0; uppercase ASCII maps to lowercase ASCII.
var headerChars = [256]byte{
	// 0x00..0x1f
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	// 0x20..0x2f
	0, '!', 0, '#', '$', '%', '&', '\'', 0, 0, '*', '+', 0, '-', '.', 0,
	// 0x30..0x3f
	'0', '1', '2', '3', '4', '5', '6', '7', '8', '9', 0, 0, 0, 0, 0, 0,
	// 0x40..0x4f
	0, 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm', 'n', 'o',
	// 0x50..0x5f
	'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y', 'z', 0, 0, 0, '^', '_',
	// 0x60..0x6f
	'`', 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm', 'n', 'o',
	// 0x70..0x7f
	'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y', 'z', 0, '|', 0, '~', 0,
}

// HeaderName models http::header::HeaderName (always validated RFC 9110 token,
// lowercased ASCII, length 1..=65535). The inner field is unexported so
// mixed-case or invalid names cannot bypass validation.
type HeaderName struct {
	raw string
}

// ParseHeaderName validates and lowercases src using HEADER_CHARS from http 1.5.0.
func ParseHeaderName(src string) (HeaderName, error) {
	if len(src) == 0 || len(src) > maxHeaderNameLen {
		return HeaderName{}, ErrInvalidHeaderName
	}
	// Reuse already-normalized immutable names after validating every byte.
	for i := 0; i < len(src); i++ {
		mapped := headerChars[src[i]]
		if mapped == 0 {
			return HeaderName{}, ErrInvalidHeaderName
		}
		if mapped != src[i] {
			return ParseHeaderNameBytes([]byte(src))
		}
	}
	return HeaderName{raw: src}, nil
}

// ParseHeaderNameBytes validates and lowercases src using HEADER_CHARS from http 1.5.0.
func ParseHeaderNameBytes(src []byte) (HeaderName, error) {
	if len(src) == 0 || len(src) > maxHeaderNameLen {
		return HeaderName{}, ErrInvalidHeaderName
	}
	out := make([]byte, len(src))
	for i, b := range src {
		mapped := headerChars[b]
		if mapped == 0 {
			return HeaderName{}, ErrInvalidHeaderName
		}
		out[i] = mapped
	}
	return HeaderName{raw: string(out)}, nil
}

// MustParseHeaderName is a Go-only convenience helper that validates and
// lowercases src via ParseHeaderName, panicking on error.
// Unlike http::header::HeaderName::from_static (src/header/name.rs:1230-1255),
// it accepts and lowercases uppercase ASCII.
func MustParseHeaderName(src string) HeaderName {
	n, err := ParseHeaderName(src)
	if err != nil {
		panic(fmt.Sprintf("MustParseHeaderName(%q): %v", src, err))
	}
	return n
}

// String returns the lowercased header name.
func (n HeaderName) String() string { return n.raw }

// IsValid reports whether n was constructed from a valid header name.
func (n HeaderName) IsValid() bool { return n.raw != "" }
