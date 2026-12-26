package http

import (
	"crypto/tls"
	"fmt"
	"net"
	nethttp "net/http"
	"net/url"
	"strings"

	"github.com/choism4/gouri/internal/httpsecret"
)

func newTLSConfig() *tls.Config { return &tls.Config{} }

type proxyRule struct {
	scheme  string // "" for all
	url     *url.URL
	noProxy []string
}

// proxyFunc builds a Transport.Proxy from the upstream proxy option. Like
// reqwest, proxies are tried in the order all, http, https; a proxy applies
// when its scheme matches the request and the host is not in its noProxy list.
func proxyFunc(p *Proxy) (func(*nethttp.Request) (*url.URL, error), error) {
	var rules []proxyRule
	add := func(scheme string, e *ProxyEntry) error {
		if e == nil {
			return nil
		}
		u, err := url.Parse(e.URL)
		if err != nil || u.Host == "" {
			// reqwest accepts "host:port" without a scheme as http.
			u, err = url.Parse("http://" + e.URL)
			if err != nil || u.Host == "" {
				return fmt.Errorf("builder error: invalid proxy URL %q", httpsecret.Address(e.URL))
			}
		}
		if e.BasicAuth != nil {
			u.User = url.UserPassword(e.BasicAuth.Username, e.BasicAuth.Password)
		}
		var np []string
		for _, s := range strings.Split(e.NoProxy, ",") {
			if s = strings.TrimSpace(s); s != "" {
				np = append(np, strings.ToLower(s))
			}
		}
		rules = append(rules, proxyRule{scheme: scheme, url: u, noProxy: np})
		return nil
	}
	if err := add("", p.All); err != nil {
		return nil, err
	}
	if err := add("http", p.HTTP); err != nil {
		return nil, err
	}
	if err := add("https", p.HTTPS); err != nil {
		return nil, err
	}
	return func(req *nethttp.Request) (*url.URL, error) {
		for _, r := range rules {
			if r.scheme != "" && r.scheme != req.URL.Scheme {
				continue
			}
			if noProxyMatches(r.noProxy, req.URL.Hostname()) {
				continue
			}
			return r.url, nil
		}
		return nil, nil
	}, nil
}

// noProxyMatches follows reqwest's NoProxy: "*" matches every host, an IP or
// CIDR matches addresses, and a domain matches itself and its subdomains.
func noProxyMatches(list []string, host string) bool {
	host = strings.ToLower(strings.Trim(host, "[]"))
	ip := net.ParseIP(host)
	for _, e := range list {
		if e == "*" {
			return true
		}
		if ip != nil {
			if _, cidr, err := net.ParseCIDR(e); err == nil {
				if cidr.Contains(ip) {
					return true
				}
				continue
			}
			if eip := net.ParseIP(strings.Trim(e, "[]")); eip != nil && eip.Equal(ip) {
				return true
			}
			continue
		}
		d := strings.TrimPrefix(strings.TrimPrefix(e, "*"), ".")
		if d == "" {
			continue
		}
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}
