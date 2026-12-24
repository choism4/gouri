package desktopadapter

import (
	"errors"
	"strconv"
	"strings"

	porturl "github.com/choism4/gouri/internal/port/url"
)

func hasSenderOrigin(u *porturl.URL) bool {
	return u != nil && u.HasHost() && !u.CannotBeABase()
}

func hasUserInfo(u *porturl.URL) bool {
	if u.Username() != "" {
		return true
	}
	_, hasPass := u.Password()
	return hasPass
}

// parseStrictOrigin parses an origin URL for app.useTauriOrigin mode and
// rejects forms that must never gain origin privileges via URL normalization:
// whitespace, missing scheme separator, uppercase scheme or host, userinfo,
// trailing dot in host, path/query/fragment/backslash, empty or leading-zero
// port, port 0, and explicit default ports (:80 on http, :443 on https).
func parseStrictOrigin(raw string) (*porturl.URL, error) {
	if !hasStrictOriginSyntax(raw) {
		return nil, errors.New("Origin header is not a valid URL")
	}
	u, err := porturl.Parse(raw)
	if err != nil || !hasSenderOrigin(u) || hasUserInfo(u) || strings.HasSuffix(u.HostStr(), ".") {
		return nil, errors.New("Origin header is not a valid URL")
	}
	return u, nil
}

func hasStrictOriginSyntax(raw string) bool {
	if raw == "" || strings.TrimSpace(raw) != raw {
		return false
	}
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok || scheme == "" || rest == "" {
		return false
	}
	for i := 0; i < len(scheme); i++ {
		c := scheme[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLower {
			return false
		}
		if !isLower && !isDigit && c != '+' && c != '-' && c != '.' {
			return false
		}
	}
	if strings.ContainsAny(rest, "/?#\\") {
		return false
	}
	if strings.ContainsRune(rest, '@') {
		return false
	}
	host := rest
	if strings.HasPrefix(host, "[") {
		end := strings.IndexByte(host, ']')
		if end < 0 {
			return false
		}
		for i := 1; i < end; i++ {
			if host[i] >= 'A' && host[i] <= 'Z' {
				return false
			}
		}
		after := host[end+1:]
		if after != "" {
			if !strings.HasPrefix(after, ":") || !isStrictNonDefaultPort(scheme, after[1:]) {
				return false
			}
		}
		return true
	}
	if colon := strings.IndexByte(host, ':'); colon >= 0 {
		if strings.IndexByte(host[colon+1:], ':') >= 0 {
			return false
		}
		if !isStrictNonDefaultPort(scheme, host[colon+1:]) {
			return false
		}
		host = host[:colon]
	}
	if host == "" || strings.HasSuffix(host, ".") {
		return false
	}
	for i := 0; i < len(host); i++ {
		if host[i] >= 'A' && host[i] <= 'Z' {
			return false
		}
	}
	return true
}

func isStrictNonDefaultPort(scheme, port string) bool {
	if port == "" || (len(port) > 1 && port[0] == '0') {
		return false
	}
	for i := 0; i < len(port); i++ {
		if port[i] < '0' || port[i] > '9' {
			return false
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return false
	}
	if (scheme == "http" && n == 80) || (scheme == "https" && n == 443) {
		return false
	}
	return true
}
