// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/uri/authority.rs.

package http

import "strings"

// Authority represents the authority component of a URI (http::uri::Authority).
type Authority struct {
	data string
}

// ParseAuthority parses a non-empty authority string.
func ParseAuthority(s string) (Authority, error) {
	return ParseAuthorityBytes([]byte(s))
}

// ParseAuthorityBytes parses a non-empty authority byte slice.
func ParseAuthorityBytes(s []byte) (Authority, error) {
	end, err := parseAuthorityNonEmpty(s)
	if err != nil {
		return Authority{}, err
	}
	if end != len(s) {
		return Authority{}, InvalidURI{kind: errInvalidURIChar}
	}
	return Authority{data: string(s)}, nil
}

func parseAuthorityNonEmpty(s []byte) (int, error) {
	if len(s) == 0 {
		return 0, InvalidURI{kind: errEmpty}
	}
	return parseAuthority(s)
}

// parseAuthority matches Authority::parse / validate_authority_bytes
// (src/uri/authority.rs:90-105,478-571).
func parseAuthority(s []byte) (int, error) {
	if len(s) == 0 {
		return 0, InvalidURI{kind: errEmpty}
	}

	var (
		colonCnt     uint32
		startBracket bool
		endBracket   bool
		hasPercent   bool
		atSignPos    = len(s)
		end          = len(s)
	)
	const maxColons uint32 = 8

	for i := 0; i < len(s); i++ {
		b := s[i]
		ch := uriChars[b]

		if ch == '/' || ch == '?' || ch == '#' {
			end = i
			break
		}

		if ch == 0 {
			if b == '%' {
				hasPercent = true
			} else {
				return 0, InvalidURI{kind: errInvalidURIChar}
			}
		} else if ch == ':' {
			if colonCnt >= maxColons {
				return 0, InvalidURI{kind: errInvalidAuthority}
			}
			colonCnt++
		} else if ch == '[' {
			if hasPercent || startBracket {
				return 0, InvalidURI{kind: errInvalidAuthority}
			}
			startBracket = true
		} else if ch == ']' {
			if !startBracket || endBracket {
				return 0, InvalidURI{kind: errInvalidAuthority}
			}
			endBracket = true
			colonCnt = 0
			hasPercent = false
		} else if ch == '@' {
			atSignPos = i
			colonCnt = 0
			hasPercent = false
		}
	}

	if startBracket != endBracket {
		return 0, InvalidURI{kind: errInvalidAuthority}
	}
	if colonCnt > 1 {
		return 0, InvalidURI{kind: errInvalidAuthority}
	}
	if end > 0 && atSignPos == end-1 {
		return 0, InvalidURI{kind: errInvalidAuthority}
	}
	if hasPercent {
		return 0, InvalidURI{kind: errInvalidAuthority}
	}
	return end, nil
}

// Host returns the host subcomponent (Authority::host, src/uri/authority.rs:440-457).
func (a Authority) Host() string {
	if a.data == "" {
		return ""
	}
	hostPort := a.data
	if i := strings.LastIndexByte(hostPort, '@'); i >= 0 {
		hostPort = hostPort[i+1:]
	}
	if hostPort[0] == '[' {
		i := strings.IndexByte(hostPort, ']')
		return hostPort[:i+1]
	}
	if i := strings.IndexByte(hostPort, ':'); i >= 0 {
		return hostPort[:i]
	}
	return hostPort
}

// Port returns the parsed port subcomponent if present (src/uri/authority.rs:177-182).
func (a Authority) Port() (Port, bool) {
	i := strings.LastIndexByte(a.data, ':')
	if i < 0 {
		return Port{}, false
	}
	return parsePort(a.data[i+1:])
}

// PortUint16 returns the port number as uint16 if present.
func (a Authority) PortUint16() (uint16, bool) {
	p, ok := a.Port()
	if !ok {
		return 0, false
	}
	return p.Uint16(), true
}

// String returns the authority string (Authority::as_str / Display).
func (a Authority) String() string { return a.data }

// Equal compares two authorities ASCII case-insensitively (Authority::eq).
func (a Authority) Equal(other Authority) bool {
	return eqIgnoreASCIICase(a.data, other.data)
}

// EqualString compares a with str ASCII case-insensitively.
func (a Authority) EqualString(str string) bool {
	return eqIgnoreASCIICase(a.data, str)
}
