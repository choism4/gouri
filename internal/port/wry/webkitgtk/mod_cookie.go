// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webkitgtk/mod.rs: the cookies, and the module ffi, which adds
// get_all_cookies to the crate webkit2gtk.

package webkitgtk

import (
	"time"

	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/wry"
)

// cookieFromSoupCookie is cookie_from_soup_cookie.
func cookieFromSoupCookie(c native.Cookie) wry.Cookie {
	sameSite := wry.SameSiteNone
	if c.SameSite != nil {
		switch *c.SameSite {
		case native.SameSiteLax:
			sameSite = wry.SameSiteLax
		case native.SameSiteStrict:
			sameSite = wry.SameSiteStrict
		}
	}
	cookie := wry.Cookie{
		Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
		HTTPOnly: c.HTTPOnly, Secure: c.Secure, SameSite: &sameSite,
	}
	if c.Expires != nil {
		expires := time.Unix(*c.Expires, 0).UTC()
		cookie.Expires = &expires
	}
	return cookie
}

// cookieIntoSoupCookie is cookie_into_soup_cookie. Upstream panics for a date that GLib does not have.
func cookieIntoSoupCookie(cookie *wry.Cookie) (native.Cookie, error) {
	c := native.Cookie{
		Name: cookie.Name, Value: cookie.Value, Domain: cookie.DomainNormalized(), Path: cookie.Path,
		HTTPOnly: cookie.HTTPOnly, Secure: cookie.Secure, MaxAge: -1,
	}
	if cookie.MaxAge != nil {
		c.MaxAge = int32(cookie.MaxAge.WholeSeconds()) // cut to 32 bits, as upstream
	}
	if cookie.Expires != nil {
		const first, last = -62135596800, 253402300799 // the years 1 to 9999
		seconds := cookie.Expires.Unix()
		if seconds < first || seconds > last {
			return c, ErrCookieDateNotValid
		}
		c.Expires = &seconds
	}
	if cookie.SameSite != nil {
		sameSite := native.SameSiteNone
		switch *cookie.SameSite {
		case wry.SameSiteLax:
			sameSite = native.SameSiteLax
		case wry.SameSiteStrict:
			sameSite = native.SameSiteStrict
		}
		c.SameSite = &sameSite
	}
	return c, nil
}

// withCookies starts something with the cookie manager, and runs the loop until it has called done. The
// application can do anything meanwhile, also close the web view.
//
// Upstream waits for ever if there is no cookie manager.
func (w *InnerWebView) withCookies(start func(manager ID, done func(error))) error {
	return w.enter(func(webview ID) error {
		var manager ID
		if data := sys.ViewWebsiteDataManager(webview); data != 0 {
			manager = sys.DataManagerCookieManager(data)
		}
		if manager == 0 {
			return ErrNoCookieManager
		}
		var result error
		finished := false
		start(manager, func(err error) { result, finished = err, true })
		for {
			sys.MainIteration()
			if finished {
				break
			}
		}
		if result != nil {
			return wry.GlibError{Err: result}
		}
		return nil
	})
}

func (w *InnerWebView) readCookies(start func(manager ID, done func([]native.Cookie, error))) (cookies []wry.Cookie, err error) {
	err = w.withCookies(func(manager ID, done func(error)) {
		start(manager, func(list []native.Cookie, err error) {
			for _, c := range list {
				cookies = append(cookies, cookieFromSoupCookie(c))
			}
			done(err)
		})
	})
	return cookies, err
}

// CookiesForURL is cookies_for_url. It runs the loop until WebKit answers.
func (w *InnerWebView) CookiesForURL(url string) ([]wry.Cookie, error) {
	return w.readCookies(func(manager ID, done func([]native.Cookie, error)) { sys.CookiesForURL(manager, url, done) })
}

// Cookies is cookies. It runs the loop until WebKit answers.
func (w *InnerWebView) Cookies() ([]wry.Cookie, error) {
	return w.readCookies(func(manager ID, done func([]native.Cookie, error)) { sys.AllCookies(manager, done) })
}

// SetCookie is set_cookie. It runs the loop until WebKit answers.
func (w *InnerWebView) SetCookie(cookie *wry.Cookie) error {
	c, err := cookieIntoSoupCookie(cookie)
	if err != nil {
		return err
	}
	return w.withCookies(func(manager ID, done func(error)) { sys.AddCookie(manager, c, done) })
}

// DeleteCookie is delete_cookie. It runs the loop until WebKit answers.
func (w *InnerWebView) DeleteCookie(cookie *wry.Cookie) error {
	c, err := cookieIntoSoupCookie(cookie)
	if err != nil {
		return err
	}
	return w.withCookies(func(manager ID, done func(error)) { sys.DeleteCookie(manager, c, done) })
}
