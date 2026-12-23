// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Tests for custom_protocol_workaround.go (carries over upstream test
// tests::checks_if_custom_protocol_uri plus additional edge-case tests).

package wry

import "testing"

// Upstream test: custom_protocol_workaround::tests::checks_if_custom_protocol_uri.
func TestChecksIfCustomProtocolURI(t *testing.T) {
	scheme := "http"
	uri := "http://wry.localhost/path/to/page"
	if !IsWorkAroundURI(uri, scheme, "wry") {
		t.Fatalf("expected %q to match protocol %q", uri, "wry")
	}
	if IsWorkAroundURI(uri, scheme, "asset") {
		t.Fatalf("expected %q not to match protocol %q", uri, "asset")
	}
}

func TestIsWorkAroundURIEdgeCases(t *testing.T) {
	cases := []struct {
		name     string
		uri      string
		scheme   string
		protocol string
		want     bool
	}{
		{name: "https match", uri: "https://asset.localhost/file.png", scheme: "https", protocol: "asset", want: true},
		{name: "scheme mismatch", uri: "https://wry.localhost/a", scheme: "http", protocol: "wry", want: false},
		{name: "case sensitive scheme", uri: "HTTP://wry.localhost/a", scheme: "http", protocol: "wry", want: false},
		{name: "case sensitive protocol", uri: "http://WRY.localhost/a", scheme: "http", protocol: "wry", want: false},
		{name: "missing dot after protocol", uri: "http://wrylocalhost/a", scheme: "http", protocol: "wry", want: false},
		{name: "trailing dot only", uri: "http://wry.", scheme: "http", protocol: "wry", want: true},
		{name: "prefix substring", uri: "http://wry2.localhost/a", scheme: "http", protocol: "wry", want: false},
		{name: "empty uri", uri: "", scheme: "http", protocol: "wry", want: false},
		{name: "missing scheme separator", uri: "http:wry.localhost/a", scheme: "http", protocol: "wry", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := IsWorkAroundURI(tc.uri, tc.scheme, tc.protocol)
			if got != tc.want {
				t.Fatalf("IsWorkAroundURI(%q, %q, %q) = %v, want %v", tc.uri, tc.scheme, tc.protocol, got, tc.want)
			}
		})
	}
}

func TestWorkAroundPrefixesAndRoundTrip(t *testing.T) {
	if got := OriginalURIPrefix("wry"); got != "wry://" {
		t.Fatalf("OriginalURIPrefix = %q, want %q", got, "wry://")
	}
	if got := WorkAroundURIPrefix("http", "wry"); got != "http://wry." {
		t.Fatalf("WorkAroundURIPrefix(http) = %q, want %q", got, "http://wry.")
	}
	if got := WorkAroundURIPrefix("https", "asset"); got != "https://asset." {
		t.Fatalf("WorkAroundURIPrefix(https) = %q, want %q", got, "https://asset.")
	}

	orig := "wry://localhost/abc?x=1#frag"
	applied := ApplyURIWorkAround(orig, "https", "wry")
	if applied != "https://wry.localhost/abc?x=1#frag" {
		t.Fatalf("ApplyURIWorkAround = %q", applied)
	}
	reverted := RevertURIWorkAround(applied, "https", "wry")
	if reverted != orig {
		t.Fatalf("RevertURIWorkAround = %q, want %q", reverted, orig)
	}
}

// Upstream quirk: str::replace replaces every occurrence, not only the leading prefix.
func TestWorkAroundReplacesAllOccurrences(t *testing.T) {
	orig := "wry://localhost/redirect?next=wry://other/path"
	wantApplied := "http://wry.localhost/redirect?next=http://wry.other/path"
	gotApplied := ApplyURIWorkAround(orig, "http", "wry")
	if gotApplied != wantApplied {
		t.Fatalf("ApplyURIWorkAround = %q, want %q", gotApplied, wantApplied)
	}
	gotReverted := RevertURIWorkAround(gotApplied, "http", "wry")
	if gotReverted != orig {
		t.Fatalf("RevertURIWorkAround = %q, want %q", gotReverted, orig)
	}
}
