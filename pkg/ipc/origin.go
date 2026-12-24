package ipc

import (
	"net/url"
	"runtime"
	"strings"
)

// DefaultLocalOrigins are the origins every application owns: its gouri://
// protocol and, on Windows, where WebView2 answers it from the same handler,
// the http(s)://gouri.localhost form. Development servers and local HTTP
// servers are not in this list. The runtime adds exactly the configured devUrl
// while the application is being developed, and the origins the application
// names with runtime.WithLocalOrigins.
var DefaultLocalOrigins = defaultLocalOrigins(runtime.GOOS)

func defaultLocalOrigins(goos string) []string {
	if goos == "windows" {
		return []string{"gouri://localhost", "http://gouri.localhost", "https://gouri.localhost"}
	}
	return []string{"gouri://localhost"}
}

// aboutBlank is the opaque origin of a document loaded from an HTML string
// (Window.LoadHTML without a base URL). Any page can create such a document,
// so it is local only where the runtime confirms that the application loaded it.
const aboutBlank = "about:blank"

// originPattern is a URL pattern split into the parts that are compared.
type originPattern struct {
	scheme, host, port, path string
}

// parseOriginPattern splits scheme://host[:port][/path]. The port may be "*".
// A user name in the pattern is dropped: it is not part of an origin.
func parseOriginPattern(pat string) (originPattern, bool) {
	scheme, rest, ok := strings.Cut(pat, "://")
	if !ok || scheme == "" || strings.ContainsAny(scheme, "/?#@:") {
		return originPattern{}, false
	}
	p := originPattern{scheme: strings.ToLower(scheme)}
	authority := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority, p.path = rest[:i], rest[i:]
	}
	if i := strings.IndexAny(p.path, "?#"); i >= 0 {
		p.path = p.path[:i]
	}
	if i := strings.LastIndexByte(authority, '@'); i >= 0 {
		authority = authority[i+1:]
	}
	host, port := authority, ""
	if strings.HasPrefix(authority, "[") {
		end := strings.IndexByte(authority, ']')
		if end < 0 {
			return originPattern{}, false
		}
		host = authority[1:end]
		after := authority[end+1:]
		if after != "" && !strings.HasPrefix(after, ":") {
			return originPattern{}, false
		}
		port = strings.TrimPrefix(after, ":")
	} else if i := strings.IndexByte(authority, ':'); i >= 0 {
		host, port = authority[:i], authority[i+1:]
	}
	if port != "*" && strings.Trim(port, "0123456789") != "" {
		return originPattern{}, false
	}
	path, err := url.PathUnescape(p.path)
	if err != nil {
		return originPattern{}, false
	}
	p.path = path
	p.host = strings.ToLower(host)
	p.port = dropDefaultPort(p.scheme, port)
	return p, true
}

func dropDefaultPort(scheme, port string) string {
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		return ""
	}
	return port
}

// MatchOriginList reports whether (origin, pageURL) matches any pattern in patterns.
func MatchOriginList(patterns []string, origin, pageURL string) bool {
	for _, pat := range patterns {
		if MatchOrigin(pat, origin, pageURL) {
			return true
		}
	}
	return false
}

// MatchOrigin reports whether a single origin/URL pattern matches the caller's
// origin or pageURL. Scheme, host, port and path are compared one by one; a
// pattern is never compared with the text of the address, and an address with
// a user name or password is judged by its real host.
//
// Supported pattern forms:
//   - "*" (any origin)
//   - "gouri://localhost", "https://trusted.example.com" (exact scheme + host)
//   - "http://localhost:*" (wildcard port)
//   - "https://*.example.com" (subdomain wildcard)
//   - "https://trusted.example.com/app/*" (path glob against pageURL)
//   - "about:blank" and other opaque origins (exact)
//
// Anything else matches nothing.
func MatchOrigin(pattern, origin, pageURL string) bool {
	pat := strings.TrimSpace(pattern)
	if pat == "" {
		return false
	}
	if pat == "*" {
		return true
	}
	caller := strings.TrimSpace(origin)
	if caller == "" {
		caller = OriginFromURL(pageURL)
	}
	if caller == "" {
		return false
	}
	if !strings.Contains(pat, "://") {
		// Opaque origins only ever match exactly; otherwise about:blank would
		// match every about: origin, including sandboxed about:srcdoc frames.
		return strings.Contains(pat, ":") && strings.EqualFold(pat, caller)
	}
	p, ok := parseOriginPattern(pat)
	if !ok {
		return false
	}
	callerURL, err := url.Parse(caller)
	if err != nil || callerURL.Scheme == "" {
		return false
	}
	scheme := strings.ToLower(callerURL.Scheme)

	if p.scheme == "file" {
		if scheme != "file" || p.host != "" || callerURL.Hostname() != "" {
			return false
		}
		if p.path == "" || p.path == "/" || p.path == "/*" {
			return true
		}
		page, err := url.Parse(strings.TrimSpace(pageURL))
		return err == nil && strings.EqualFold(page.Scheme, "file") && page.Host == "" &&
			matchGlob(strings.ToLower(p.path), strings.ToLower(page.Path))
	}

	host := strings.ToLower(callerURL.Hostname())
	if host == "" || p.host == "" {
		// Opaque callers (about:srcdoc, data:, blob:) never match a host pattern.
		return false
	}
	if !matchGlob(p.scheme, scheme) || !matchHostPattern(p.host, host) {
		return false
	}
	if p.port != "*" && dropDefaultPort(scheme, p.port) != dropDefaultPort(scheme, callerURL.Port()) {
		return false
	}
	if p.path == "" || p.path == "/" {
		return true
	}
	// The path belongs to the page; it only counts when the page is the caller.
	if OriginFromURL(pageURL) != OriginFromURL(caller) {
		return false
	}
	page, err := url.Parse(strings.TrimSpace(pageURL))
	return err == nil && matchGlob(p.path, page.Path)
}

func matchHostPattern(pattern, host string) bool {
	if pattern == "*" {
		return true
	}
	if strings.HasPrefix(pattern, "*.") {
		suffix := pattern[1:] // ".example.com"
		// Require at least one non-empty subdomain label before ".example.com".
		return len(host) > len(suffix) && strings.HasSuffix(host, suffix)
	}
	return matchGlob(pattern, host)
}
