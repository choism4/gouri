package tauri

import (
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"testing"
)

func TestWebviewDataURL(t *testing.T) {
	const plain = "data:text/plain,Hello%20there"
	const markup = "data:text/html,%3Cp%3EHi%3C/p%3E"
	const encoded = "data:text/html;base64,PHA+SGk8L3A+"
	const page = `data:text/html,<html><head><meta http-equiv="Content-Security-Policy" content="script-src 'none'"></head><body><p>Hi</p></body></html>`
	m := &AppManager{context: &Context{}}
	parse := func(raw string) *url.URL {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	if err := m.prepareDataURL(parse(plain)); err == nil || err.Error() != "invalid window url: data URLs are not supported without the `webview-data-url` feature." {
		t.Fatalf("disabled feature: %v", err)
	}
	m.context.WebviewDataURL = true
	check := func(raw, want string) {
		t.Helper()
		u := parse(raw)
		if err := m.prepareDataURL(u); err != nil || u.String() != want {
			t.Errorf("%q: got %q, %v, want %q", raw, u, err, want)
		}
	}
	check(encoded, encoded)
	sec := &m.context.Config.App.Security
	sec.Csp = &tauriutils.Csp{IsPolicy: true, Policy: "script-src 'none'"}
	check(plain, plain)
	check(markup, page)
	check(encoded, page)
	check("data:text/plain,%3Cp%3EHi%3C/p%3E#part", page+"#part")
	m.context.Dev = true
	check(markup, page)
	sec.DevCsp = &tauriutils.Csp{IsPolicy: true, Policy: "default-src 'self'"}
	check(markup, `data:text/html,<html><head><meta http-equiv="Content-Security-Policy" content="default-src 'self'"></head><body><p>Hi</p></body></html>`)
	m.context.Dev = false
	check(markup, page)
}
