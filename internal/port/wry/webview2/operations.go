// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webview2/mod.rs: the functions on a living web view of
// the second half (1581-1638, 1739-1913, 1932-1951).
//
// Each one holds its own reference to what it uses. Not upstream: on a closed web view it
// returns ErrWebViewClosed.

package webview2

import (
	"time"

	"github.com/choism4/gouri/internal/port/wry"
)

var _ wry.InnerWebView = InnerWebView{}

// withWebView runs the function with a reference of its own to the web view.
func (w InnerWebView) withWebView(function func(webview WebView2) error) error {
	if w.IsClosed() {
		return ErrWebViewClosed
	}
	webview := w.webview.Clone()
	defer webview.Release()
	return intoError(function(webview.Get()))
}

// Eval is InnerWebView::eval (1581). callback may be nil. It runs on the thread of the web
// view with the result as JSON, or an empty string if the script threw an error.
func (w InnerWebView) Eval(js string, callback func(string)) error {
	return w.withWebView(func(webview WebView2) error { return executeScript(webview, js, callback) })
}

// URL is InnerWebView::url (1594).
func (w InnerWebView) URL() (url string, err error) {
	err = w.withWebView(func(webview WebView2) (err error) {
		url, err = webview.Source()
		return err
	})
	return url, err
}

// Zoom is InnerWebView::zoom (1598).
func (w InnerWebView) Zoom(scaleFactor float64) error {
	if w.IsClosed() {
		return ErrWebViewClosed
	}
	controller := w.controller.Clone()
	defer controller.Release()
	return intoError(controller.Get().SetZoomFactor(scaleFactor))
}

// LoadURL is InnerWebView::load_url (1602).
func (w InnerWebView) LoadURL(url string) error {
	return w.withWebView(func(webview WebView2) error { return webview.Navigate(url) })
}

// LoadURLWithHeaders is InnerWebView::load_url_with_headers (1607).
func (w InnerWebView) LoadURLWithHeaders(url string, headers *wry.HeaderMap) error {
	return w.withWebView(func(webview WebView2) error {
		env := w.env.Clone()
		defer env.Release()
		return handlers{w.sys}.LoadURLWithHeaders(webview, env.Get(), url, headers)
	})
}

// LoadHTML is InnerWebView::load_html (1611).
func (w InnerWebView) LoadHTML(html string) error {
	return w.withWebView(func(webview WebView2) error { return webview.NavigateToString(html) })
}

// Reload is InnerWebView::reload (1616).
func (w InnerWebView) Reload() error { return w.withWebView(WebView2.Reload) }

// GoForward is InnerWebView::go_forward (1620).
func (w InnerWebView) GoForward() error { return w.withWebView(WebView2.GoForward) }

// GoBack is InnerWebView::go_back (1624).
func (w InnerWebView) GoBack() error { return w.withWebView(WebView2.GoBack) }

// CanGoForward is InnerWebView::can_go_forward (1628).
func (w InnerWebView) CanGoForward() (can bool, err error) {
	err = w.withWebView(func(webview WebView2) (err error) {
		can, err = webview.CanGoForward()
		return err
	})
	return can, err
}

// CanGoBack is InnerWebView::can_go_back (1634).
func (w InnerWebView) CanGoBack() (can bool, err error) {
	err = w.withWebView(func(webview WebView2) (err error) {
		can, err = webview.CanGoBack()
		return err
	})
	return can, err
}

// Print is InnerWebView::print (1932).
func (w InnerWebView) Print() error { return w.Eval("window.print()", nil) }

// ClearAllBrowsingData is InnerWebView::clear_all_browsing_data (1939). It does not wait, and
// the answer is ignored.
func (w InnerWebView) ClearAllBrowsingData() error {
	return w.withWebView(func(webview WebView2) error {
		webview13, err := webview.AsWebView13()
		if err != nil {
			return err
		}
		defer webview13.Release()
		base, err := webview13.Profile()
		if err != nil {
			return err
		}
		defer base.Release()
		profile, err := base.AsProfile2()
		if err != nil {
			return err
		}
		defer profile.Release()
		return profile.ClearBrowsingDataAll(func(HRESULT) HRESULT { return S_OK })
	})
}

// --- Cookies ---

// The seconds that time::OffsetDateTime can hold: the years -9999 to 9999.
const minTimestamp, maxTimestamp = int64(-377705116800), int64(253402300799)

// readCookie collects the values and the first error of cookie_from_win32.
func readCookie[T any](err *error, get func() (T, error)) *T {
	var value T
	if *err == nil {
		value, *err = get()
	}
	return &value
}

// cookieFromWin32 is cookie_from_win32 (1739).
func cookieFromWin32(cookie Cookie) (wry.Cookie, error) {
	var err error
	result := wry.Cookie{
		Name:     *readCookie(&err, cookie.Name),
		Value:    *readCookie(&err, cookie.Value),
		Domain:   readCookie(&err, cookie.Domain),
		Path:     readCookie(&err, cookie.Path),
		HTTPOnly: readCookie(&err, cookie.IsHttpOnly),
		Secure:   readCookie(&err, cookie.IsSecure),
	}
	sameSite := wry.SameSiteNone
	switch *readCookie(&err, cookie.SameSite) {
	case COREWEBVIEW2_COOKIE_SAME_SITE_KIND_LAX:
		sameSite = wry.SameSiteLax
	case COREWEBVIEW2_COOKIE_SAME_SITE_KIND_STRICT:
		sameSite = wry.SameSiteStrict
	}
	result.SameSite = &sameSite
	session := *readCookie(&err, cookie.IsSession)
	expires := *readCookie(&err, cookie.Expires)
	if err != nil {
		return wry.Cookie{}, err
	}
	// wry.Cookie has no difference between a session cookie and an unknown time.
	if expires != -1 && !session && !(expires >= float64(maxTimestamp)+1) && !(expires <= float64(minTimestamp)-1) {
		seconds := int64(0) // what Rust makes of NaN
		if expires == expires {
			seconds = int64(expires)
		}
		at := time.Unix(seconds, 0).UTC()
		result.Expires = &at
	}
	return result, nil
}

// cookieIntoWin32 is cookie_into_win32 (1797).
func cookieIntoWin32(manager CookieManager, cookie *wry.Cookie, now time.Time) (Owned[Cookie], error) {
	var none Owned[Cookie]
	domain, path := "", ""
	if normalized := cookie.DomainNormalized(); normalized != nil {
		domain = *normalized
	}
	if cookie.Path != nil {
		path = *cookie.Path
	}
	native, err := manager.CreateCookie(cookie.Name, cookie.Value, domain, path)
	if err != nil {
		return none, err
	}
	owned := Own(native)
	fail := func(err error) (Owned[Cookie], error) {
		owned.Release()
		return none, err
	}

	var expires *int64
	if cookie.MaxAge != nil {
		at := saturatingAdd(now, *cookie.MaxAge)
		expires = &at
	} else if cookie.Expires != nil {
		at := cookie.Expires.Unix()
		expires = &at
	}
	if expires != nil {
		if err := native.SetExpires(float64(*expires)); err != nil {
			return fail(err)
		}
	}
	if cookie.HTTPOnly != nil {
		if err := native.SetIsHttpOnly(*cookie.HTTPOnly); err != nil {
			return fail(err)
		}
	}
	if cookie.SameSite != nil {
		sameSite := COREWEBVIEW2_COOKIE_SAME_SITE_KIND_NONE
		switch *cookie.SameSite {
		case wry.SameSiteLax:
			sameSite = COREWEBVIEW2_COOKIE_SAME_SITE_KIND_LAX
		case wry.SameSiteStrict:
			sameSite = COREWEBVIEW2_COOKIE_SAME_SITE_KIND_STRICT
		}
		if err := native.SetSameSite(sameSite); err != nil {
			return fail(err)
		}
	}
	if cookie.Secure != nil {
		if err := native.SetIsSecure(*cookie.Secure); err != nil {
			return fail(err)
		}
	}
	return owned, nil
}

// saturatingAdd is OffsetDateTime::saturating_add and unix_timestamp.
func saturatingAdd(now time.Time, age wry.CookieDuration) int64 {
	switch {
	case age.Seconds >= maxTimestamp-now.Unix():
		return maxTimestamp
	case age.Seconds <= minTimestamp-now.Unix():
		return minTimestamp
	}
	return now.Add(time.Duration(age.Nanos)).Unix() + age.Seconds
}

// CookiesForURL is InnerWebView::cookies_for_url (1842).
func (w InnerWebView) CookiesForURL(url string) ([]wry.Cookie, error) { return w.cookies(&url) }

// Cookies is InnerWebView::cookies (1847).
func (w InnerWebView) Cookies() ([]wry.Cookie, error) { return w.cookies(nil) }

// cookies is cookies_inner (1851). It waits for the answer with a message pump. A cookie
// that cannot be read is left out.
func (w InnerWebView) cookies(uri *string) (cookies []wry.Cookie, err error) {
	err = w.withCookieManager(func(manager CookieManager) error {
		answer := &reply[[]wry.Cookie]{}
		defer answer.drop()
		if err := manager.GetCookies(uri, func(code HRESULT, list CookieList) HRESULT {
			return answer.invoke(func() ([]wry.Cookie, error) {
				if code < 0 {
					return nil, windowsError(w.sys, code)
				}
				return readCookies(list)
			})
		}); err != nil {
			return err
		}
		cookies, err = answer.wait(w.sys, w.windowGone)
		return err
	})
	return cookies, err
}

func readCookies(list CookieList) ([]wry.Cookie, error) {
	cookies := []wry.Cookie{}
	if list == nil {
		return cookies, nil
	}
	defer Retain(list).Release()
	count, err := list.Count()
	if err != nil {
		return nil, err
	}
	for i := range count {
		native, err := list.GetValueAtIndex(i)
		if err != nil {
			return nil, err
		}
		cookie, err := cookieFromWin32(native)
		native.Release()
		if err == nil {
			cookies = append(cookies, cookie)
		}
	}
	return cookies, nil
}

func (w InnerWebView) withCookieManager(function func(manager CookieManager) error) error {
	return w.withWebView(func(webview WebView2) error {
		webview2, err := webview.AsWebView2_2()
		if err != nil {
			return err
		}
		defer webview2.Release()
		manager, err := webview2.CookieManager()
		if err != nil {
			return err
		}
		defer manager.Release()
		return function(manager)
	})
}

// SetCookie is InnerWebView::set_cookie (1895).
func (w InnerWebView) SetCookie(cookie *wry.Cookie) error {
	return w.changeCookie(cookie, CookieManager.AddOrUpdateCookie)
}

// DeleteCookie is InnerWebView::delete_cookie (1905).
func (w InnerWebView) DeleteCookie(cookie *wry.Cookie) error {
	return w.changeCookie(cookie, CookieManager.DeleteCookie)
}

func (w InnerWebView) changeCookie(cookie *wry.Cookie, change func(CookieManager, Cookie) error) error {
	return w.withCookieManager(func(manager CookieManager) error {
		native, err := cookieIntoWin32(manager, cookie, time.Now())
		if err != nil {
			return err
		}
		defer native.Release()
		return change(manager, native.Get())
	})
}
