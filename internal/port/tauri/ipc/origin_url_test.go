package ipc

import (
	"context"
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

type allowAllDocPolicy struct{}

func (allowAllDocPolicy) Scripts(_, _ string, gen, user []rt.InitializationScript) []rt.InitializationScript {
	return append(gen, user...)
}
func (allowAllDocPolicy) Refused(_, _, _, _, _ string) {}
func (allowAllDocPolicy) OwnDocument(string) bool      { return false }

func (allowAllDocPolicy) Authorize(_, _, _, cmd string) (context.Context, string, error) {
	return context.Background(), cmd, nil
}

// TestOriginParsingMatchesTauriURLCrate compares internal/port/url.Parse,
// parseInvokeRequest, and AuthorizeScheme directly against the answers
// recorded from Rust url = "=2.5.9" (the Url::parse called by Tauri 2.12.7
// src/ipc/protocol.rs:487-495).
func TestOriginParsingMatchesTauriURLCrate(t *testing.T) {
	tests := []struct {
		raw         string
		ok          bool
		wantNorm    string
		wantHasHost bool
		wantOpaque  bool
	}{
		{"tauri://localhost", true, "tauri://localhost", true, false},
		{"http://tauri.localhost", true, "http://tauri.localhost/", true, false},
		{"https://tauri.localhost", true, "https://tauri.localhost/", true, false},
		{"gouri://localhost", true, "gouri://localhost", true, false},
		{"http://localhost:5173", true, "http://localhost:5173/", true, false},
		{"http://[::1]:5173", true, "http://[::1]:5173/", true, false},
		{"TAURI://localhost", true, "tauri://localhost", true, false},
		{"Http://tauri.localhost", true, "http://tauri.localhost/", true, false},
		{"HTTPS://tauri.localhost", true, "https://tauri.localhost/", true, false},
		{"http://TAURI.LOCALHOST", true, "http://tauri.localhost/", true, false},
		{"tauri://Localhost", true, "tauri://Localhost", true, false},
		{"tauri://LOCALHOST", true, "tauri://LOCALHOST", true, false},
		{"http://[2001:DB8::1]:5173", true, "http://[2001:db8::1]:5173/", true, false},
		{"http://tauri.localhost:80", true, "http://tauri.localhost/", true, false},
		{"https://tauri.localhost:443", true, "https://tauri.localhost/", true, false},
		{"http://localhost:80", true, "http://localhost/", true, false},
		{"http://tauri.localhost:", true, "http://tauri.localhost/", true, false},
		{"http://tauri.localhost:0", true, "http://tauri.localhost:0/", true, false},
		{"http://tauri.localhost:080", true, "http://tauri.localhost/", true, false},
		{"http://tauri.localhost:99999", false, "", false, false},
		{"http://tauri.localhost:abc", false, "", false, false},
		{"http://[::1]:80", true, "http://[::1]/", true, false},
		{"tauri://localhost:1234", true, "tauri://localhost:1234", true, false},
		{"tauri://localhost.", true, "tauri://localhost.", true, false},
		{"http://tauri.localhost.", true, "http://tauri.localhost./", true, false},
		{"https://tauri.localhost.", true, "https://tauri.localhost./", true, false},
		{"http://user@tauri.localhost", true, "http://user@tauri.localhost/", true, false},
		{"http://user:pass@tauri.localhost", true, "http://user:pass@tauri.localhost/", true, false},
		{"tauri://user@localhost", true, "tauri://user@localhost", true, false},
		{"tauri://a:b@localhost", true, "tauri://a:b@localhost", true, false},
		{"http://@tauri.localhost", true, "http://tauri.localhost/", true, false},
		{"tauri://localhost/", true, "tauri://localhost/", true, false},
		{"tauri://localhost/page", true, "tauri://localhost/page", true, false},
		{"http://tauri.localhost?a=1", true, "http://tauri.localhost/?a=1", true, false},
		{"http://tauri.localhost#x", true, "http://tauri.localhost/#x", true, false},
		{"http://tauri.localhost\\@evil.com", true, "http://tauri.localhost/@evil.com", true, false},
		{"http://evil.tauri.localhost", true, "http://evil.tauri.localhost/", true, false},
		{"http://tauri.localhost.evil.com", true, "http://tauri.localhost.evil.com/", true, false},
		{"http://not-tauri.localhost", true, "http://not-tauri.localhost/", true, false},
		{"tauri://localhost.evil.com", true, "tauri://localhost.evil.com", true, false},
		{"", false, "", false, false},
		{" tauri://localhost", true, "tauri://localhost", true, false},
		{"tauri://localhost ", true, "tauri://localhost", true, false},
		{"null", false, "", false, false},
		{"about:blank", true, "about:blank", false, true},
		{"about:srcdoc", true, "about:srcdoc", false, true},
		{"data:text/html,hi", true, "data:text/html,hi", false, true},
		{"blob:http://tauri.localhost/uuid", true, "blob:http://tauri.localhost/uuid", false, true},
		{"localhost", false, "", false, false},
		{"http://tauri.localhost%2e", true, "http://tauri.localhost./", true, false},
		{"http://tauri.localhost%00.evil", false, "", false, false},
		{"tauri://localhost:0", true, "tauri://localhost:0", true, false},
	}

	p := Protocol{InvokeKey: "secret-key"}
	for _, tc := range tests {
		t.Run(tc.raw, func(t *testing.T) {
			u, err := url.Parse(tc.raw)
			if got := (err == nil); got != tc.ok {
				t.Fatalf("url.Parse(%q) ok=%v, want %v (err=%v)", tc.raw, got, tc.ok, err)
			}
			if tc.ok {
				if u.String() != tc.wantNorm {
					t.Errorf("url.Parse(%q).String() = %q, want %q", tc.raw, u.String(), tc.wantNorm)
				}
				if u.HasHost() != tc.wantHasHost || u.CannotBeABase() != tc.wantOpaque {
					t.Errorf("url.Parse(%q) hasHost=%v opaque=%v, want %v/%v", tc.raw, u.HasHost(), u.CannotBeABase(), tc.wantHasHost, tc.wantOpaque)
				}
			}

			// Verify parseInvokeRequest matches Tauri's Url::parse behavior on Origin header.
			req, rerr := http.BuildRequest(
				http.NewRequestBuilder().Method("POST").URI("tauri://localhost/ping").
					Header("Content-Type", "application/json").
					Header("Origin", tc.raw).
					Header("Tauri-Invoke-Key", p.InvokeKey).
					Header("Tauri-Callback", "1").
					Header("Tauri-Error", "2"),
				[]byte("{}"),
			)
			if rerr != nil {
				// Invalid HTTP header bytes (e.g. leading/trailing space rejected by http crate).
				return
			}
			gotReq, perr := p.parseInvokeRequest(req)
			if gotOK := (perr == nil); gotOK != tc.ok {
				t.Errorf("parseInvokeRequest(Origin=%q) ok=%v, want %v (err=%v)", tc.raw, gotOK, tc.ok, perr)
			}
			if tc.ok && perr == nil && gotReq.URL.String() != tc.wantNorm {
				t.Errorf("parseInvokeRequest(Origin=%q).URL = %q, want %q", tc.raw, gotReq.URL.String(), tc.wantNorm)
			}
		})
	}
}

func TestSameSenderOriginAndAuthorizeSchemeMatchTauri(t *testing.T) {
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
		{"upper scheme normalized", "tauri://localhost/app", "TAURI://localhost", true},
		{"upper host normalized http", "http://tauri.localhost/app", "http://TAURI.LOCALHOST", true},
		{"default port normalized http", "http://tauri.localhost/app", "http://tauri.localhost:80", true},
		{"default port normalized https", "https://tauri.localhost/app", "https://tauri.localhost:443", true},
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

	// AuthorizeScheme accepts what Tauri's Url::parse normalizes to the sender origin
	// and rejects everything Tauri refuses or that mismatches the committed sender.
	auth, err := NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	auth.AllowCommand("ping", acl.LocalContext())
	p := Protocol{Policy: allowAllDocPolicy{}, Authority: auth, InvokeKey: "secret-key"}
	view := &protocolTestView{}
	sender := rt.CommittedSender{URL: "tauri://localhost/index.html", Label: "main", MainFrame: true, IsCurrent: func() bool { return true }}

	for _, origin := range []string{
		"tauri://localhost",
		"TAURI://localhost",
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
		got, denial := p.AuthorizeScheme(view, "ping", req, sender)
		if got.view == nil {
			t.Errorf("AuthorizeScheme unexpectedly rejected Tauri-valid origin %q (denial=%q)", origin, denial)
		}
	}
	for _, origin := range []string{
		"null",
		"localhost",
		"tauri://Localhost",
		"tauri://localhost.",
		"tauri://localhost:1234",
		"http://tauri.localhost",
		"http://evil.tauri.localhost",
		"http://tauri.localhost.evil.com",
		"http://tauri.localhost%00.evil",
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
