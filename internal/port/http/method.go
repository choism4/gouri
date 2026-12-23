// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/method.rs.

package http

// ErrInvalidMethod matches http::method::InvalidMethod (src/method.rs:321).
type InvalidMethod struct{}

func (InvalidMethod) Error() string { return "invalid HTTP method" }

// ErrInvalidMethod is the sentinel value for InvalidMethod.
var ErrInvalidMethod error = InvalidMethod{}

// Method represents an HTTP request method (http::Method).
// Standard methods are defined as constants; custom methods preserve exact case.
type Method struct {
	raw string
}

// Standard HTTP methods matching http 1.5.0 src/method.rs:73-101.
var (
	MethodGET     = Method{raw: "GET"}
	MethodPOST    = Method{raw: "POST"}
	MethodPUT     = Method{raw: "PUT"}
	MethodDELETE  = Method{raw: "DELETE"}
	MethodHEAD    = Method{raw: "HEAD"}
	MethodOPTIONS = Method{raw: "OPTIONS"}
	MethodCONNECT = Method{raw: "CONNECT"}
	MethodPATCH   = Method{raw: "PATCH"}
	MethodTRACE   = Method{raw: "TRACE"}
	MethodQUERY   = Method{raw: "QUERY"}
)

// DefaultMethod returns Method::default() (GET).
func DefaultMethod() Method { return MethodGET }

// METHOD_CHARS matches src/method.rs:384-416 (RFC 9110 tchar, case preserved).
var methodChars = [256]byte{
	// 0x00..0x1f
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	// 0x20..0x2f
	0, '!', 0, '#', '$', '%', '&', '\'', 0, 0, '*', '+', 0, '-', '.', 0,
	// 0x30..0x3f
	'0', '1', '2', '3', '4', '5', '6', '7', '8', '9', 0, 0, 0, 0, 0, 0,
	// 0x40..0x4f
	0, 'A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J', 'K', 'L', 'M', 'N', 'O',
	// 0x50..0x5f
	'P', 'Q', 'R', 'S', 'T', 'U', 'V', 'W', 'X', 'Y', 'Z', 0, 0, 0, '^', '_',
	// 0x60..0x6f
	'`', 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm', 'n', 'o',
	// 0x70..0x7f
	'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y', 'z', 0, '|', 0, '~', 0,
}

// ParseMethodBytes validates src as an HTTP method token (src/method.rs:104).
// Custom method casing is preserved; empty strings and invalid bytes return InvalidMethod.
func ParseMethodBytes(src []byte) (Method, error) {
	if len(src) == 0 {
		return Method{}, InvalidMethod{}
	}
	for _, b := range src {
		if methodChars[b] == 0 {
			return Method{}, InvalidMethod{}
		}
	}
	return Method{raw: string(src)}, nil
}

// ParseMethod validates s as an HTTP method token.
func ParseMethod(s string) (Method, error) {
	return ParseMethodBytes([]byte(s))
}

// String returns the method string (matching Method::as_str / Display).
func (m Method) String() string { return m.raw }

// IsValid reports whether m is a non-empty valid method.
func (m Method) IsValid() bool { return m.raw != "" }

// IsSafe reports whether m is safe per src/method.rs:155-157.
func (m Method) IsSafe() bool {
	switch m.raw {
	case "GET", "HEAD", "OPTIONS", "TRACE", "QUERY":
		return true
	default:
		return false
	}
}

// IsIdempotent reports whether m is idempotent per src/method.rs:164-169.
func (m Method) IsIdempotent() bool {
	switch m.raw {
	case "PUT", "DELETE":
		return true
	default:
		return m.IsSafe()
	}
}
