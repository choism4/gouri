//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// Without a display: every symbol is there, and a cookie comes back from libsoup as it went in.
func TestNativeWithoutDisplay(t *testing.T) {
	a, err := load()
	if err != nil {
		if os.Getenv("GOURI_NEED_WEBKITGTK") == "" && strings.Contains(err.Error(), "cannot open shared object") {
			t.Skip(err) // the comparison in CI has the libraries, and sets the variable
		}
		t.Fatal(err)
	}
	if major, minor, _ := a.Version(); major != 2 || minor < 40 {
		t.Errorf("WebKitGTK %d.%d", major, minor)
	}
	yes, no, domain, path, expires := true, false, "example.com", "/x", int64(4102444800)
	for site := range 3 {
		in := Cookie{Name: "n", Value: "é", Domain: &domain, Path: &path, Secure: &yes, HTTPOnly: &no, SameSite: &site, Expires: &expires, MaxAge: -1}
		c := a.newCookie(in)
		out := a.readCookie(c)
		a.cookieFree(c)
		in.MaxAge = out.MaxAge // is not read
		if !reflect.DeepEqual(in, out) {
			t.Errorf("%+v\n%+v", in, out)
		}
	}
	c := a.newCookie(Cookie{Name: "session", MaxAge: -1})
	if out := a.readCookie(c); out.Expires != nil {
		t.Error("a session cookie expires")
	}
	a.cookieFree(c)
}
