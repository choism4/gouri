package urlpattern

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/httpsecret"
)

// Pattern is a compiled URL pattern.
type Pattern struct {
	protocol, username, password, hostname, port, pathname, search, hash *component
}

// ParseScopeEntry parses a scope URL the way tauri-plugin-http's scope.rs
// does: a constructor string with a protocol and no base URL, where an empty
// or missing search or hash, and an empty, missing or "/" pathname, match
// anything.
func ParseScopeEntry(s string) (*Pattern, error) {
	in, err := parseConstructorString(s)
	if err != nil {
		return nil, err
	}
	if in.protocol == nil {
		return nil, errors.New("a relative input without a base URL is not valid")
	}
	if in.search == nil || *in.search == "" {
		in.search = strp("*")
	}
	if in.hash == nil || *in.hash == "" {
		in.hash = strp("*")
	}
	if in.pathname == nil || *in.pathname == "" || *in.pathname == "/" {
		in.pathname = strp("*")
	}
	return compile(in)
}

// Parse parses a URLPattern constructor string (no base URL).
func Parse(s string) (*Pattern, error) {
	in, err := parseConstructorString(s)
	if err != nil {
		return nil, err
	}
	if in.protocol == nil {
		return nil, errors.New("a relative input without a base URL is not valid")
	}
	return compile(in)
}

func compile(in patternInit) (*Pattern, error) {
	// Process the init for a pattern: strip the ':' / '?' / '#' delimiters.
	if in.protocol != nil {
		in.protocol = strp(strings.TrimSuffix(*in.protocol, ":"))
	}
	if in.search != nil {
		in.search = strp(strings.TrimPrefix(*in.search, "?"))
	}
	if in.hash != nil {
		in.hash = strp(strings.TrimPrefix(*in.hash, "#"))
	}
	if in.protocol != nil && isSpecialScheme(*in.protocol) && in.port != nil {
		if def, ok := defaultPort(*in.protocol); ok && def == *in.port {
			in.port = strp("")
		}
	}
	var p Pattern
	var err error
	if p.protocol, err = compileComponent(in.protocol, canonicalizeProtocol, defaultOptions); err != nil {
		return nil, err
	}
	if in.hostname != nil {
		in.hostname = strp(normalizeLiteralHostname(*in.hostname))
	}
	hostEncode := canonicalizeHostname
	if in.hostname != nil && hostnamePatternIsIPv6(*in.hostname) {
		hostEncode = canonicalizeIPv6Hostname
	}
	if p.hostname, err = compileComponent(in.hostname, hostEncode, hostnameOptions); err != nil {
		return nil, err
	}
	nonOpaque := (in.protocol != nil && *in.protocol == "") || p.protocol.matchesSpecialScheme() ||
		(in.pathname != nil && strings.HasPrefix(*in.pathname, "/"))
	if nonOpaque {
		p.pathname, err = compileComponent(in.pathname, canonicalizePathname, pathnameOptions)
	} else {
		p.pathname, err = compileComponent(in.pathname, canonicalizeOpaquePathname, defaultOptions)
	}
	if err != nil {
		return nil, err
	}
	if p.username, err = compileComponent(in.username, canonicalizeUsername, defaultOptions); err != nil {
		return nil, err
	}
	if p.password, err = compileComponent(in.password, canonicalizePassword, defaultOptions); err != nil {
		return nil, err
	}
	if p.port, err = compileComponent(in.port, canonicalizePort, defaultOptions); err != nil {
		return nil, err
	}
	if p.search, err = compileComponent(in.search, canonicalizeSearch, defaultOptions); err != nil {
		return nil, err
	}
	if p.hash, err = compileComponent(in.hash, canonicalizeHash, defaultOptions); err != nil {
		return nil, err
	}
	return &p, nil
}

// normalizeLiteralHostname runs the WHATWG host parser over a hostname
// pattern that is one literal host, as the url crate does for fixed
// hostname text: "0x7f.1" becomes "127.0.0.1" and an IPv6 address is
// compressed, so the pattern compares with canonical URLs. Hostnames with
// pattern syntax are left to the per-part canonicalization.
func normalizeLiteralHostname(h string) string {
	if h == "" {
		return h
	}
	// IPv6 literals are usually written escaped ([\:\:1]) because ':' starts
	// a named group.
	lit := strings.NewReplacer(`\:`, ":", `\[`, "[", `\]`, "]").Replace(h)
	if strings.HasPrefix(lit, "[") && strings.HasSuffix(lit, "]") {
		inner := lit[1 : len(lit)-1]
		if strings.Trim(inner, "0123456789abcdefABCDEF:.") != "" {
			return h
		}
		norm, err := ParseSpecialHost(lit)
		if err != nil {
			return h
		}
		return strings.ReplaceAll(norm, ":", `\:`)
	}
	if strings.ContainsAny(h, `*:{}()+?\`) {
		return h
	}
	norm, err := ParseSpecialHost(h)
	if err != nil {
		return h
	}
	return norm
}

func hostnamePatternIsIPv6(s string) bool {
	if len(s) < 2 {
		return false
	}
	return strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{[") || strings.HasPrefix(s, `\[`)
}

// Match reports whether the canonical URL u (see CanonicalURL) matches.
func (p *Pattern) Match(u *url.URL) bool {
	c := components(u)
	return p.protocol.matches(c.protocol) &&
		p.username.matches(c.username) &&
		p.password.matches(c.password) &&
		p.hostname.matches(c.hostname) &&
		p.port.matches(c.port) &&
		p.pathname.matches(c.pathname) &&
		p.search.matches(c.search) &&
		p.hash.matches(c.hash)
}

type urlComponents struct {
	protocol, username, password, hostname, port, pathname, search, hash string
}

func components(u *url.URL) urlComponents {
	c := urlComponents{
		protocol: u.Scheme,
		hostname: u.Host,
		pathname: u.EscapedPath(),
		search:   u.RawQuery,
		hash:     u.EscapedFragment(),
	}
	if u.Opaque != "" {
		c.pathname = u.Opaque
	}
	if h := u.Hostname(); h != "" {
		c.hostname = h
		if strings.Contains(h, ":") {
			c.hostname = "[" + h + "]"
		}
	}
	c.port = u.Port()
	if u.User != nil {
		c.username, c.password, _ = strings.Cut(u.User.String(), ":")
	}
	return c
}

// CanonicalURL parses an absolute URL and normalizes it like a WHATWG URL
// parser for the parts scope matching depends on: lowercase scheme and host,
// no default port, no leading zeros in the port, dot segments resolved and
// an empty path of a special scheme as "/". The returned URL is the one to
// match and to request, so a scope check and the request agree.
func CanonicalURL(raw string) (*url.URL, error) {
	if strings.ContainsAny(raw, "\t\n\r") {
		// WHATWG strips these; refusing is stricter and keeps one meaning.
		return nil, fmt.Errorf("invalid URL %q: contains a tab or newline", httpsecret.Address(raw))
	}
	raw = strings.TrimSpace(raw)
	if scheme, rest, ok := strings.Cut(raw, ":"); ok && isSpecialScheme(strings.ToLower(scheme)) && strings.ToLower(scheme) != "file" {
		// WHATWG: a special URL treats "\" like "/" before the query, and any
		// run of slashes after the scheme starts the authority.
		pathEnd := strings.IndexAny(rest, "?#")
		if pathEnd < 0 {
			pathEnd = len(rest)
		}
		rest = strings.ReplaceAll(rest[:pathEnd], `\`, "/") + rest[pathEnd:]
		raw = scheme + "://" + strings.TrimLeft(rest, "/")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, httpsecret.Error(err)
	}
	if !u.IsAbs() {
		return nil, fmt.Errorf("relative URL without a base: %q", httpsecret.Address(raw))
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Opaque != "" {
		return u, nil
	}
	host := u.Hostname()
	if isSpecialScheme(u.Scheme) && u.Scheme != "file" {
		in := host
		if strings.HasPrefix(u.Host, "[") {
			in = "[" + host + "]"
		}
		h, err := ParseSpecialHost(in)
		if err != nil {
			return nil, fmt.Errorf("invalid host in URL %q: %v", httpsecret.Address(raw), err)
		}
		host = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	} else {
		host = strings.ToLower(host)
		if strings.Contains(host, "%") || strings.ContainsAny(host, " <>^|\\") {
			return nil, fmt.Errorf("invalid host in URL %q", httpsecret.Address(raw))
		}
		for _, r := range host {
			if r > 0x7f {
				return nil, fmt.Errorf("non-ASCII host in URL %q: use its punycode form", httpsecret.Address(raw))
			}
		}
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 0 || n > 65535 {
			return nil, fmt.Errorf("invalid port in URL %q", httpsecret.Address(raw))
		}
		port = strconv.Itoa(n)
		if def, ok := defaultPort(u.Scheme); ok && def == port {
			port = ""
		}
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	u.Host = host
	if isSpecialScheme(u.Scheme) {
		p, err := canonicalizePathname(u.EscapedPath())
		if err != nil {
			return nil, err
		}
		if p == "" {
			p = "/"
		}
		dec, err := url.PathUnescape(p)
		if err != nil {
			return nil, err
		}
		u.Path, u.RawPath = dec, p
		if u.EscapedPath() != p {
			// The escaped form could not be kept; refuse rather than match one
			// path and request another.
			return nil, fmt.Errorf("cannot canonicalize the path of %q", httpsecret.Address(raw))
		}
	}
	u.RawQuery = percentEncode(u.RawQuery, isQueryEncode)
	return u, nil
}

func isSpecialScheme(s string) bool {
	switch s {
	case "http", "https", "ws", "wss", "ftp", "file":
		return true
	}
	return false
}

func defaultPort(scheme string) (string, bool) {
	switch scheme {
	case "http", "ws":
		return "80", true
	case "https", "wss":
		return "443", true
	case "ftp":
		return "21", true
	}
	return "", false
}

func canonicalizeProtocol(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	for i, r := range v {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(i > 0 && ((r >= '0' && r <= '9') || r == '+' || r == '-' || r == '.'))
		if !ok {
			return "", fmt.Errorf("invalid protocol %q", v)
		}
	}
	return strings.ToLower(v), nil
}

func canonicalizeUsername(v string) (string, error) {
	return percentEncode(v, isUserinfoEncode), nil
}

func canonicalizePassword(v string) (string, error) {
	return percentEncode(v, isUserinfoEncode), nil
}

func canonicalizeHostname(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	for _, r := range v {
		if r > 0x7f {
			return "", fmt.Errorf("invalid hostname %q: non-ASCII hostnames must be written in punycode", v)
		}
		if r <= 0x20 || r == 0x7f || strings.ContainsRune("#%/:<>?@[\\]^|", r) {
			return "", fmt.Errorf("invalid hostname %q", v)
		}
	}
	return strings.ToLower(v), nil
}

func canonicalizeIPv6Hostname(v string) (string, error) {
	for _, r := range v {
		if !(r == '[' || r == ']' || r == ':' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return "", fmt.Errorf("invalid IPv6 hostname %q", v)
		}
	}
	return strings.ToLower(v), nil
}

func canonicalizePort(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	for _, r := range v {
		if r < '0' || r > '9' {
			return "", fmt.Errorf("invalid port %q", v)
		}
	}
	n, err := strconv.Atoi(v)
	if err != nil || n > 65535 {
		return "", fmt.Errorf("invalid port %q", v)
	}
	return strconv.Itoa(n), nil
}

// canonicalizePathname runs a special-scheme path through the WHATWG path
// state: "\" is a separator, "." and ".." segments (also percent-encoded)
// are resolved, and the path percent-encode set is applied.
func canonicalizePathname(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	leading := strings.HasPrefix(v, "/")
	in := v
	if !leading {
		in = "/-" + v
	}
	parts := strings.Split(strings.ReplaceAll(in, `\`, "/"), "/")[1:]
	var out []string
	for i, seg := range parts {
		last := i == len(parts)-1
		switch strings.ToLower(seg) {
		case "..", ".%2e", "%2e.", "%2e%2e":
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			if last {
				out = append(out, "")
			}
		case ".", "%2e":
			if last {
				out = append(out, "")
			}
		default:
			out = append(out, percentEncode(seg, isPathEncode))
		}
	}
	res := "/" + strings.Join(out, "/")
	if !leading && strings.HasPrefix(res, "/-") {
		res = res[2:]
	}
	return res, nil
}

func canonicalizeOpaquePathname(v string) (string, error) {
	return percentEncode(v, isC0ControlEncode), nil
}

func canonicalizeSearch(v string) (string, error) {
	return percentEncode(v, isQueryEncode), nil
}

func canonicalizeHash(v string) (string, error) {
	return percentEncode(v, isFragmentEncode), nil
}

func isC0ControlEncode(b byte) bool { return b < 0x20 || b > 0x7e }

func isFragmentEncode(b byte) bool {
	return isC0ControlEncode(b) || b == ' ' || b == '"' || b == '<' || b == '>' || b == '`'
}

// isQueryEncode is the special-query percent-encode set.
func isQueryEncode(b byte) bool {
	return isC0ControlEncode(b) || b == ' ' || b == '"' || b == '#' || b == '<' || b == '>' || b == '\''
}

func isPathEncode(b byte) bool {
	return isFragmentEncode(b) || b == '#' || b == '?' || b == '{' || b == '}'
}

func isUserinfoEncode(b byte) bool {
	return isPathEncode(b) || b == '/' || b == ':' || b == ';' || b == '=' || b == '@' || (b >= '[' && b <= '^') || b == '|'
}

func percentEncode(s string, set func(byte) bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if set(c) {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}
