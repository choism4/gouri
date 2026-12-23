// Copyright 2018-2021 the Deno authors. All rights reserved. MIT license.
//
// Translated from urlpattern 0.6.0, src/canonicalize_and_process.rs.

package urlpattern

import (
	"strings"

	gurl "github.com/choism4/gouri/internal/port/url"
)

type processType uint8

const (
	processPattern processType = iota
	processURL
)

func canonicalizeProtocol(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	u, err := gurl.Parse(value + "://dummy.test")
	if err != nil {
		return "", errURL(err)
	}
	return u.Scheme(), nil
}

func canonicalizeUsername(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	u, _ := gurl.Parse("http://dummy.test")
	_ = u.SetUsername(value)
	return u.Username(), nil
}

func canonicalizePassword(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	u, _ := gurl.Parse("http://dummy.test")
	_ = u.SetPassword(value, true)
	p, _ := u.Password()
	return p, nil
}

func canonicalizeHostname(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	u, _ := gurl.Parse("http://dummy.test")
	if err := u.QuirksSetHostname(value); err != nil {
		return "", errURL(gurl.ErrInvalidDomainCharacter)
	}
	return u.QuirksHostname(), nil
}

func canonicalizeIPv6Hostname(value string) (string, error) {
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		c := value[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex && c != '[' && c != ']' && c != ':' {
			return "", errURL(gurl.ErrInvalidIPv6Address)
		}
		if c >= 'A' && c <= 'F' {
			c += 0x20
		}
		b.WriteByte(c)
	}
	return b.String(), nil
}

func canonicalizePort(value string, protocol *string) (string, error) {
	if value == "" {
		return "", nil
	}
	proto := "dummy"
	if protocol != nil && *protocol != "" {
		proto = *protocol
	}
	u, err := gurl.Parse(proto + "://dummy.test")
	if err != nil {
		return "", errURL(err)
	}
	if err := u.QuirksSetPort(value); err != nil {
		return "", errURL(gurl.ErrInvalidPort)
	}
	return u.QuirksPort(), nil
}

func canonicalizePathname(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	leadingSlash := strings.HasPrefix(value, "/")
	modified := value
	if !leadingSlash {
		modified = "/-" + value
	}
	u, _ := gurl.Parse("http://dummy.test")
	u.SetPath(modified)
	pathname := u.QuirksPathname()
	if !leadingSlash && strings.HasPrefix(pathname, "/-") {
		pathname = pathname[2:]
	}
	return pathname, nil
}

func canonicalizeOpaquePathname(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	u, _ := gurl.Parse("data:dummy,test")
	u.SetPath(value)
	return u.QuirksPathname(), nil
}

func canonicalizeSearch(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	u, _ := gurl.Parse("http://dummy.test")
	u.SetQuery(value, true)
	q, _ := u.Query()
	return q, nil
}

func canonicalizeHash(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	u, _ := gurl.Parse("http://dummy.test")
	u.SetFragment(value, true)
	f, _ := u.Fragment()
	return f, nil
}

func processProtocolInit(value string, kind processType) (string, error) {
	stripped := strings.TrimSuffix(value, ":")
	if kind == processPattern {
		return stripped, nil
	}
	return canonicalizeProtocol(stripped)
}

func processUsernameInit(value string, kind processType) (string, error) {
	if kind == processPattern {
		return value, nil
	}
	return canonicalizeUsername(value)
}

func processPasswordInit(value string, kind processType) (string, error) {
	if kind == processPattern {
		return value, nil
	}
	return canonicalizePassword(value)
}

func processHostnameInit(value string, kind processType) (string, error) {
	if kind == processPattern {
		return value, nil
	}
	return canonicalizeHostname(value)
}

func processPortInit(portValue string, protocolValue *string, kind processType) (string, error) {
	if kind == processPattern {
		return portValue, nil
	}
	return canonicalizePort(portValue, protocolValue)
}

func processPathnameInit(pathnameValue string, protocolValue *string, kind processType) (string, error) {
	if kind == processPattern {
		return pathnameValue, nil
	}
	isNonOpaque := false
	if protocolValue != nil && (*protocolValue == "" || isSpecialScheme(*protocolValue)) {
		isNonOpaque = true
	} else {
		isNonOpaque = strings.HasPrefix(pathnameValue, "/")
	}
	if isNonOpaque {
		return canonicalizePathname(pathnameValue)
	}
	return canonicalizeOpaquePathname(pathnameValue)
}

func processSearchInit(value string, kind processType) (string, error) {
	stripped := strings.TrimPrefix(value, "?")
	if kind == processPattern {
		return stripped, nil
	}
	return canonicalizeSearch(stripped)
}

func processHashInit(value string, kind processType) (string, error) {
	stripped := strings.TrimPrefix(value, "#")
	if kind == processPattern {
		return stripped, nil
	}
	return canonicalizeHash(stripped)
}

func isSpecialScheme(scheme string) bool {
	switch scheme {
	case "http", "https", "ws", "wss", "ftp", "file":
		return true
	default:
		return false
	}
}

func specialSchemeDefaultPort(scheme string) (string, bool) {
	switch scheme {
	case "http", "ws":
		return "80", true
	case "https", "wss":
		return "443", true
	case "ftp":
		return "21", true
	default:
		return "", false
	}
}

func processBaseURL(input string, kind processType) string {
	if kind != processPattern {
		return input
	}
	return escapePatternString(input)
}

func escapePatternString(input string) string {
	var b strings.Builder
	b.Grow(len(input))
	for _, c := range input {
		switch c {
		case '+', '*', '?', ':', '{', '}', '(', ')', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}
