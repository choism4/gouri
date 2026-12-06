package protocol

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"strings"
)

var (
	// ErrInvalidPath indicates a malformed or unsafe request path (e.g. path traversal).
	ErrInvalidPath = fmt.Errorf("%w: invalid asset path", fs.ErrInvalid)

	// ErrForbidden indicates an access attempt outside configured local file roots.
	ErrForbidden = fmt.Errorf("%w: path outside allowed roots", fs.ErrPermission)

	// ErrInvalidDevURL indicates that the configured development server URL is invalid.
	ErrInvalidDevURL = errors.New("protocol: invalid dev URL")

	// ErrUpstreamUnavailable indicates that the development server could not be reached.
	ErrUpstreamUnavailable = errors.New("protocol: dev upstream unavailable")
)

// extractURLPath extracts the raw path and query string from either a full URL
// (e.g. "gouri://localhost/app.js?v=1") or a relative/absolute path ("/app.js?v=1").
func extractURLPath(raw string) (rawPath string, rawQuery string, err error) {
	trimmed := strings.TrimSpace(raw)
	if strings.Contains(trimmed, "://") {
		u, parseErr := url.Parse(trimmed)
		if parseErr != nil {
			return "", "", fmt.Errorf("%w: %v", ErrInvalidPath, parseErr)
		}
		return u.EscapedPath(), u.RawQuery, nil
	}
	if idx := strings.IndexByte(trimmed, '#'); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	p, q, _ := strings.Cut(trimmed, "?")
	return p, q, nil
}

// hasUnsafePathTokens reports whether s contains null bytes, backslashes, or any ".." segment.
func hasUnsafePathTokens(s string) bool {
	if strings.ContainsRune(s, '\x00') || strings.ContainsRune(s, '\\') {
		return true
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// cleanRelativePath validates and normalizes rawPath against path traversal, returning
// a clean fs.FS-compatible relative path (or "" for root).
func cleanRelativePath(rawPath string) (string, error) {
	p, _, err := extractURLPath(rawPath)
	if err != nil {
		return "", err
	}
	if hasUnsafePathTokens(p) {
		return "", fmt.Errorf("%w: path traversal rejected", ErrInvalidPath)
	}
	unescaped, err := url.PathUnescape(p)
	if err != nil {
		return "", fmt.Errorf("%w: invalid percent encoding: %v", ErrInvalidPath, err)
	}
	if hasUnsafePathTokens(unescaped) {
		return "", fmt.Errorf("%w: path traversal rejected", ErrInvalidPath)
	}

	cleaned := path.Clean("/" + unescaped)
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "." {
		cleaned = ""
	}
	if cleaned != "" && !fs.ValidPath(cleaned) {
		return "", fmt.Errorf("%w: %q", ErrInvalidPath, rawPath)
	}
	return cleaned, nil
}
