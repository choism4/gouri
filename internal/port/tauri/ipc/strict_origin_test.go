package ipc

import (
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

func TestParseStrictOrigin(t *testing.T) {
	tests := []struct {
		name  string
		raw   string
		valid bool
	}{
		// Valid origins
		{"tauri unix", "tauri://localhost", true},
		{"tauri windows http", "http://tauri.localhost", true},
		{"tauri windows https", "https://tauri.localhost", true},
		{"gouri unix", "gouri://localhost", true},
		{"dev loopback port", "http://localhost:5173", true},
		{"dev ipv6 port", "http://[::1]:5173", true},

		// Uppercase scheme or host
		{"upper scheme tauri", "TAURI://localhost", false},
		{"mixed scheme http", "Http://tauri.localhost", false},
		{"upper scheme https", "HTTPS://tauri.localhost", false},
		{"upper host tauri", "http://TAURI.LOCALHOST", false},
		{"mixed host localhost", "tauri://Localhost", false},
		{"upper host localhost", "tauri://LOCALHOST", false},

		// Ports (default, empty, zero, leading zero, invalid)
		{"default port http 80", "http://tauri.localhost:80", false},
		{"default port https 443", "https://tauri.localhost:443", false},
		{"default port localhost 80", "http://localhost:80", false},
		{"empty port", "http://tauri.localhost:", false},
		{"port zero", "http://tauri.localhost:0", false},
		{"leading zero port", "http://tauri.localhost:080", false},
		{"port out of range", "http://tauri.localhost:99999", false},
		{"non-numeric port", "http://tauri.localhost:abc", false},
		{"ipv6 default port", "http://[::1]:80", false},

		// Trailing dot
		{"trailing dot tauri", "tauri://localhost.", false},
		{"trailing dot http", "http://tauri.localhost.", false},
		{"trailing dot https", "https://tauri.localhost.", false},

		// User info
		{"user only http", "http://user@tauri.localhost", false},
		{"user pass http", "http://user:pass@tauri.localhost", false},
		{"user only tauri", "tauri://user@localhost", false},
		{"user pass tauri", "tauri://a:b@localhost", false},
		{"empty userinfo", "http://@tauri.localhost", false},

		// Path, query, fragment, backslash
		{"path slash", "tauri://localhost/", false},
		{"path segment", "tauri://localhost/page", false},
		{"query", "http://tauri.localhost?a=1", false},
		{"fragment", "http://tauri.localhost#x", false},
		{"backslash", "http://tauri.localhost\\@evil.com", false},

		// Whitespace, opaque, empty
		{"empty", "", false},
		{"leading space", " tauri://localhost", false},
		{"trailing space", "tauri://localhost ", false},
		{"null", "null", false},
		{"about blank", "about:blank", false},
		{"about srcdoc", "about:srcdoc", false},
		{"data url", "data:text/html,hi", false},
		{"blob url", "blob:http://tauri.localhost/uuid", false},
		{"bare host", "localhost", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseStrictOrigin(tc.raw)
			if got := (err == nil); got != tc.valid {
				t.Errorf("ParseStrictOrigin(%q) valid=%v, want %v (err=%v)", tc.raw, got, tc.valid, err)
			}
		})
	}
}

func TestSameSenderOriginStrict(t *testing.T) {
	must := func(raw string) *url.URL {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("url.Parse(%q): %v", raw, err)
		}
		return u
	}
	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{"exact unix", "tauri://localhost/app", "tauri://localhost", true},
		{"exact win http", "http://tauri.localhost/app", "http://tauri.localhost", true},
		{"exact win https", "https://tauri.localhost/app", "https://tauri.localhost", true},
		{"non-default port mismatch", "tauri://localhost/app", "tauri://localhost:1234", false},
		{"trailing dot mismatch", "tauri://localhost./app", "tauri://localhost", false},
		{"trailing dot mismatch win", "http://tauri.localhost/app", "http://tauri.localhost.", false},
		{"subdomain lookalike", "http://tauri.localhost/app", "http://evil.tauri.localhost", false},
		{"suffix lookalike", "http://tauri.localhost/app", "http://tauri.localhost.evil.com", false},
		{"similar host", "http://tauri.localhost/app", "http://not-tauri.localhost", false},
		{"scheme mismatch unix vs http", "tauri://localhost/app", "http://tauri.localhost", false},
		{"scheme mismatch http vs https", "http://tauri.localhost/app", "https://tauri.localhost", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameSenderOrigin(must(tc.a), must(tc.b)); got != tc.want {
				t.Errorf("sameSenderOrigin(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestAuthorizeSchemeRejectsStrictOrigin(t *testing.T) {
	auth, err := NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	auth.AllowCommand("ping", acl.LocalContext())
	p := Protocol{Authority: auth, InvokeKey: "secret-key"}
	view := &protocolTestView{}
	sender := rt.CommittedSender{URL: "tauri://localhost/index.html", Label: "main", MainFrame: true, IsCurrent: func() bool { return true }}

	for _, origin := range []string{
		"TAURI://localhost",
		"tauri://Localhost",
		"tauri://localhost.",
		"tauri://user@localhost",
		"tauri://localhost:1234",
		"tauri://localhost/index.html",
		"http://tauri.localhost",
		"http://evil.tauri.localhost",
		"http://tauri.localhost.evil.com",
		"http://tauri.localhost:80",
	} {
		req, err := http.BuildRequest(
			http.NewRequestBuilder().Method("POST").URI("tauri://localhost/__ipc__/ping").
				Header("Origin", origin).
				Header("Tauri-Invoke-Key", p.InvokeKey),
			[]byte(nil),
		)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := p.AuthorizeScheme(view, "ping", req, sender)
		if got.view != nil {
			t.Errorf("AuthorizeScheme unexpectedly accepted origin %q", origin)
		}
	}
}
