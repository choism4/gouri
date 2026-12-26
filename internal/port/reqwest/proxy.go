// Copyright (c) 2023-2025 Sean McArthur
// SPDX-License-Identifier: MIT
//
// Translated from hyper-util 0.1.22, src/client/proxy/matcher.rs, and reqwest 0.13.5, src/proxy.rs.

package reqwest

import (
	"errors"
	"net/netip"
	neturl "net/url"
	"os"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/url"
)

// proxies is matcher::Builder: where the proxies are, as somebody has written it.
type proxies struct {
	cgi                  bool
	all, http, https, no string
}

func proxiesFromEnv() proxies {
	first := func(names ...string) string {
		for _, name := range names {
			if value, ok := os.LookupEnv(name); ok {
				return value
			}
		}
		return ""
	}
	_, cgi := os.LookupEnv("REQUEST_METHOD")
	return proxies{
		cgi:   cgi,
		all:   first("ALL_PROXY", "all_proxy"),
		http:  first("HTTP_PROXY", "http_proxy"),
		https: first("HTTPS_PROXY", "https_proxy"),
		no:    first("NO_PROXY", "no_proxy"),
	}
}

// matcher is matcher::Matcher.
type matcher struct {
	http, https *neturl.URL // with the name and password for it
	no          noProxy
}

// systemMatcher is Matcher::from_system.
func systemMatcher() matcher {
	p := proxiesFromEnv()
	p.addSystem()
	return p.build()
}

func (p proxies) build() matcher {
	if p.cgi {
		return matcher{}
	}
	m := matcher{parseEnvURI(p.http), parseEnvURI(p.https), parseNoProxy(p.no)}
	all := parseEnvURI(p.all)
	if m.http == nil {
		m.http = all
	}
	if m.https == nil {
		m.https = all
	}
	return m
}

// intercept gives the proxy for an address, or nil.
func (m matcher) intercept(dst http.URI) *neturl.URL {
	host, ok := dst.Host()
	if !ok || m.no.contains(host) {
		return nil
	}
	switch scheme, _ := dst.SchemeStr(); scheme {
	case "http":
		return m.http
	case "https":
		return m.https
	}
	return nil
}

func parseEnvURI(value string) *neturl.URL {
	uri, err := http.ParseURI(value)
	if err != nil {
		return nil
	}
	scheme, ok := uri.SchemeStr()
	switch scheme {
	case "http", "https", "socks4", "socks4a", "socks5", "socks5h":
	default:
		if ok {
			return nil // can't use this proxy scheme
		}
		scheme = "http" // if no scheme provided, assume they meant 'http'
	}
	authority, ok := uri.Authority()
	if !ok {
		return nil
	}
	proxy := &neturl.URL{Scheme: scheme, Host: authority.String()}
	if user, host, ok := strings.Cut(proxy.Host, "@"); ok {
		name, password, _ := strings.Cut(user, ":")
		text := func(s string) string { return strings.ToValidUTF8(string(url.PercentDecodeStr(s)), "\uFFFD") }
		proxy.User, proxy.Host = neturl.UserPassword(text(name), text(password)), host
	}
	return proxy
}

// matchers are the proxies of a client.
type matchers []matcher

func (all matchers) intercept(dst http.URI) *neturl.URL {
	for _, m := range all {
		if proxy := m.intercept(dst); proxy != nil {
			return proxy
		}
	}
	return nil
}

// Proxy is Proxy.
type Proxy struct{ matcher matcher }

// Auth is for Proxy::basic_auth.
type Auth struct{ Username, Password string }

// NewProxy is Proxy::all, Proxy::http or Proxy::https with the address of the proxy as a text. auth and no are for
// Proxy::basic_auth and Proxy::no_proxy, and may be nil and empty.
func NewProxy(kind, address string, auth *Auth, no string) (Proxy, error) {
	u, err := url.Parse(address)
	if err == nil && !u.HasHost() {
		err = ErrBadScheme
	}
	if err != nil {
		if err != ErrBadScheme && !errors.Is(err, url.ErrRelativeURLWithoutBase) {
			return Proxy{}, &Error{Kind: Builder, Cause: err}
		}
		// the issue could have been caused by a missing scheme, so we try adding http://
		with, retry := url.Parse("http://" + address)
		if retry != nil {
			return Proxy{}, &Error{Kind: Builder, Cause: err}
		}
		u = with
	} else {
		withSocksPort(u)
	}
	if auth != nil {
		_ = u.SetUsername(auth.Username)
		_ = u.SetPassword(auth.Password, true)
	}
	p := proxies{no: no}
	switch kind {
	case "http":
		p.http = u.String()
	case "https":
		p.https = u.String()
	default:
		p.all = u.String()
	}
	return Proxy{p.build()}, nil
}

func withSocksPort(u *url.URL) {
	if _, ok := u.Port(); !ok && slices.Contains([]string{"socks4", "socks4a", "socks5", "socks5h"}, u.Scheme()) {
		_ = u.SetPort(1080, true)
	}
}

// intoProxy is IntoProxy::into_proxy and Proxy::all for a URL.
func intoProxy(u *url.URL) (matcher, error) {
	if !u.HasHost() { // localhost:8080 has the scheme localhost
		with, err := url.Parse("http://" + u.String())
		if err != nil {
			return matcher{}, &Error{Kind: Builder, Cause: err}
		}
		u = with
	}
	with := *u
	withSocksPort(&with)
	return proxies{all: with.String()}.build(), nil
}

// noProxy is NoProxy, with the rules of curl.
type noProxy struct {
	addresses []netip.Addr
	networks  []netip.Prefix
	domains   []string
}

func parseNoProxy(list string) (n noProxy) {
	for part := range strings.SplitSeq(list, ",") {
		part = strings.TrimSpace(part)
		if network, err := netip.ParsePrefix(part); err == nil {
			n.networks = append(n.networks, network)
		} else if address, err := netip.ParseAddr(part); err == nil && address.Zone() == "" {
			n.addresses = append(n.addresses, address)
		} else if part != "" {
			n.domains = append(n.domains, part)
		}
	}
	return n
}

func (n noProxy) contains(host string) bool {
	if strings.HasPrefix(host, "[") {
		host = strings.Trim(host, "[]")
	}
	if address, err := netip.ParseAddr(host); err == nil && address.Zone() == "" {
		return slices.Contains(n.addresses, address) || slices.ContainsFunc(n.networks, func(p netip.Prefix) bool { return p.Contains(address) })
	}
	return slices.ContainsFunc(n.domains, func(d string) bool { return matchDomain(d, host) })
}

// matchDomain reports whether domain is d or below it. d may start with a dot, and * is every domain.
func matchDomain(d, domain string) bool {
	if equalASCII(strings.TrimPrefix(d, "."), domain) || d == "*" {
		return true
	}
	at := len(domain) - len(d)
	return at > 0 && equalASCII(domain[at:], d) && (d[0] == '.' || domain[at-1] == '.')
}

func equalASCII(a, b string) bool {
	lower := func(s string) string {
		return strings.Map(func(r rune) rune {
			if 'A' <= r && r <= 'Z' {
				r += 'a' - 'A'
			}
			return r
		}, s)
	}
	return len(a) == len(b) && lower(a) == lower(b)
}
