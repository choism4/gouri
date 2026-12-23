// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/uri/mod.rs.

package http

import "unicode/utf8"

// maxURILen is (u16::MAX - 1) = 65534 (src/uri/mod.rs:144).
const maxURILen = 0xffff - 1

type uriErrorKind uint8

const (
	errInvalidURIChar uriErrorKind = iota + 1
	errInvalidScheme
	errInvalidAuthority
	errInvalidPort
	errInvalidFormat
	errSchemeMissing
	errAuthorityMissing
	errPathAndQueryMissing
	errPathDoesNotStartWithSlash
	errTooLong
	errEmpty
	errSchemeTooLong
)

// InvalidURI matches http::uri::InvalidUri (src/uri/mod.rs:1066-1091).
type InvalidURI struct {
	kind uriErrorKind
}

func (e InvalidURI) isEmpty() bool { return e.kind == errEmpty }

func (e InvalidURI) Error() string {
	switch e.kind {
	case errInvalidURIChar:
		return "invalid uri character"
	case errInvalidScheme:
		return "invalid scheme"
	case errInvalidAuthority:
		return "invalid authority"
	case errInvalidPort:
		return "invalid port"
	case errInvalidFormat:
		return "invalid format"
	case errSchemeMissing:
		return "scheme missing"
	case errAuthorityMissing:
		return "authority missing"
	case errPathAndQueryMissing:
		return "path missing"
	case errPathDoesNotStartWithSlash:
		return "path does not start with slash"
	case errTooLong:
		return "uri too long"
	case errEmpty:
		return "empty string"
	case errSchemeTooLong:
		return "scheme too long"
	default:
		return "invalid uri"
	}
}

// InvalidURIParts matches http::uri::InvalidUriParts.
type InvalidURIParts struct {
	inner InvalidURI
}

func (e InvalidURIParts) Error() string { return e.inner.Error() }
func (e InvalidURIParts) Unwrap() error { return e.inner }

// URI_CHARS matches http 1.5.0 src/uri/mod.rs:152-182.
var uriChars = [256]byte{
	// 0x00..0x1f
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	// 0x20..0x2f
	0, '!', 0, '#', '$', 0, '&', '\'', '(', ')', '*', '+', ',', '-', '.', '/',
	// 0x30..0x3f
	'0', '1', '2', '3', '4', '5', '6', '7', '8', '9', ':', ';', 0, '=', 0, '?',
	// 0x40..0x4f
	'@', 'A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J', 'K', 'L', 'M', 'N', 'O',
	// 0x50..0x5f
	'P', 'Q', 'R', 'S', 'T', 'U', 'V', 'W', 'X', 'Y', 'Z', '[', 0, ']', 0, '_',
	// 0x60..0x6f
	0, 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm', 'n', 'o',
	// 0x70..0x7f
	'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y', 'z', 0, 0, 0, '~', 0,
}

// URIParts holds the components of a URI (http::uri::Parts).
type URIParts struct {
	Scheme       *Scheme
	Authority    *Authority
	PathAndQuery *PathAndQuery
}

// URI represents an HTTP request URI (http::Uri).
type URI struct {
	scheme       Scheme
	authority    Authority
	pathAndQuery PathAndQuery
}

// DefaultURI returns Uri::default(), which represents "/".
func DefaultURI() URI {
	return URI{pathAndQuery: slashPathAndQuery()}
}

// URIFromParts validates and constructs a URI from parts (src/uri/mod.rs:236-269).
func URIFromParts(src URIParts) (URI, error) {
	if src.Scheme != nil {
		if src.Authority == nil {
			return URI{}, InvalidURIParts{inner: InvalidURI{kind: errAuthorityMissing}}
		}
		if src.PathAndQuery == nil {
			return URI{}, InvalidURIParts{inner: InvalidURI{kind: errPathAndQueryMissing}}
		}
	} else if src.Authority != nil && src.PathAndQuery != nil {
		return URI{}, InvalidURIParts{inner: InvalidURI{kind: errSchemeMissing}}
	}

	var u URI
	if src.Scheme != nil {
		u.scheme = *src.Scheme
	}
	if src.Authority != nil {
		u.authority = *src.Authority
	}
	if src.PathAndQuery != nil {
		u.pathAndQuery = *src.PathAndQuery
	} else {
		u.pathAndQuery = emptyPathAndQuery()
	}
	return u, nil
}

// ParseURI parses a URI string (matching Uri::from_str).
func ParseURI(s string) (URI, error) {
	return ParseURIBytes([]byte(s))
}

// ParseURIBytes parses a URI byte slice (matching Uri::from_shared).
func ParseURIBytes(s []byte) (URI, error) {
	if len(s) > maxURILen {
		return URI{}, InvalidURI{kind: errTooLong}
	}
	switch len(s) {
	case 0:
		return URI{}, InvalidURI{kind: errEmpty}
	case 1:
		switch s[0] {
		case '/':
			return URI{pathAndQuery: slashPathAndQuery()}, nil
		case '*':
			return URI{pathAndQuery: starPathAndQuery()}, nil
		default:
			auth, err := ParseAuthorityBytes(s)
			if err != nil {
				return URI{}, err
			}
			return URI{authority: auth, pathAndQuery: emptyPathAndQuery()}, nil
		}
	}

	if s[0] == '/' {
		pq, err := ParsePathAndQueryBytes(s)
		if err != nil {
			return URI{}, err
		}
		return URI{pathAndQuery: pq}, nil
	}

	return parseFullURI(s)
}

func parseFullURI(s []byte) (URI, error) {
	scheme, consumed, err := parseSchemePrefix(s)
	if err != nil {
		return URI{}, err
	}
	s = s[consumed:]

	authorityEnd, err := parseAuthority(s)
	if err != nil {
		return URI{}, err
	}

	if scheme.isNone() {
		if authorityEnd != len(s) {
			return URI{}, InvalidURI{kind: errInvalidFormat}
		}
		if !utf8.Valid(s) {
			return URI{}, InvalidURI{kind: errInvalidURIChar}
		}
		return URI{
			authority:    Authority{data: string(s)},
			pathAndQuery: emptyPathAndQuery(),
		}, nil
	}

	if authorityEnd == 0 {
		return URI{}, InvalidURI{kind: errInvalidFormat}
	}

	authBytes := s[:authorityEnd]
	rest := s[authorityEnd:]

	var pq PathAndQuery
	if len(rest) == 0 {
		pq = slashPathAndQuery()
	} else {
		pq, err = ParsePathAndQueryBytes(rest)
		if err != nil {
			return URI{}, err
		}
	}

	return URI{
		scheme:       scheme,
		authority:    Authority{data: string(authBytes)},
		pathAndQuery: pq,
	}, nil
}

func (u URI) hasPath() bool {
	return u.pathAndQuery.data != "" || !u.scheme.isNone()
}

// IntoParts decomposes u into URIParts (Uri::into_parts).
func (u URI) IntoParts() URIParts {
	var parts URIParts
	if u.hasPath() {
		pq := u.pathAndQuery
		parts.PathAndQuery = &pq
	}
	if !u.scheme.isNone() {
		sc := u.scheme
		parts.Scheme = &sc
	}
	if u.authority.data != "" {
		a := u.authority
		parts.Authority = &a
	}
	return parts
}

// PathAndQuery returns the PathAndQuery component if present.
func (u URI) PathAndQuery() (PathAndQuery, bool) {
	if !u.scheme.isNone() || u.authority.data == "" {
		return u.pathAndQuery, true
	}
	return PathAndQuery{}, false
}

// Path returns the path component ("" for authority-only URIs, "/" if empty with scheme).
func (u URI) Path() string {
	if u.hasPath() {
		return u.pathAndQuery.Path()
	}
	return ""
}

// Scheme returns the Scheme component if present.
func (u URI) Scheme() (Scheme, bool) {
	if u.scheme.isNone() {
		return Scheme{}, false
	}
	return u.scheme, true
}

// SchemeStr returns the scheme string and true, or ("", false).
func (u URI) SchemeStr() (string, bool) {
	if u.scheme.isNone() {
		return "", false
	}
	return u.scheme.String(), true
}

// Authority returns the Authority component if present.
func (u URI) Authority() (Authority, bool) {
	if u.authority.data == "" {
		return Authority{}, false
	}
	return u.authority, true
}

// Host returns the host subcomponent and true, or ("", false).
func (u URI) Host() (string, bool) {
	a, ok := u.Authority()
	if !ok {
		return "", false
	}
	return a.Host(), true
}

// Port returns the Port subcomponent if present.
func (u URI) Port() (Port, bool) {
	a, ok := u.Authority()
	if !ok {
		return Port{}, false
	}
	return a.Port()
}

// PortUint16 returns the numeric port if present.
func (u URI) PortUint16() (uint16, bool) {
	p, ok := u.Port()
	if !ok {
		return 0, false
	}
	return p.Uint16(), true
}

// Query returns the query string (after '?') and true, or ("", false).
func (u URI) Query() (string, bool) {
	return u.pathAndQuery.Query()
}

// Equal compares two URIs matching PartialEq for Uri (src/uri/mod.rs:902-920).
func (u URI) Equal(other URI) bool {
	s1, ok1 := u.Scheme()
	s2, ok2 := other.Scheme()
	if ok1 != ok2 || (ok1 && !s1.Equal(s2)) {
		return false
	}
	a1, ok1 := u.Authority()
	a2, ok2 := other.Authority()
	if ok1 != ok2 || (ok1 && !a1.Equal(a2)) {
		return false
	}
	if u.Path() != other.Path() {
		return false
	}
	q1, ok1 := u.Query()
	q2, ok2 := other.Query()
	if ok1 != ok2 || (ok1 && q1 != q2) {
		return false
	}
	return true
}

// EqualString matches PartialEq<str> for Uri (src/uri/mod.rs:922-991).
func (u URI) EqualString(other string) bool {
	b := []byte(other)
	absolute := false

	if scheme, ok := u.Scheme(); ok {
		sc := scheme.String()
		absolute = true
		if len(b) < len(sc)+3 {
			return false
		}
		if !eqIgnoreASCIICaseBytes([]byte(sc), b[:len(sc)]) {
			return false
		}
		b = b[len(sc):]
		if b[0] != ':' || b[1] != '/' || b[2] != '/' {
			return false
		}
		b = b[3:]
	}

	if auth, ok := u.Authority(); ok {
		ad := auth.data
		absolute = true
		if len(b) < len(ad) {
			return false
		}
		if !eqIgnoreASCIICaseBytes([]byte(ad), b[:len(ad)]) {
			return false
		}
		b = b[len(ad):]
	}

	path := u.Path()
	if len(b) < len(path) || string(b[:len(path)]) != path {
		if absolute && path == "/" {
			// PathAndQuery may be omitted on absolute URIs.
		} else {
			return false
		}
	} else {
		b = b[len(path):]
	}

	if query, ok := u.Query(); ok {
		if len(b) == 0 {
			return query == ""
		}
		if b[0] != '?' {
			return false
		}
		b = b[1:]
		if len(b) < len(query) || string(b[:len(query)]) != query {
			return false
		}
		b = b[len(query):]
	}

	return len(b) == 0 || b[0] == '#'
}

// String formats u matching Display for Uri (src/uri/mod.rs:1022-1040).
// Note: fragments are never included; absolute URIs with empty path emit "/".
func (u URI) String() string {
	var out string
	if sc, ok := u.SchemeStr(); ok {
		out += sc + "://"
	}
	if a, ok := u.Authority(); ok {
		out += a.String()
	}
	out += u.Path()
	if q, ok := u.Query(); ok {
		out += "?" + q
	}
	return out
}
