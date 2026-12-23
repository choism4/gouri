// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Upstream unit tests carried over from http 1.5.0 (src/uri/*.rs).

package http

import (
	"strings"
	"testing"
)

func TestURICharTable(t *testing.T) {
	// Upstream: uri/tests.rs::test_char_table
	for i, v := range uriChars {
		if v != 0 && int(v) != i {
			t.Fatalf("uriChars[%d] = %d, want %d", i, v, i)
		}
	}
}

func TestURIBuilderUpstream(t *testing.T) {
	// build_from_empty_path_and_query
	u, err := NewURIBuilder().
		SchemeValue(SchemeHTTP).
		Authority("localhost:8080").
		PathAndQuery("").
		Build()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !u.EqualString("http://localhost:8080") || u.Path() != "/" {
		t.Fatalf("got uri=%q path=%q", u.String(), u.Path())
	}

	// empty_path_and_query_remains_strict
	if _, err := ParsePathAndQuery(""); err == nil {
		t.Fatal("ParsePathAndQuery(\"\") must fail")
	}

	// authority_form_path_and_query_remains_strict
	if _, err := NewURIBuilder().PathAndQuery("localhost:8080").Build(); err == nil {
		t.Fatal("authority form in path_and_query must fail")
	}

	// build_from_uri
	orig := DefaultURI()
	built, err := NewURIBuilderFromURI(orig).Build()
	if err != nil || !built.Equal(orig) {
		t.Fatalf("build_from_uri = %q, %v", built.String(), err)
	}

	// build_star_for_http2
	star, err := NewURIBuilder().Scheme("https").Authority("example.com").PathAndQuery("*").Build()
	if err != nil {
		t.Fatalf("build_star_for_http2 failed: %v", err)
	}
	if sc, ok := star.Scheme(); !ok || !sc.Equal(SchemeHTTPS) || star.Path() != "*" {
		t.Fatalf("unexpected star URI: %q", star.String())
	}
	if h, ok := star.Host(); !ok || h != "example.com" {
		t.Fatalf("unexpected star host: %q, %v", h, ok)
	}

	// URIFromParts validation errors.
	scHTTP := SchemeHTTP
	auth, _ := ParseAuthority("example.com")
	pq, _ := ParsePathAndQuery("/a")
	if _, err := URIFromParts(URIParts{Scheme: &scHTTP, PathAndQuery: &pq}); err == nil || err.Error() != "authority missing" {
		t.Fatalf("missing authority err = %v", err)
	}
	if _, err := URIFromParts(URIParts{Scheme: &scHTTP, Authority: &auth}); err == nil || err.Error() != "path missing" {
		t.Fatalf("missing path err = %v", err)
	}
	if _, err := URIFromParts(URIParts{Authority: &auth, PathAndQuery: &pq}); err == nil || err.Error() != "scheme missing" {
		t.Fatalf("missing scheme err = %v", err)
	}
}

func TestURIUpstreamFormattingAndEquality(t *testing.T) {
	// test_uri_to_path_and_query
	cases := [][2]string{
		{"/", "/"},
		{"/foo?bar", "/foo?bar"},
		{"/foo?bar#nope", "/foo?bar"},
		{"http://hyper.rs", "/"},
		{"http://hyper.rs/", "/"},
		{"http://hyper.rs/path", "/path"},
		{"http://hyper.rs?query", "/?query"},
		{"*", "*"},
	}
	for _, tc := range cases {
		u, err := ParseURI(tc[0])
		if err != nil {
			t.Fatalf("ParseURI(%q) failed: %v", tc[0], err)
		}
		pq, ok := u.PathAndQuery()
		if !ok || pq.String() != tc[1] {
			t.Fatalf("URI(%q).PathAndQuery() = %q, %v; want %q", tc[0], pq.String(), ok, tc[1])
		}
		// EqualString and round-trip.
		if !u.EqualString(tc[0]) {
			t.Fatalf("URI(%q).EqualString(%q) = false", u.String(), tc[0])
		}
		rt, err := ParseURI(u.String())
		if err != nil || !rt.EqualString(tc[0]) {
			t.Fatalf("round-trip failed for %q -> %q: %v", tc[0], u.String(), err)
		}
	}

	// test_partial_eq_path_with_terminating_questionmark
	u, err := ParseURI("/path?")
	if err != nil || !u.EqualString("/path") {
		t.Fatalf("expected /path? == /path, got err=%v", err)
	}

	// test_authority_uri_parts_round_trip
	authURI, err := ParseURI("hyper.rs")
	if err != nil || authURI.String() != "hyper.rs" {
		t.Fatalf("authority URI = %q, %v", authURI.String(), err)
	}
	rt, err := URIFromParts(authURI.IntoParts())
	if err != nil || rt.String() != "hyper.rs" {
		t.Fatalf("authority parts round-trip = %q, %v", rt.String(), err)
	}

	// Scheme case-insensitive equality and custom scheme case preservation.
	sHTTP, _ := ParseScheme("HTTP")
	if !sHTTP.EqualString("http") || sHTTP.String() != "HTTP" {
		t.Fatalf("ParseScheme(HTTP) = %q", sHTTP.String())
	}

	// PathAndQuery.Equal checks both equal and unequal cases.
	pq1, _ := ParsePathAndQuery("/a?b=1")
	pq2, _ := ParsePathAndQuery("/a?b=1#ignored")
	pq3, _ := ParsePathAndQuery("/a?b=2")
	if !pq1.Equal(pq2) {
		t.Fatal("PathAndQuery.Equal returned false for equal values")
	}
	if pq1.Equal(pq3) {
		t.Fatal("PathAndQuery.Equal returned true for unequal values")
	}

	// Max URI and scheme limits.
	if _, err := ParseURI("http://localhost/" + strings.Repeat("a", 70*1024)); err == nil || err.Error() != "uri too long" {
		t.Fatalf("expected uri too long, got %v", err)
	}
	if _, err := ParseURI(strings.Repeat("a", 65) + "://localhost/"); err == nil || err.Error() != "scheme too long" {
		t.Fatalf("expected scheme too long, got %v", err)
	}
	if u64, err := ParseURI(strings.Repeat("a", 64) + "://localhost/"); err != nil {
		t.Fatalf("64-byte scheme failed: %v", err)
	} else if sc, _ := u64.SchemeStr(); len(sc) != 64 {
		t.Fatalf("64-byte scheme len = %d", len(sc))
	}
}
