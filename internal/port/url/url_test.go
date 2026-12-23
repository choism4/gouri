// Copyright 2013-2016 The rust-url developers.
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0> or the MIT license
// <LICENSE-MIT or http://opensource.org/licenses/MIT>, at your
// option. This file may not be copied, modified, or distributed
// except according to those terms.

package url

import "testing"

func TestPercentEncodingAndSetters(t *testing.T) {
	if got := UTF8PercentEncode("foo <bar>?", PathSet); got != "foo%20%3Cbar%3E%3F" {
		t.Fatalf("PathSet encode: got %q", got)
	}
	if got := UTF8PercentEncode("a'b", SpecialQuerySet); got != "a%27b" {
		t.Fatalf("SpecialQuerySet encode: got %q", got)
	}
	if got := UTF8PercentEncode("a'b", QuerySet); got != "a'b" {
		t.Fatalf("QuerySet encode: got %q", got)
	}
	if got := string(PercentDecode([]byte("foo%20bar%3f%zz%2"))); got != "foo bar?%zz%2" {
		t.Fatalf("PercentDecode: got %q", got)
	}

	u, err := Parse("http://example.com:8080/a/b?q=1#h")
	if err != nil {
		t.Fatal(err)
	}
	if err := u.SetUsername("u:s"); err != nil {
		t.Fatal(err)
	}
	if err := u.SetPassword("p@s", true); err != nil {
		t.Fatal(err)
	}
	if err := u.QuirksSetPort("80"); err != nil {
		t.Fatal(err)
	}
	if u.String() != "http://u%3As:p%40s@example.com/a/b?q=1#h" {
		t.Fatalf("after setters: got %q", u.String())
	}
	u.SetPath("/x?y#z")
	if u.Path() != "/x%3Fy%23z" {
		t.Fatalf("SetPath: got %q", u.Path())
	}

	// Opaque URL set_path mirrors url::Url::set_path.
	d, err := Parse("data:dummy,test")
	if err != nil {
		t.Fatal(err)
	}
	d.SetPath("/abc")
	if d.Path() != "%2Fabc" {
		t.Fatalf("opaque SetPath: got %q", d.Path())
	}

	// IDNA unicode serialization of origin.
	idn, err := Parse("https://bücher.example:443/x")
	if err != nil {
		t.Fatal(err)
	}
	if got := idn.Origin().ASCIISerialization(); got != "https://xn--bcher-kva.example" {
		t.Fatalf("ascii origin: got %q", got)
	}
	if got := idn.Origin().UnicodeSerialization(); got != "https://bücher.example" {
		t.Fatalf("unicode origin: got %q", got)
	}
}
