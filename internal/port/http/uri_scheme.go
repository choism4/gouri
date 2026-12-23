// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/uri/scheme.rs.

package http

const maxSchemeLen = 64

type schemeKind uint8

const (
	schemeNone schemeKind = iota
	schemeHTTP
	schemeHTTPS
	schemeOther
)

// Scheme represents the scheme component of a URI (http::uri::Scheme).
// Standard http and https schemes canonicalize to lowercase; custom schemes
// preserve their parsed casing while Equal compares ASCII case-insensitively.
type Scheme struct {
	kind  schemeKind
	other string
}

// Standard URI schemes.
var (
	SchemeHTTP  = Scheme{kind: schemeHTTP}
	SchemeHTTPS = Scheme{kind: schemeHTTPS}
)

// SCHEME_CHARS matches http 1.5.0 src/uri/scheme.rs:205-238 (includes '~').
var schemeChars = [256]byte{
	// 0x00..0x1f
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	// 0x20..0x2f
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, '+', 0, '-', '.', 0,
	// 0x30..0x3f
	'0', '1', '2', '3', '4', '5', '6', '7', '8', '9', ':', 0, 0, 0, 0, 0,
	// 0x40..0x4f
	0, 'A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J', 'K', 'L', 'M', 'N', 'O',
	// 0x50..0x5f
	'P', 'Q', 'R', 'S', 'T', 'U', 'V', 'W', 'X', 'Y', 'Z', 0, 0, 0, 0, 0,
	// 0x60..0x6f
	0, 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm', 'n', 'o',
	// 0x70..0x7f
	'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y', 'z', 0, 0, 0, '~', 0,
}

func (s Scheme) isNone() bool { return s.kind == schemeNone }

// String returns the scheme text (Scheme::as_str).
func (s Scheme) String() string {
	switch s.kind {
	case schemeHTTP:
		return "http"
	case schemeHTTPS:
		return "https"
	case schemeOther:
		return s.other
	default:
		return ""
	}
}

// Equal compares two schemes ASCII case-insensitively (Scheme::eq).
func (s Scheme) Equal(other Scheme) bool {
	if s.kind == schemeHTTP && other.kind == schemeHTTP {
		return true
	}
	if s.kind == schemeHTTPS && other.kind == schemeHTTPS {
		return true
	}
	if s.kind == schemeOther && other.kind == schemeOther {
		return eqIgnoreASCIICase(s.other, other.other)
	}
	return false
}

// EqualString compares s with str ASCII case-insensitively.
func (s Scheme) EqualString(str string) bool {
	return eqIgnoreASCIICase(s.String(), str)
}

// ParseScheme validates an exact scheme string (src/uri/scheme.rs:241-269).
func ParseScheme(s string) (Scheme, error) {
	return ParseSchemeBytes([]byte(s))
}

// ParseSchemeBytes validates an exact scheme byte slice.
// Upstream quirk (http 1.5.0 src/uri/scheme.rs:241-269): empty input returns
// Ok(Scheme{other: ""}) rather than an error.
func ParseSchemeBytes(s []byte) (Scheme, error) {
	if string(s) == "http" {
		return SchemeHTTP, nil
	}
	if string(s) == "https" {
		return SchemeHTTPS, nil
	}
	if len(s) > maxSchemeLen {
		return Scheme{}, InvalidURI{kind: errSchemeTooLong}
	}
	for _, b := range s {
		c := schemeChars[b]
		if c == ':' || c == 0 {
			return Scheme{}, InvalidURI{kind: errInvalidScheme}
		}
	}
	return Scheme{kind: schemeOther, other: string(s)}, nil
}

// parseSchemePrefix matches Scheme2::parse (src/uri/scheme.rs:271-319).
// Returns the parsed scheme and the number of bytes consumed (including "://").
func parseSchemePrefix(s []byte) (Scheme, int, error) {
	if len(s) >= 7 && eqIgnoreASCIICaseBytes(s[:7], []byte("http://")) {
		return SchemeHTTP, 7, nil
	}
	if len(s) >= 8 && eqIgnoreASCIICaseBytes(s[:8], []byte("https://")) {
		return SchemeHTTPS, 8, nil
	}
	if len(s) > 3 {
		for i := 0; i < len(s); i++ {
			c := schemeChars[s[i]]
			if c == ':' {
				if len(s) < i+3 {
					break
				}
				if s[i+1] != '/' || s[i+2] != '/' {
					break
				}
				if i > maxSchemeLen {
					return Scheme{}, 0, InvalidURI{kind: errSchemeTooLong}
				}
				return Scheme{kind: schemeOther, other: string(s[:i])}, i + 3, nil
			}
			if c == 0 {
				break
			}
		}
	}
	return Scheme{}, 0, nil
}

func eqIgnoreASCIICase(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		if toASCIILower(a[i]) != toASCIILower(b[i]) {
			return false
		}
	}
	return true
}

func eqIgnoreASCIICaseBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		if toASCIILower(a[i]) != toASCIILower(b[i]) {
			return false
		}
	}
	return true
}

func toASCIILower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}
