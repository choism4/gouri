// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package webview2

import (
	"math"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/wry"
)

// webOperations are the functions of operations.go with the calls they make.
func webOperations() map[string]struct {
	run   func(w InnerWebView) error
	calls []string
} {
	type op = struct {
		run   func(w InnerWebView) error
		calls []string
	}
	cookie := &wry.Cookie{Name: "n", Value: "v", MaxAge: &wry.CookieDuration{Seconds: 1}, HTTPOnly: ptr(true), SameSite: ptr(wry.SameSiteLax), Secure: ptr(true)}
	setters := []string{"AsWebView2_2", "CookieManager", "CreateCookie", "SetExpires", "SetIsHttpOnly(true)", "SetSameSite(1)", "SetIsSecure(true)"}
	return map[string]op{
		"Eval":         {func(w InnerWebView) error { return w.Eval("x", nil) }, []string{"ExecuteScriptWithResult"}},
		"Print":        {InnerWebView.Print, []string{"ExecuteScriptWithResult"}},
		"URL":          {func(w InnerWebView) error { _, err := w.URL(); return err }, []string{"Source"}},
		"Zoom":         {func(w InnerWebView) error { return w.Zoom(1.5) }, []string{"SetZoomFactor"}},
		"LoadURL":      {func(w InnerWebView) error { return w.LoadURL("https://x") }, []string{"Navigate"}},
		"LoadHTML":     {func(w InnerWebView) error { return w.LoadHTML("<p>") }, []string{"NavigateToString"}},
		"Reload":       {InnerWebView.Reload, []string{"Reload"}},
		"GoBack":       {InnerWebView.GoBack, []string{"GoBack"}},
		"GoForward":    {InnerWebView.GoForward, []string{"GoForward"}},
		"CanGoBack":    {func(w InnerWebView) error { _, err := w.CanGoBack(); return err }, []string{"CanGoBack"}},
		"CanGoForward": {func(w InnerWebView) error { _, err := w.CanGoForward(); return err }, []string{"CanGoForward"}},
		"LoadURLWithHeaders": {func(w InnerWebView) error { return w.LoadURLWithHeaders("https://x", wry.NewHeaderMap()) },
			[]string{"AsEnvironment9", "CreateWebResourceRequest", "AsWebView10", "NavigateWithWebResourceRequest"}},
		"ClearAllBrowsingData": {InnerWebView.ClearAllBrowsingData, []string{"AsWebView13", "Profile", "AsProfile2", "ClearBrowsingDataAll"}},
		"Cookies":              {func(w InnerWebView) error { _, err := w.Cookies(); return err }, []string{"AsWebView2_2", "CookieManager", "GetCookies", "Count"}},
		"CookiesForURL": {func(w InnerWebView) error { _, err := w.CookiesForURL("https://x"); return err },
			[]string{"AsWebView2_2", "CookieManager", "GetCookies(https://x)", "Count"}},
		"SetCookie":    {func(w InnerWebView) error { return w.SetCookie(cookie) }, append(setters[:7:7], "AddOrUpdateCookie")},
		"DeleteCookie": {func(w InnerWebView) error { return w.DeleteCookie(cookie) }, append(setters[:7:7], "DeleteCookie")},
	}
}

// Every function: its calls, each of them failing, the web view closing inside each of
// them, and after Close.
func TestWebOperations(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for name, o := range webOperations() {
			t.Run(name, func(t *testing.T) {
				s := realScene(child)
				w := s.mustOpen(t)
				s.sys.calls = nil
				equal(t, "error", o.run(w), nil)
				calls := quiet(s.sys.calls)
				for i, c := range calls {
					if len(c) > 11 && c[:11] == "SetExpires(" {
						calls[i] = "SetExpires"
					}
				}
				equal(t, "calls", calls, o.calls)
				s.closed(t, w)
				equal(t, "after Close", o.run(w), ErrWebViewClosed)

				for _, op := range ops(o.calls) {
					s := realScene(child)
					w := s.mustOpen(t)
					s.sys.count = map[string]int{}
					failure := WindowsError{Code: -11, Message: op}
					s.sys.fail[op] = failure
					want := error(wry.WebView2Error{Err: failure})
					if op == "CreateWebResourceRequest#1" { // upstream ignores it
						want = nil
					}
					equal(t, op, o.run(w), want)
					s.closed(t, w)

					for _, how := range []string{"web view", "window"} {
						s := realScene(child)
						w := s.mustOpen(t)
						s.sys.count = map[string]int{}
						s.sys.on[op] = func() {
							if how == "window" {
								s.sys.destroy(s.parent)
							} else {
								_ = w.Close()
							}
						}
						_ = o.run(w)
						equal(t, op, len(s.sys.on), 0)
						s.closed(t, w)
					}
				}
			})
		}
	})
}

func TestWebOperationValues(t *testing.T) {
	s := realScene(true)
	w := s.mustOpen(t)
	webview := s.webview()
	webview.url = "https://here"
	url, _ := w.URL()
	equal(t, "address", url, "https://here")
	back, _ := w.CanGoBack()
	forward, _ := w.CanGoForward()
	equal(t, "history", back && forward, true)
	_, _, _ = w.Zoom(1.25), w.Reload(), w.ClearAllBrowsingData()
	equal(t, "zoom", webview.zoom, 1.25)
	equal(t, "reloads", webview.reloads, 1)
	equal(t, "cleared", webview.cleared, 1)
	_ = w.LoadHTML("<b>")
	equal(t, "html", webview.html, "<b>")
	_ = w.LoadURL("app://localhost") // not rewritten, as upstream
	equal(t, "address", webview.url, "app://localhost")
	s.sys.pump()
	s.closed(t, w)
}

// The window ends while GetCookies is awaited. The answer comes late.
func TestCookiesWait(t *testing.T) {
	for _, how := range []string{"web view", "window", "quit"} {
		s := realScene(true)
		w := s.mustOpen(t)
		s.sys.answer = "never"
		s.webview().cookies = []*fakeCookie{{name: "a"}}
		message := func() { _ = w.Close() }
		want := error(ErrWebViewClosed)
		switch how {
		case "window":
			message = func() { s.sys.destroy(s.parent) }
		case "quit":
			message, want = nil, wry.WebView2Error{Err: TaskCanceledError{}}
		}
		s.sys.queue = append(s.sys.queue, message)
		cookies, err := w.Cookies()
		equal(t, how, err, want)
		equal(t, "cookies", len(cookies), 0)
		equal(t, "late", s.sys.late[0](), E_UNEXPECTED)
		s.closed(t, w)
	}
}

func TestReadCookies(t *testing.T) {
	s := realScene(true)
	w := s.mustOpen(t)
	at := func(seconds int64) *time.Time { return ptr(time.Unix(seconds, 0).UTC()) }
	for _, c := range []struct {
		cookie   fakeCookie
		expires  *time.Time
		sameSite wry.SameSite
	}{
		{fakeCookie{expires: 1700000000.9, sameSite: 1, httpOnly: true}, at(1700000000), wry.SameSiteLax},
		{fakeCookie{expires: -1, sameSite: 2, secure: true}, nil, wry.SameSiteStrict},
		{fakeCookie{expires: 5, session: true}, nil, wry.SameSiteNone},
		{fakeCookie{expires: -1.5, sameSite: 9}, at(-1), wry.SameSiteNone},
		{fakeCookie{expires: 253402300799}, at(253402300799), wry.SameSiteNone},
		{fakeCookie{expires: 253402300800}, nil, wry.SameSiteNone},
		{fakeCookie{expires: -377705116800}, at(-377705116800), wry.SameSiteNone},
		{fakeCookie{expires: -377705116801}, nil, wry.SameSiteNone},
		{fakeCookie{expires: math.Inf(1)}, nil, wry.SameSiteNone},
		{fakeCookie{expires: math.NaN()}, at(0), wry.SameSiteNone},
	} {
		c.cookie.name, c.cookie.value, c.cookie.domain, c.cookie.path = "n", "v", ".x.org", "/p"
		s.webview().cookies = []*fakeCookie{{name: "broken", broken: true}, &c.cookie}
		cookies, err := w.Cookies()
		equal(t, "error", err, nil)
		equal(t, "cookies", cookies, []wry.Cookie{{
			Name: "n", Value: "v", Domain: ptr(".x.org"), Path: ptr("/p"), Expires: c.expires,
			HTTPOnly: &c.cookie.httpOnly, Secure: &c.cookie.secure, SameSite: &c.sameSite,
		}})
	}

	s.webview().noCookies = true
	cookies, err := w.Cookies()
	equal(t, "no list", cookies, []wry.Cookie{})
	equal(t, "error", err, nil)
	s.webview().asyncHR = -4
	_, err = w.Cookies()
	equal(t, "error", err, error(wry.WebView2Error{Err: WindowsError{Code: -4, Message: "message fffffffc"}}))
	s.webview().noCookies, s.webview().asyncHR = false, 0
	s.sys.fail["GetValueAtIndex"] = WindowsError{Code: -5}
	_, err = w.Cookies()
	equal(t, "error", err, error(wry.WebView2Error{Err: WindowsError{Code: -5}}))
	s.closed(t, w)
}

func TestWriteCookies(t *testing.T) {
	s := realScene(true)
	w := s.mustOpen(t)
	expires := time.Unix(1700000000, 999)
	for want, cookie := range map[string]wry.Cookie{
		"AddOrUpdateCookie n=v  []": {Name: "n", Value: "v"},
		"AddOrUpdateCookie n=v x.org/p [SetExpires(1700000000) SetIsHttpOnly(false) SetSameSite(2) SetIsSecure(true)]": {Name: "n", Value: "v",
			Domain: ptr(".x.org"), Path: ptr("/p"), Expires: &expires, HTTPOnly: ptr(false), SameSite: ptr(wry.SameSiteStrict), Secure: ptr(true)},
		"AddOrUpdateCookie n=v  [SetSameSite(0)]":            {Name: "n", Value: "v", SameSite: ptr(wry.SameSiteNone)},
		"AddOrUpdateCookie n=v  [SetExpires(253402300799)]":  {Name: "n", Value: "v", Expires: &expires, MaxAge: &wry.CookieDuration{Seconds: math.MaxInt64}},
		"AddOrUpdateCookie n=v  [SetExpires(-377705116800)]": {Name: "n", Value: "v", MaxAge: &wry.CookieDuration{Seconds: math.MinInt64}},
	} {
		s.webview().changed = nil
		equal(t, "error", w.SetCookie(&cookie), nil)
		equal(t, "cookie", s.webview().changed, []string{want})
	}
	_ = w.DeleteCookie(&wry.Cookie{Name: "n"})
	equal(t, "cookie", s.webview().changed[1], "DeleteCookie n=  []")
	now := time.Unix(1000, 500_000_000)
	equal(t, "age", saturatingAdd(now, wry.CookieDuration{Seconds: 10}), 1010)
	equal(t, "age", saturatingAdd(now, wry.CookieDuration{Seconds: 10, Nanos: 500_000_000}), 1011)
	equal(t, "age", saturatingAdd(now, wry.CookieDuration{Seconds: -10, Nanos: -600_000_000}), 989)
	s.closed(t, w)
}
