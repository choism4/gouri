package wkwebview

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/wry"
)

func describeCookie(c wry.Cookie) string {
	s := fmt.Sprintf("%s=%s", c.Name, c.Value)
	add := func(name string, value any) { s += fmt.Sprintf("; %s=%v", name, value) }
	if c.Domain != nil {
		add("domain", *c.Domain)
	}
	if c.Path != nil {
		add("path", *c.Path)
	}
	if c.Expires != nil {
		add("expires", c.Expires.Unix())
	}
	if c.Secure != nil {
		add("secure", *c.Secure)
	}
	if c.HTTPOnly != nil {
		add("httponly", *c.HTTPOnly)
	}
	if c.SameSite != nil {
		add("samesite", *c.SameSite)
	}
	return s
}

func TestCookieFromWebKit(t *testing.T) {
	for want, c := range map[string]nativeCookie{
		// An upstream quirk: no policy is SameSite=None (2).
		"a=b; domain=.x; path=/; secure=false; httponly=false; samesite=2":          {Name: "a", Value: "b", Domain: ".x", Path: "/"},
		"a=; domain=; path=; expires=12; secure=true; httponly=true; samesite=1":    {Name: "a", Secure: true, HTTPOnly: true, SameSite: "lax", Expires: ptr(12.9)},
		"a=; domain=; path=; expires=-12; secure=false; httponly=false; samesite=0": {Name: "a", SameSite: "strict", Expires: ptr(-12.9)},
		"a=; domain=; path=; secure=false; httponly=false; samesite=2":              {Name: "a", SameSite: "Strict", Expires: ptr(1e12)},
		"a=; domain=; path=; expires=0; secure=false; httponly=false; samesite=2":   {Name: "a", Expires: ptr(math.NaN())},
		"b=; domain=; path=; secure=false; httponly=false; samesite=2":              {Name: "b", Expires: ptr(math.Inf(-1))},
	} {
		if got := describeCookie(cookieFromWKWebView(c)); got != want {
			t.Errorf("%s\nnot\n%s", got, want)
		}
	}
}

func TestCookieIntoWebKit(t *testing.T) {
	f := newFake(t)
	symbol := func(key string, value any) cookieProperty { return cookieProperty{key, true, value} }
	base := func(domain string, more ...cookieProperty) []cookieProperty {
		return append([]cookieProperty{symbol("NSHTTPCookieName", "a"), symbol("NSHTTPCookieValue", "b"),
			symbol("NSHTTPCookiePath", ""), symbol("NSHTTPCookieDomain", domain)}, more...)
	}
	expires := time.Unix(77, 5)
	for name, c := range map[string]struct {
		cookie wry.Cookie
		want   []cookieProperty
	}{
		"least":  {wry.Cookie{}, base("")},
		"domain": {wry.Cookie{Domain: ptr(".x.y")}, base("x.y")},
		"max age wins": {wry.Cookie{Expires: &expires, MaxAge: &wry.CookieDuration{Seconds: -3}},
			base("", symbol("NSHTTPCookieMaximumAge", "-3"), symbol("NSHTTPCookieVersion", "1"))},
		"expires": {wry.Cookie{Expires: &expires}, base("", symbol("NSHTTPCookieExpires", 77.0), symbol("NSHTTPCookieVersion", "0"))},
		"flags": {wry.Cookie{Secure: ptr(true), HTTPOnly: ptr(false), SameSite: ptr(wry.SameSiteLax)},
			base("", symbol("NSHTTPCookieSecure", "TRUE"), cookieProperty{"HttpOnly", false, "FALSE"}, cookieProperty{"SameSite", false, "lax"})},
		"strict": {wry.Cookie{SameSite: ptr(wry.SameSiteStrict)}, base("", cookieProperty{"SameSite", false, "strict"})},
		"none":   {wry.Cookie{SameSite: ptr(wry.SameSiteNone)}, base("")},
	} {
		c.cookie.Name, c.cookie.Value = "a", "b"
		id, err := cookieIntoWKWebView(&c.cookie)
		if err != nil || !reflect.DeepEqual(f.properties, c.want) {
			t.Errorf("%s: %v, %v", name, f.properties, err)
		}
		f.drop(id)
	}
	f.fail["CookieWithProperties"] = true
	if _, err := cookieIntoWKWebView(&wry.Cookie{}); !errors.Is(err, ErrNativeObject) {
		t.Error(err)
	}
}

func TestCookies(t *testing.T) {
	f := newFake(t)
	v, _, _ := f.webview()
	f.jar = []nativeCookie{
		{Name: "exact", Domain: "example.com"}, {Name: "dotted", Domain: ".example.com"}, {Name: "sub", Domain: "a.example.com"},
		{Name: "secure", Domain: "example.com", Secure: true}, {Name: "local", Domain: "localhost", Secure: true},
		{Name: "ip", Domain: "127.0.0.1"}, {Name: "v6", Domain: "[::1]"}, {Name: "idn", Domain: "xn--bcher-kva.example"},
		{Name: "short", Domain: "127.1"}, {Name: "root", Domain: "example.com."}, {Name: "empty", Domain: ""},
	}
	all, err := v.Cookies()
	if err != nil || len(all) != len(f.jar) {
		t.Fatalf("%v, %v", all, err)
	}
	for url, want := range map[string]string{
		"https://example.com/x":            "exact dotted secure",
		"HTTPS://Example.COM":              "exact dotted secure",
		"http://example.com":               "exact dotted",
		"https://a.example.com":            "sub",
		"http://localhost:1420":            "local",
		"https://localhost":                "local",
		"tauri://localhost":                "", // an upstream quirk: a secure cookie needs http or https
		"http://127.0.0.1":                 "", // an upstream quirk: an address is no domain
		"http://[::1]/":                    "",
		"data:text/plain,x":                "",
		"tauri://127.0.0.1/":               "ip",
		"https://127.1/":                   "", // the same address
		"https://0x7f000001/":              "",
		"https://b\u00fccher.example/":     "idn",
		"https://BU\u0308CHER.example/":    "idn",
		"https://example.com./":            "root",
		"https://%65xample.com/":           "exact dotted secure",
		"https://user:p@example.com:8443/": "exact dotted secure",
		"file:///x":                        "",
	} {
		cookies, err := v.CookiesForURL(url)
		var names []string
		for _, c := range cookies {
			names = append(names, c.Name)
		}
		if got := strings.Join(names, " "); got != want || err != nil {
			t.Errorf("%s: %q, %v", url, got, err)
		}
	}
	for _, url := range []string{"", "/x", "http://a b", "https://", "https://a<b/", "https://1.2.3.256/", "https://[::1/", "https://a:99999/"} {
		if _, err := v.CookiesForURL(url); !errors.As(err, new(wry.URLParseError)) {
			t.Errorf("%q: %v", url, err)
		}
	}
	if err := errors.Join(v.SetCookie(&wry.Cookie{Name: "a"}), v.DeleteCookie(&wry.Cookie{Name: "a"})); err != nil {
		t.Fatal(err)
	}
	checkOrder(t, f.log, "StoreSetCookie store cookie", "StoreDeleteCookie store cookie")
	f.fail["CookieWithProperties"] = true
	if err := v.SetCookie(&wry.Cookie{}); !errors.Is(err, ErrNativeObject) {
		t.Error(err)
	}
}

// TestCookiesHoldTheStore closes the web view while the loop runs. The call has a reference of its own to the
// store, and does not count on WebKit to have one.
func TestCookiesHoldTheStore(t *testing.T) {
	f := newFake(t)
	v, _, _ := f.webview(func(o *options) { o.Incognito = true })
	store := v.dataStore
	inside := 0
	f.onCall = func(_ int, name string) {
		if name == "StoreGetAllCookies" {
			f.onCall = nil
			webview := v.webview
			v.Close()
			inside = f.o(store).refs
			if f.o(f.o(webview).config).store == store {
				inside-- // that of the web view, which the call holds too
			}
		}
	}
	if _, err := v.Cookies(); err != nil || inside != 1 || f.o(store).refs != 0 {
		t.Errorf("%d references inside, %d after, %v", inside, f.o(store).refs, err)
	}
}

// TestCookiesTooLate has an answer that comes after the time is up.
func TestCookiesTooLate(t *testing.T) {
	f := newFake(t)
	v, _, _ := f.webview()
	var late []func()
	f.cookies = func(call func()) { late = append(late, call) }
	start := time.Now()
	if _, err := v.Cookies(); !errors.Is(err, errCookiesTimeout) {
		t.Error(err)
	}
	if took := time.Since(start); took < 900*time.Millisecond || f.loops != 499 {
		t.Errorf("%v, %d turns of the loop", took, f.loops)
	}
	v.Close()
	for _, call := range late {
		call()
	}
	if !slices.Equal(f.errs, nil) {
		t.Error(f.errs)
	}
}
