// Copyright (c) 2023-2025 Sean McArthur
// SPDX-License-Identifier: MIT
//
// The tests of hyper-util 0.1.22, src/client/proxy/matcher.rs and src/client/proxy/win.rs, and of reqwest 0.13.5,
// src/proxy.rs.

package reqwest

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/url"
)

func TestNoProxy(t *testing.T) {
	for _, c := range []struct {
		list     string
		yes, not []string
	}{
		{".foo.bar,bar.foo", []string{"foo.bar", "FOO.BAR", "www.foo.bar", "WWW.FOO.BAR", "bar.foo", "Bar.foo", "www.bar.foo", "WWW.BAR.FOO"}, []string{"notfoo.bar", "notbar.foo", "bar", ""}},
		{"*", []string{"any.where"}, []string{"127.0.0.1"}},
		{".foo.bar, bar.baz,10.42.1.1/24,::1,10.124.7.8,2001::/17",
			[]string{"hello.foo.bar", "bar.baz", "foo.bar.baz", "foo.bar", "10.42.1.100", "[::1]", "[2001:db8:a0b:12f0::1]", "10.124.7.8"},
			[]string{"hyper.rs", "notfoo.bar", "notbar.baz", "10.43.1.1", "10.124.7.7", "[ffff:db8:a0b:12f0::1]", "[2005:db8:a0b:12f0::1]"}},
		{normalizeProxyOverride("127.*; 10.*.*.*; 192.168.*; 192.168.1.*; *.example.com"),
			[]string{"127.0.0.1", "10.12.34.56", "192.168.42.1", "192.168.1.42", "www.example.com"}, []string{"128.0.0.1", "192.169.42.1"}},
		{normalizeProxyOverride("192.168.1.*"), nil, []string{"192.168.2.42"}},
		{"", nil, []string{"a"}},
	} {
		n := parseNoProxy(c.list)
		for _, host := range c.yes {
			if !n.contains(host) {
				t.Errorf("%q does not contain %q", c.list, host)
			}
		}
		for _, host := range c.not {
			if n.contains(host) {
				t.Errorf("%q contains %q", c.list, host)
			}
		}
	}
}

func proxyFor(t *testing.T, m matcher, address string) string {
	t.Helper()
	uri, err := http.ParseURI(address)
	if err != nil {
		t.Fatal(err)
	}
	if p := m.intercept(uri); p != nil {
		return p.String()
	}
	return ""
}

func TestMatcher(t *testing.T) {
	for _, c := range []struct {
		p           proxies
		http, https string // for example.com
	}{
		{proxies{all: "http://om.nom"}, "http://om.nom", "http://om.nom"},
		{proxies{all: "http://no.pe", http: "http://y.ep"}, "http://y.ep", "http://no.pe"},
		{proxies{https: "y.ep", http: "127.0.0.1:8887"}, "http://127.0.0.1:8887", "http://y.ep"},
		{proxies{all: "http://Aladdin:opensesame@y.ep"}, "http://Aladdin:opensesame@y.ep", "http://Aladdin:opensesame@y.ep"},
		{proxies{all: "Aladdin:open%20sesame@y.ep:1"}, "http://Aladdin:open%20sesame@y.ep:1", "http://Aladdin:open%20sesame@y.ep:1"},
		{proxies{all: "y.ep:1/path"}, "", ""}, // no address for the crate http
		{proxies{all: "socks5h://a:b@y.ep"}, "socks5h://a:b@y.ep", "socks5h://a:b@y.ep"},
		{proxies{all: "ftp://y.ep", http: "socks://y.ep/"}, "", ""},
		{proxies{all: "http://om.nom", no: "example.com"}, "", ""},
		{proxies{all: "http://om.nom", http: "http://y.ep", cgi: true}, "", ""},
		{proxies{}, "", ""},
	} {
		m := c.p.build()
		if h, s := proxyFor(t, m, "http://EXAMPLE.com/x"), proxyFor(t, m, "https://example.com"); h != c.http || s != c.https {
			t.Errorf("%+v: %q %q", c.p, h, s)
		}
	}
}

func TestIntoProxy(t *testing.T) {
	for address, want := range map[string]string{
		"localhost:8080":       "http://localhost:8080",
		"http://a.b:80/x":      "http://a.b",
		"https://u:p@a.b:3128": "https://u:p@a.b:3128",
		"socks5://a.b":         "socks5://a.b:1080",
		"socks4a://a.b:1":      "socks4a://a.b:1",
		"ftp://a.b":            "",
	} {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(address, err)
		}
		m, err := intoProxy(u)
		if err != nil {
			t.Fatal(address, err)
		}
		if got := proxyFor(t, m, "https://x.y"); got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
		if u.String() != address && address != "http://a.b:80/x" && u.String() != address+"/" {
			t.Errorf("%s has become %s", address, u)
		}
	}
	u, _ := url.Parse("mailto:x y")
	if _, err := intoProxy(u); err != nil && err.Error() != "builder error" {
		t.Error(err)
	}
}

func TestProxiesFromEnv(t *testing.T) {
	for _, name := range []string{"ALL_PROXY", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "REQUEST_METHOD"} {
		t.Setenv(name, name)
	}
	if got := proxiesFromEnv(); got != (proxies{true, "ALL_PROXY", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY"}) {
		t.Errorf("%+v", got)
	}
}

func TestRegistry(t *testing.T) {
	for setting, want := range map[string]proxies{
		"http=127.0.0.1:8080;https=127.0.0.1:8443":                   {http: "http://127.0.0.1:8080/", https: "https://127.0.0.1:8443/"},
		"http=10.0.0.1:8080;https=10.0.0.1:8443;socks=10.0.0.1:1080": {http: "http://10.0.0.1:8080/", https: "https://10.0.0.1:8443/", all: "socks://10.0.0.1:1080/"},
		"127.0.0.1:8080/":            {all: "127.0.0.1:8080/"},
		"ftp=127.0.0.1:8021/":        {},
		"  http=127.0.0.1:8080 ; ; ": {http: "http://127.0.0.1:8080/"},
		"socks=127.0.0.1:1080;":      {all: "socks://127.0.0.1:1080/"},
	} {
		if got := parseProxyServer(setting); got != want {
			t.Errorf("%q: %+v, want %+v", setting, got, want)
		}
	}
	server, override := "http=a:1;b:2", "*.corp;<local>"
	p := proxies{http: "own"}
	p.addRegistry(&server, &override)
	if p != (proxies{http: "own", all: "b:2", no: "corp,<local>"}) {
		t.Errorf("%+v", p)
	}
	p.addRegistry(nil, nil)
}

func TestNewProxy(t *testing.T) {
	for _, c := range []struct {
		kind, address string
		auth          *Auth
		no            string
		http, https   string // the proxies for http://a.b and https://a.b
	}{
		{"all", "http://p:1", nil, "", "http://p:1", "http://p:1"},
		{"http", "http://p:1", nil, "", "http://p:1", ""},
		{"https", "https://p", nil, "", "", "https://p"},
		{"all", "p:1", nil, "", "http://p:1", "http://p:1"},
		{"all", "p", nil, "", "http://p", "http://p"},
		{"all", "socks5://p", nil, "", "socks5://p:1080", "socks5://p:1080"},
		{"all", "http://p", &Auth{"me@x", "p:w"}, "", "http://me%40x:p%3Aw@p", "http://me%40x:p%3Aw@p"},
		{"all", "http://x:y@p", &Auth{"me", ""}, "", "http://me:@p", "http://me:@p"},
		{"all", "http://p", nil, "c, .b", "", ""},
		{"all", "http://p", nil, "c", "http://p", "http://p"},
		{"all", "http://[", nil, "", "builder error", ""},
		{"all", "", nil, "", "builder error", ""},
		{"all", "ftp://p", nil, "", "", ""},
	} {
		p, err := NewProxy(c.kind, c.address, c.auth, c.no)
		if err != nil {
			if err.Error() != c.http {
				t.Errorf("%s: %v", c.address, err)
			}
			continue
		}
		for address, want := range map[string]string{"http://a.b/": c.http, "https://a.b/": c.https} {
			uri, err := http.ParseURI(address)
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			if u := (matchers{{}, p.matcher}).intercept(uri); u != nil {
				got = u.String()
			}
			if strings.TrimSuffix(got, "/") != want {
				t.Errorf("%s %s for %s: %q, want %q", c.kind, c.address, address, got, want)
			}
		}
	}
}
