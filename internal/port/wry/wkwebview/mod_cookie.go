// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/mod.rs: the cookies.

package wkwebview

import (
	"fmt"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/port/wry"
)

// nativeCookie is what is read of an NSHTTPCookie.
type nativeCookie struct {
	Name, Value, Domain, Path string
	HTTPOnly, Secure          bool
	SameSite                  string   // "" for none
	Expires                   *float64 // seconds since 1970; nil for a session cookie
}

// cookieProperty is a property of an NSHTTPCookie. The value is a string, or a float64 for a date.
// Symbol says that the key is the name of a constant and not the key itself.
type cookieProperty struct {
	Key    string
	Symbol bool
	Value  any
}

// cookieFromWKWebView is cookie_from_wkwebview.
//
// Upstream quirk: a cookie without a policy is SameSite=None.
func cookieFromWKWebView(c nativeCookie) wry.Cookie {
	sameSite := wry.SameSiteNone
	// Using string comparison because of https://github.com/tauri-apps/wry/issues/1616
	switch c.SameSite {
	case "lax":
		sameSite = wry.SameSiteLax
	case "strict":
		sameSite = wry.SameSiteStrict
	}
	cookie := wry.Cookie{
		Name: c.Name, Value: c.Value, Domain: &c.Domain, Path: &c.Path,
		HTTPOnly: &c.HTTPOnly, Secure: &c.Secure, SameSite: &sameSite,
	}
	if c.Expires != nil {
		// `as i64`, and only the years that OffsetDateTime has: -9999 to 9999.
		const first, last = -377705116800, 253402300799
		if s := math.Trunc(*c.Expires); s >= first && s <= last {
			expires := time.Unix(int64(s), 0).UTC()
			cookie.Expires = &expires
		} else if math.IsNaN(s) {
			expires := time.Unix(0, 0).UTC()
			cookie.Expires = &expires
		}
	}
	return cookie
}

// cookieIntoWKWebView is cookie_into_wkwebview. It returns an owned NSHTTPCookie. Upstream panics if
// there is none.
//
// Upstream quirks: SameSite=None is not passed on. A cookie with an explicit Secure or HTTPOnly of false
// gets the property "FALSE", and NSHTTPCookie takes any value for yes; only a cookie that does
// not say so is not secure.
func cookieIntoWKWebView(cookie *wry.Cookie) (ID, error) {
	str := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	truth := func(b bool) string {
		if b {
			return "TRUE"
		}
		return "FALSE"
	}
	symbol := func(name string, value any) cookieProperty {
		return cookieProperty{Key: name, Symbol: true, Value: value}
	}
	properties := []cookieProperty{
		symbol("NSHTTPCookieName", cookie.Name),
		symbol("NSHTTPCookieValue", cookie.Value),
		symbol("NSHTTPCookiePath", str(cookie.Path)),
		symbol("NSHTTPCookieDomain", str(cookie.DomainNormalized())),
	}
	if cookie.MaxAge != nil {
		properties = append(properties,
			symbol("NSHTTPCookieMaximumAge", strconv.FormatInt(cookie.MaxAge.WholeSeconds(), 10)),
			symbol("NSHTTPCookieVersion", "1"))
	} else if cookie.Expires != nil {
		properties = append(properties,
			symbol("NSHTTPCookieExpires", float64(cookie.Expires.Unix())),
			symbol("NSHTTPCookieVersion", "0"))
	}
	if cookie.Secure != nil {
		properties = append(properties, symbol("NSHTTPCookieSecure", truth(*cookie.Secure)))
	}
	if cookie.HTTPOnly != nil {
		// ref:
		// - <https://stackoverflow.com/a/41697557>
		// - <https://developer.apple.com/forums/thread/701770?answerId=706717022#706717022>
		properties = append(properties, cookieProperty{Key: "HttpOnly", Value: truth(*cookie.HTTPOnly)})
	}
	// Using strings because of https://github.com/tauri-apps/wry/issues/1616
	if cookie.SameSite != nil {
		switch *cookie.SameSite {
		case wry.SameSiteLax:
			properties = append(properties, cookieProperty{Key: "SameSite", Value: "lax"})
		case wry.SameSiteStrict:
			properties = append(properties, cookieProperty{Key: "SameSite", Value: "strict"})
		}
	}
	if native := sys.CookieWithProperties(properties); native != 0 {
		return native, nil
	}
	return 0, fmt.Errorf("%w: NSHTTPCookie", ErrNativeObject)
}

// CookiesForURL is cookies_for_url.
//
// Upstream quirk: the domain has to be the same as the host. A cookie for a parent domain is left
// out, and so is every cookie of a host that is an IP address, although upstream means to
// include 127.0.0.1.
func (w *InnerWebView) CookiesForURL(rawURL string) ([]wry.Cookie, error) {
	scheme, domain, err := parseURL(rawURL)
	if err != nil {
		return nil, wry.URLParseError{Err: err}
	}
	cookies, err := w.Cookies()
	if err != nil {
		return nil, err
	}
	var matching []wry.Cookie
	for _, cookie := range cookies {
		secure := cookie.Secure != nil && *cookie.Secure
		cookieDomain := cookie.DomainNormalized()
		if domain != nil && cookieDomain != nil && *cookieDomain == *domain &&
			(!secure || scheme == "https" || scheme == "http" && *domain == "localhost") {
			matching = append(matching, cookie)
		}
	}
	return matching, nil
}

// parseURL gives what Url::scheme and Url::domain of the url crate say. domain is nil without a host
// and for an IP address. Unlike the crate it does not turn a host in another script into its ASCII form.
func parseURL(raw string) (scheme string, domain *string, err error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", nil, err
	}
	if u.Scheme == "" {
		return "", nil, fmt.Errorf("relative URL without a base")
	}
	host := u.Hostname()
	switch u.Scheme {
	case "http", "https", "ws", "wss", "ftp", "file":
		host = strings.ToLower(host)
		if net.ParseIP(host) != nil {
			return u.Scheme, nil, nil
		}
	}
	if host == "" || strings.HasPrefix(u.Host, "[") {
		return u.Scheme, nil, nil
	}
	return u.Scheme, &host, nil
}

// Cookies is cookies. The main run loop works while it waits.
func (w *InnerWebView) Cookies() (cookies []wry.Cookie, err error) {
	err = w.withStore(func(store ID) error {
		sender := make(chan []wry.Cookie, 1)
		sys.StoreGetAllCookies(store, func(native []nativeCookie) {
			result := make([]wry.Cookie, len(native))
			for i, c := range native {
				result[i] = cookieFromWKWebView(c)
			}
			sender <- result
		})
		cookies, err = waitForBlockingOperation(sender)
		return err
	})
	return cookies, err
}

// SetCookie is set_cookie. The main run loop works while it waits.
func (w *InnerWebView) SetCookie(cookie *wry.Cookie) error {
	return w.withCookie(cookie, sys.StoreSetCookie)
}

// DeleteCookie is delete_cookie. The main run loop works while it waits.
func (w *InnerWebView) DeleteCookie(cookie *wry.Cookie) error {
	return w.withCookie(cookie, sys.StoreDeleteCookie)
}

func (w *InnerWebView) withCookie(cookie *wry.Cookie, call func(store, cookie ID, done func())) error {
	return w.withStore(func(store ID) error {
		native, err := cookieIntoWKWebView(cookie)
		if err != nil {
			return err
		}
		defer sys.Release(native)
		sender := make(chan struct{}, 1)
		call(store, native, func() { sender <- struct{}{} })
		_, err = waitForBlockingOperation(sender)
		return err
	})
}

// withStore holds the store, as the application can close the web view while the loop runs.
func (w *InnerWebView) withStore(fn func(store ID) error) error {
	return w.enter(func(ID) error {
		store := sys.Retain(w.dataStore)
		defer sys.Release(store)
		return fn(store)
	})
}
