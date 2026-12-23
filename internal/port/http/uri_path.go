// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/uri/path.rs.

package http

import "unicode/utf8"

const pathNone uint16 = 0xffff

const (
	classValid    uint8 = 0
	classQuery    uint8 = 1
	classFragment uint8 = 2
	classHigh     uint8 = 3
	classInvalid  uint8 = 4
)

var (
	pathMap  = buildPathMap()
	queryMap = buildQueryMap()
)

func buildPathMap() [256]uint8 {
	var t [256]uint8
	for i := 0; i < 256; i++ {
		b := byte(i)
		switch {
		case b == '?':
			t[i] = classQuery
		case b == '#':
			t[i] = classFragment
		case b == 0x21 || (b >= 0x24 && b <= 0x3B) || b == 0x3D || (b >= 0x40 && b <= 0x5F) || (b >= 0x61 && b <= 0x7A) || b == 0x7C || b == 0x7E:
			t[i] = classValid
		case b >= 0x80:
			t[i] = classHigh
		case b == '"' || b == '{' || b == '}':
			// Accepted for parity with http 1.5.0 (e.g. JSON embedded in path).
			t[i] = classValid
		default:
			t[i] = classInvalid
		}
	}
	return t
}

func buildQueryMap() [256]uint8 {
	var t [256]uint8
	for i := 0; i < 256; i++ {
		b := byte(i)
		switch {
		case b == '#':
			t[i] = classFragment
		case b == 0x21 || (b >= 0x24 && b <= 0x3B) || b == 0x3D || (b >= 0x3F && b <= 0x7E):
			t[i] = classValid
		case b >= 0x80:
			t[i] = classHigh
		default:
			t[i] = classInvalid
		}
	}
	return t
}

type scannedPath struct {
	query          uint16
	hasFragment    bool
	fragment       uint16
	isMaybeNotUTF8 bool
}

func scanPathAndQuery(b []byte) (scannedPath, uriErrorKind, bool) {
	if len(b) == 0 {
		return scannedPath{}, errEmpty, false
	}
	if len(b) > maxURILen {
		return scannedPath{}, errTooLong, false
	}
	if len(b) == 1 && b[0] == '*' {
		return scannedPath{query: pathNone}, 0, true
	}
	if b[0] != '/' && b[0] != '?' && b[0] != '#' {
		return scannedPath{}, errPathDoesNotStartWithSlash, false
	}

	s := scannedPath{query: pathNone}
	i := 0
	for i < len(b) {
		switch pathMap[b[i]] {
		case classValid:
		case classQuery:
			s.query = uint16(i)
			i++
			goto scanQuery
		case classFragment:
			s.hasFragment = true
			s.fragment = uint16(i)
			return s, 0, true
		case classHigh:
			s.isMaybeNotUTF8 = true
		default:
			return scannedPath{}, errInvalidURIChar, false
		}
		i++
	}

scanQuery:
	if s.query != pathNone {
		for i < len(b) {
			switch queryMap[b[i]] {
			case classValid:
			case classHigh:
				s.isMaybeNotUTF8 = true
			case classFragment:
				s.hasFragment = true
				s.fragment = uint16(i)
				return s, 0, true
			default:
				return scannedPath{}, errInvalidURIChar, false
			}
			i++
		}
	}
	return s, 0, true
}

// PathAndQuery represents the path and optional query of a URI (http::uri::PathAndQuery).
// Fragments are silently truncated on parse (matching PathAndQuery::from_shared).
type PathAndQuery struct {
	data  string
	query uint16
	set   bool
}

func emptyPathAndQuery() PathAndQuery {
	return PathAndQuery{data: "", query: pathNone, set: true}
}

func slashPathAndQuery() PathAndQuery {
	return PathAndQuery{data: "/", query: pathNone, set: true}
}

func starPathAndQuery() PathAndQuery {
	return PathAndQuery{data: "*", query: pathNone, set: true}
}

// ParsePathAndQuery parses a path-and-query string (truncating any fragment).
func ParsePathAndQuery(s string) (PathAndQuery, error) {
	return ParsePathAndQueryBytes([]byte(s))
}

// ParsePathAndQueryBytes parses a path-and-query byte slice (truncating any fragment).
func ParsePathAndQueryBytes(src []byte) (PathAndQuery, error) {
	sc, ek, ok := scanPathAndQuery(src)
	if !ok {
		return PathAndQuery{}, InvalidURI{kind: ek}
	}
	if sc.hasFragment {
		src = src[:sc.fragment]
	}
	if sc.isMaybeNotUTF8 && !utf8.Valid(src) {
		return PathAndQuery{}, InvalidURI{kind: errInvalidURIChar}
	}
	return PathAndQuery{data: string(src), query: sc.query, set: true}, nil
}

// Path returns the path component, coerced to "/" if empty (PathAndQuery::path).
func (p PathAndQuery) Path() string {
	var ret string
	if !p.set || p.query == pathNone {
		ret = p.data
	} else {
		ret = p.data[:p.query]
	}
	if ret == "" {
		return "/"
	}
	return ret
}

// Query returns the query string (after '?') and true, or ("", false).
func (p PathAndQuery) Query() (string, bool) {
	if !p.set || p.query == pathNone {
		return "", false
	}
	return p.data[int(p.query)+1:], true
}

// AsStr returns the path and query string, coerced to "/" if empty (PathAndQuery::as_str).
func (p PathAndQuery) AsStr() string {
	if p.data == "" {
		return "/"
	}
	return p.data
}

// String formats p matching Display for PathAndQuery (src/uri/path.rs:277-289).
func (p PathAndQuery) String() string {
	if p.data == "" {
		return "/"
	}
	if p.data[0] == '/' || p.data[0] == '*' {
		return p.data
	}
	return "/" + p.data
}

// Equal compares two PathAndQuery values by underlying data.
func (p PathAndQuery) Equal(other PathAndQuery) bool {
	return p.data == other.data
}
