package ipc

import (
	"context"
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

type allowAllPolicy struct{}

func (allowAllPolicy) Scripts(_, _ string, g, u []rt.InitializationScript) []rt.InitializationScript {
	return append(g, u...)
}
func (allowAllPolicy) Refused(_, _, _, _, _ string) {}
func (allowAllPolicy) OwnDocument(string) bool      { return false }

func (allowAllPolicy) Authorize(_, _, _, cmd string) (context.Context, string, error) {
	return context.Background(), cmd, nil
}

func TestAuthorizeSchemeAbsentOriginOnWebKit(t *testing.T) {
	a, err := NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetMacOS)
	if err != nil {
		t.Fatal(err)
	}
	a.AllowCommand("echo", acl.LocalContext())
	v := &protocolTestView{}
	const key = "apple-origin-key"

	makeReq := func(uri string, headers ...[2]string) http.Request[[]byte] {
		b := http.NewRequestBuilder().Method("POST").URI(uri).Header(invokeKeyHeader, key)
		for _, kv := range headers {
			b = b.Header(kv[0], kv[1])
		}
		req, err := http.BuildRequest(b, []byte(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		return req
	}

	liveSender := CommittedSender{Label: "main", URL: "tauri://localhost/index.html", MainFrame: true, IsCurrent: func() bool { return true }}

	for _, tc := range []struct {
		name   string
		apple  bool
		policy DocumentPolicy
		sender CommittedSender
		req    http.Request[[]byte]
		wantOK bool
	}{
		{"apple absent origin live main frame", true, allowAllPolicy{}, liveSender, makeReq("tauri://localhost/__ipc__/echo"), true},
		{"apple absent origin foreign referer ignored", true, allowAllPolicy{}, liveSender, makeReq("tauri://localhost/__ipc__/echo", [2]string{"Referer", "https://evil.example/"}), true},
		{"apple absent origin without policy refused", true, nil, liveSender, makeReq("tauri://localhost/__ipc__/echo"), false},
		{"non-apple absent origin refused", false, allowAllPolicy{}, liveSender, makeReq("tauri://localhost/__ipc__/echo"), false},
		{"apple empty origin header refused", true, allowAllPolicy{}, liveSender, makeReq("tauri://localhost/__ipc__/echo", [2]string{"Origin", ""}), false},
		{"apple null origin refused", true, allowAllPolicy{}, liveSender, makeReq("tauri://localhost/__ipc__/echo", [2]string{"Origin", "null"}), false},
		{"apple foreign origin refused", true, allowAllPolicy{}, liveSender, makeReq("tauri://localhost/__ipc__/echo", [2]string{"Origin", "https://evil.example"}), false},
		{"apple subframe absent origin refused", true, allowAllPolicy{}, CommittedSender{Label: "main", URL: "tauri://localhost/sub.html", MainFrame: false, IsCurrent: func() bool { return true }}, makeReq("tauri://localhost/__ipc__/echo"), false},
		{"apple frame unknown absent origin refused", true, allowAllPolicy{}, CommittedSender{Label: "main", URL: "tauri://localhost/sub.html", MainFrame: true, FrameUnknown: true, IsCurrent: func() bool { return true }}, makeReq("tauri://localhost/__ipc__/echo"), false},
		{"apple http scheme absent origin refused", true, allowAllPolicy{}, CommittedSender{Label: "main", URL: "http://tauri.localhost/index.html", MainFrame: true, IsCurrent: func() bool { return true }}, makeReq("http://tauri.localhost/__ipc__/echo"), false},
		{"apple mismatched sender origin refused", true, allowAllPolicy{}, CommittedSender{Label: "main", URL: "https://other.example/index.html", MainFrame: true, IsCurrent: func() bool { return true }}, makeReq("tauri://localhost/__ipc__/echo"), false},
		{"apple duplicate origin refused", true, allowAllPolicy{}, liveSender, func() http.Request[[]byte] {
			b := http.NewRequestBuilder().Method("POST").URI("tauri://localhost/__ipc__/echo").Header(invokeKeyHeader, key)
			b.HeadersMut().Append(http.MustParseHeaderName("Origin"), http.MustHeaderValue("tauri://localhost"))
			b.HeadersMut().Append(http.MustParseHeaderName("Origin"), http.MustHeaderValue("tauri://localhost"))
			r, err := http.BuildRequest(b, []byte(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			return r
		}(), false},
	} {
		// WebKitGTK is the same engine and leaves the header out too.
		for engine, p := range map[string]Protocol{
			"WKWebView": {Apple: tc.apple},
			"WebKitGTK": {WebKitGTK: tc.apple},
		} {
			t.Run(tc.name+"/"+engine, func(t *testing.T) {
				p.Policy, p.Authority, p.InvokeKey = tc.policy, a, key
				auth, _ := p.AuthorizeScheme(v, "echo", tc.req, tc.sender)
				_, _, ok := auth.For(v)
				if ok != tc.wantOK {
					t.Errorf("ok=%v, want %v", ok, tc.wantOK)
				}
			})
		}
	}
}

// ownBlank allows everything and counts about:blank as the document of the application.
type ownBlank struct {
	allowAllPolicy
	own     bool
	refused *[]string
}

func (p ownBlank) OwnDocument(string) bool { return p.own }
func (p ownBlank) Refused(_, _, document, cmd, _ string) {
	*p.refused = append(*p.refused, cmd+" of "+document)
}

// about:blank is a foreign document unless the application made it, and only the main frame counts. Every refusal is told.
func TestAuthorizeBlankDocument(t *testing.T) {
	a, err := NewRuntimeAuthority(nil, &acl.Resolved{}, acl.TargetMacOS)
	if err != nil {
		t.Fatal(err)
	}
	v := &protocolTestView{}
	blank, _ := url.Parse("about:blank")
	for _, tc := range []struct {
		name       string
		own, frame bool
		address    string
		want       bool
	}{
		{"of the application", true, false, "about:blank", true},
		{"of another page", false, false, "about:blank", false},
		{"in a frame", true, true, "about:blank", false},
		{"another document without an origin", true, false, "data:text/html,x", false},
	} {
		var refused []string
		p := Protocol{Policy: ownBlank{own: tc.own, refused: &refused}, Authority: a, InvokeKey: "key"}
		auth, denied := p.Authorize(v, InvokeRequest{Command: "echo", InvokeKey: "key", URL: blank, Sender: CommittedSender{Label: "main", URL: tc.address, MainFrame: !tc.frame}})
		if _, _, ok := auth.For(v); ok != tc.want || (denied == "") != tc.want || (len(refused) == 0) != tc.want {
			t.Errorf("%s: allowed %v, answer %q, told %q", tc.name, ok, denied, refused)
		}
	}
}
