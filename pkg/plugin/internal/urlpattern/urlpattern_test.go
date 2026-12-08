package urlpattern

import (
	"net/url"
	"strings"
	"testing"
)

func mustScope(t *testing.T, s string) *Pattern {
	t.Helper()
	p, err := ParseScopeEntry(s)
	if err != nil {
		t.Fatalf("ParseScopeEntry(%q): %v", s, err)
	}
	return p
}

func allowed(t *testing.T, allow, deny []string, raw string) bool {
	t.Helper()
	u, err := CanonicalURL(raw)
	if err != nil {
		t.Fatalf("CanonicalURL(%q): %v", raw, err)
	}
	for _, d := range deny {
		if mustScope(t, d).Match(u) {
			return false
		}
	}
	for _, a := range allow {
		if mustScope(t, a).Match(u) {
			return true
		}
	}
	return false
}

// The cases of tauri-plugin-http src/scope.rs (plugins-workspace dbddc28).
func TestUpstreamHTTPScopeCases(t *testing.T) {
	type c struct {
		url  string
		want bool
	}
	run := func(name string, allow, deny []string, cases []c) {
		t.Run(name, func(t *testing.T) {
			for _, tc := range cases {
				if got := allowed(t, allow, deny, tc.url); got != tc.want {
					t.Errorf("allow=%v deny=%v %q = %v, want %v", allow, deny, tc.url, got, tc.want)
				}
			}
		})
	}
	run("denied_takes_precedence", []string{"http://localhost:8080/file.png"}, []string{"http://localhost:8080/*"}, []c{
		{"http://localhost:8080/file.png", false},
		{"http://localhost:8080?framework=tauri", false},
	})
	run("fixed_url", []string{"http://localhost:8080"}, nil, []c{
		{"http://localhost:8080", true},
		{"http://localhost:8080/", true},
		{"http://localhost:8080/file", true},
		{"http://localhost:8080/path/to/asset.png", true},
		{"http://localhost:8080/path/list?limit=50", true},
		{"https://localhost:8080", false},
		{"http://localhost:8081", false},
		{"http://local:8080", false},
	})
	run("fixed_path", []string{"http://localhost:8080/file.png"}, nil, []c{
		{"http://localhost:8080/file.png", true},
		{"http://localhost:8080/file.png?q=1", true},
		{"http://localhost:8080", false},
		{"http://localhost:8080/file", false},
		{"http://localhost:8080/file.png/other.jpg", false},
	})
	run("pattern_wildcard", []string{"http://localhost:8080/*.png"}, nil, []c{
		{"http://localhost:8080/file.png", true},
		{"http://localhost:8080/file.png#head", true},
		{"http://localhost:8080/assets/file.png", true},
		{"http://localhost:8080/assets/file.png?width=100&height=200", true},
		{"http://localhost:8080/file.jpeg", false},
	})
	run("domain_wildcard", []string{"http://*"}, nil, []c{
		{"http://something.else", true},
		{"http://something.else#tauri", true},
		{"http://something.else/path/to/file", true},
		{"http://something.else?rel=tauri", true},
		{"http://something.else/path/to/file.mp4?start=500", true},
		{"https://something.else", false},
	})
	run("domain_wildcard_path", []string{"http://*/*"}, nil, []c{
		{"http://something.else", true},
		{"http://something.else/path/to/file", true},
	})
	run("scheme_wildcard", []string{"*://*"}, nil, []c{
		{"http://something.else", true},
		{"http://something.else/path/to/file", true},
		{"file://path", true},
		{"file://path/to/file", true},
		{"https://something.else", true},
		{"https://something.else?x=1#frag", true},
	})
	run("scheme_wildcard_path", []string{"*://*/*"}, nil, []c{
		{"http://something.else", true},
		{"http://something.else/path/to/file", true},
		{"file://path/to/file", true},
		{"https://something.else", true},
	})
	run("validate_query", []string{"https://tauri.app/path?x=*"}, nil, []c{
		{"https://tauri.app/path?x=5", true},
		{"https://tauri.app/path?y=5", false},
	})
	run("validate_hash", []string{"https://tauri.app/path#frame*"}, nil, []c{
		{"https://tauri.app/path#frame", true},
		{"https://tauri.app/path#work", false},
	})
}

// URLPattern syntax from the WPT urlpattern data: named groups, optional
// groups, regexp groups, subdomain wildcards and default ports.
func TestURLPatternSyntax(t *testing.T) {
	cases := []struct {
		pattern string
		url     string
		want    bool
	}{
		{"http{s}?://{*.}?example.com/:product/:endpoint", "https://sub.example.com/foo/bar", true},
		{"http{s}?://{*.}?example.com/:product/:endpoint", "http://example.com/foo/bar", true},
		{"http{s}?://{*.}?example.com/:product/:endpoint", "https://example.com/foo", false},
		{"http{s}?://{*.}?example.com/:product/:endpoint", "https://evil.com/foo/bar", false},
		{"https://*.example.com/*", "https://api.example.com/v1", true},
		{"https://*.example.com/*", "https://example.com/v1", false},
		{"https://*.example.com/*", "https://api.example.com.evil.net/v1", false},
		{"https://example.com/api/:version(v\\d+)/*", "https://example.com/api/v2/x", true},
		{"https://example.com/api/:version(v\\d+)/*", "https://example.com/api/beta/x", false},
		{"https://example.com:443/*", "https://example.com/a", true},
		{"https://example.com:8443/*", "https://example.com/a", false},
		{"https://example.com?foo", "https://example.com/?foo", true},
		{"http://localhost:*", "http://localhost:3000/x", true},
		{"http://localhost:*", "http://localhost/x", true},
		{"http://[\\:\\:1]:8080/*", "http://[::1]:8080/a", true},
		{"https://user\\:pass@example.com/*", "https://user:pass@example.com/a", true},
		{"https://user\\:pass@example.com/*", "https://example.com/a", false},
		// Unescaped, ":pass" is a named group of the username (spec behaviour).
		{"https://user:pass@example.com/*", "https://user:pass@example.com/a", false},
		{"https://user:pass@example.com/*", "https://userx@example.com/a", true},
	}
	for _, tc := range cases {
		if got := allowed(t, []string{tc.pattern}, nil, tc.url); got != tc.want {
			t.Errorf("%q matches %q = %v, want %v", tc.pattern, tc.url, got, tc.want)
		}
	}
	for _, bad := range []string{"/relative/*", "example.com/*", "https://exa mple.com/*", "https://example.com/(", "https://example.com/:a/:a", "https://example.com:99999/*"} {
		if _, err := ParseScopeEntry(bad); err == nil {
			t.Errorf("ParseScopeEntry(%q) succeeded, want an error", bad)
		}
	}
}

// Inputs are canonicalized like a WHATWG URL before matching, so the URL that
// is checked is the URL that is requested: dot segments, case, default ports,
// backslashes and missing slashes cannot be used to leave an allowed prefix.
func TestCanonicalURLCannotEscapeScope(t *testing.T) {
	allow := []string{"https://api.example.com/v1/*"}
	cases := []struct {
		raw     string
		want    bool
		request string
	}{
		{"https://api.example.com/v1/users", true, "https://api.example.com/v1/users"},
		{"HTTPS://API.EXAMPLE.COM:443/v1/users", true, "https://api.example.com/v1/users"},
		{"https://api.example.com:0443/v1/x", true, "https://api.example.com/v1/x"},
		{"https://api.example.com/v1/../admin", false, "https://api.example.com/admin"},
		{"https://api.example.com/v1/%2e%2e/admin", false, "https://api.example.com/admin"},
		{"https://api.example.com/v1/./x", true, "https://api.example.com/v1/x"},
		{`https://api.example.com/v1\..\admin`, false, "https://api.example.com/admin"},
		{"https:api.example.com/v1/x", true, "https://api.example.com/v1/x"},
		{`https:\\api.example.com\v1\x`, true, "https://api.example.com/v1/x"},
		{`https://evil.com\@api.example.com/v1/x`, false, "https://evil.com/@api.example.com/v1/x"},
		{"https://api.example.com.evil.net/v1/x", false, "https://api.example.com.evil.net/v1/x"},
		{"https://api.example.com/v1/x?q=a b", true, "https://api.example.com/v1/x?q=a%20b"},
	}
	for _, tc := range cases {
		u, err := CanonicalURL(tc.raw)
		if err != nil {
			t.Errorf("CanonicalURL(%q): %v", tc.raw, err)
			continue
		}
		if u.String() != tc.request {
			t.Errorf("CanonicalURL(%q) = %q, want %q", tc.raw, u.String(), tc.request)
		}
		if got := mustScope(t, allow[0]).Match(u); got != tc.want {
			t.Errorf("%q allowed = %v, want %v", tc.raw, got, tc.want)
		}
	}
	for _, bad := range []string{"/relative", "https://ex%61mple.com/", "https://exa\nmple.com/", "https://café.com/", "https://example.com:70000/"} {
		if _, err := CanonicalURL(bad); err == nil {
			t.Errorf("CanonicalURL(%q) succeeded, want an error", bad)
		}
	}
}

// WHATWG host parsing: every IPv4 number form and every IPv6 spelling of an
// address reaches the same canonical host, so a deny on that host holds.
func TestCanonicalHostsCannotBypassDeny(t *testing.T) {
	cases := []struct{ raw, host string }{
		{"http://127.0.0.1:8080/", "127.0.0.1:8080"},
		{"http://0x7f.1:8080/", "127.0.0.1:8080"},
		{"http://127.1:8080/", "127.0.0.1:8080"},
		{"http://2130706433:8080/", "127.0.0.1:8080"},
		{"http://0x7f000001:8080/", "127.0.0.1:8080"},
		{"http://0177.0.0.1:8080/", "127.0.0.1:8080"},
		{"http://0X7F.0.0.01:8080/", "127.0.0.1:8080"},
		{"http://127.0.0.1.:8080/", "127.0.0.1:8080"},
		{"http://127.0.1:8080/", "127.0.0.1:8080"},
		{"http://[0:0:0:0:0:0:0:1]:8080/", "[::1]:8080"},
		{"http://[0000:0000::0001]:8080/", "[::1]:8080"},
		{"http://[::0:1]:8080/", "[::1]:8080"},
		{"http://[::FFFF:127.0.0.1]:8080/", "127.0.0.1:8080"},
		{"ws://0x7f.1:8080/", "127.0.0.1:8080"},
		{"http://[1:0:0:2:0:0:0:3]/", "[1:0:0:2::3]"},
		{"http://[1:0:0:2:0:0:3:4]/", "[1::2:0:0:3:4]"},
	}
	deny := []*Pattern{mustScope(t, "http://127.0.0.1:*"), mustScope(t, `http://[\:\:1]:*`), mustScope(t, "ws://127.0.0.1:*"), mustScope(t, `http://[\:\:ffff\:7f00\:1]:*`)}
	for _, tc := range cases {
		u, err := CanonicalURL(tc.raw)
		if err != nil {
			t.Errorf("CanonicalURL(%q): %v", tc.raw, err)
			continue
		}
		if u.Host != tc.host {
			t.Errorf("CanonicalURL(%q).Host = %q, want %q", tc.raw, u.Host, tc.host)
		}
		if strings.HasPrefix(tc.host, "127.") || strings.HasPrefix(tc.host, "[::") {
			denied := false
			for _, d := range deny {
				denied = denied || d.Match(u)
			}
			if !denied {
				t.Errorf("%q (canonical %s) escapes the loopback deny", tc.raw, u)
			}
		}
	}
	for _, bad := range []string{"http://256.0.0.1/", "http://1.2.3.4.5/", "http://0x100000000/", "http://1.2.3.08/", "http://[1:2]/", "http://[::1%25lo]/", "http://[1.2.3.4]/"} {
		if u, err := CanonicalURL(bad); err == nil {
			t.Errorf("CanonicalURL(%q) = %s, want an error", bad, u)
		}
	}
	// Literal hosts in a scope are parsed the same way, so a deny written in
	// another form still matches.
	u, _ := CanonicalURL("http://127.0.0.1/")
	for _, pat := range []string{"http://0x7f.1", "http://2130706433", "http://127.1"} {
		if !mustScope(t, pat).Match(u) {
			t.Errorf("scope %q does not match %s", pat, u)
		}
	}
	u6, _ := CanonicalURL("http://[::1]/")
	if !mustScope(t, `http://[0\:0\:0\:0\:0\:0\:0\:1]`).Match(u6) {
		t.Errorf("scope [0:0:0:0:0:0:0:1] does not match %s", u6)
	}
	if !mustScope(t, "http://10.0.0.*").Match(mustURL(t, "http://10.0.0.7/")) {
		t.Error("wildcard host pattern 10.0.0.* stopped matching")
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := CanonicalURL(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// Beyond WHATWG (and upstream): a trailing dot and an IPv4-mapped IPv6
// address reach the same peer as the plain host, so they canonicalize to it
// and a deny on localhost or 127.0.0.1 holds.
func TestCanonicalHostsStricterThanUpstream(t *testing.T) {
	cases := []struct{ raw, host string }{
		{"http://localhost./", "localhost"},
		{"http://LOCALHOST..:8080/", "localhost:8080"},
		{"https://example.com./x", "example.com"},
		{"http://[::ffff:7f00:1]/", "127.0.0.1"},
		{"http://[::ffff:127.0.0.1]:9/", "127.0.0.1:9"},
		{"http://[0:0:0:0:0:ffff:7f00:1]/", "127.0.0.1"},
		{"ws://localhost.:9/", "localhost:9"},
		{"ws://[::ffff:7f00:1]:9/", "127.0.0.1:9"},
	}
	deny := []*Pattern{mustScope(t, "http://localhost:*"), mustScope(t, "http://127.0.0.1:*"), mustScope(t, "https://example.com/*"),
		mustScope(t, "ws://localhost:*"), mustScope(t, "ws://127.0.0.1:*")}
	for _, tc := range cases {
		u, err := CanonicalURL(tc.raw)
		if err != nil {
			t.Errorf("CanonicalURL(%q): %v", tc.raw, err)
			continue
		}
		if u.Host != tc.host {
			t.Errorf("CanonicalURL(%q).Host = %q, want %q", tc.raw, u.Host, tc.host)
		}
		denied := false
		for _, d := range deny {
			denied = denied || d.Match(u)
		}
		if !denied {
			t.Errorf("%q (canonical %s) escapes the deny", tc.raw, u)
		}
	}
	for _, bad := range []string{"http://./", "http://.../"} {
		if u, err := CanonicalURL(bad); err == nil {
			t.Errorf("CanonicalURL(%q) = %s, want an error", bad, u)
		}
	}
	// The same rules apply to literal scope hosts.
	for pat, raw := range map[string]string{"http://localhost.": "http://localhost/", `http://[\:\:ffff\:7f00\:1]`: "http://127.0.0.1/", "http://[::ffff:7f00:1]": "http://127.0.0.1/"} {
		if !mustScope(t, pat).Match(mustURL(t, raw)) {
			t.Errorf("scope %q does not match %s", pat, raw)
		}
	}
}
