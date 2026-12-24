package desktopadapter

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestTauriOriginTransportFixes(t *testing.T) {
	const key = "transport-key"

	setup := func(t *testing.T, goos string, https, useTauri, withPolicy, apple bool, senderURL string, mainFrame, frameUnknown bool) (
		rt.UriSchemeProtocolHandler, *httpsPolicyView, *Bindings, *port.Documents, string, func() string,
	) {
		t.Helper()
		target := acl.TargetMacOS
		if goos == "windows" {
			target = acl.TargetWindows
		}
		a, err := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, target)
		if err != nil {
			t.Fatal(err)
		}
		a.AllowCommand("echo", acl.LocalContext())
		c := &tauri.Context{Authority: a}
		app := Application{
			UseTauriOrigin: useTauri,
			GOOS:           goos,
			WindowHTTPS:    map[string]bool{"main": https},
		}
		if _, err := ConnectIPC(IPCOptions{Policy: allowPolicy("echo")})(nil, c, app); err != nil {
			t.Fatal(err)
		}
		b := NewBindings(BindingOptions{
			Direct: func(_ context.Context, r core.InvokeRequest) core.InvokeResponse {
				return core.InvokeResponse{ID: r.ID, OK: true, Data: "ok"}
			},
		})
		if _, err := b.Connect(nil, c, app); err != nil {
			t.Fatal(err)
		}
		docs := port.NewDocuments("main")
		sender := rt.CommittedSender{
			URL:          senderURL,
			Label:        "main",
			MainFrame:    mainFrame,
			FrameUnknown: frameUnknown,
			IsCurrent:    func() bool { return true },
		}
		docVal := announceForTest(t, docs, sender)
		v := &httpsPolicyView{boundView: &boundView{policyView: &policyView{label: "main", window: "main"}}, https: https}
		var docPolicy port.DocumentPolicy
		if withPolicy {
			docPolicy = c.DocumentPolicy
		}
		p := port.Protocol{
			Policy:    docPolicy,
			Authority: a,
			InvokeKey: key,
			Apple:     apple,
			Documents: func(port.ProtocolView) *port.Documents { return docs },
			Lookup:    func(string) port.ProtocolView { return v },
		}
		handler := b.Scheme(p, func(_ string, _ http.Request[[]byte], reply func(http.Response[[]byte])) {
			reply(failure(499)) // sentinel: not intercepted
		})
		makeToken := func() string {
			docOrigin := ipc.OriginFromURL(senderURL)
			tok, ok := b.responses.put(document{
				view:    v,
				window:  "main",
				origin:  docOrigin,
				command: "echo",
				current: func() bool { return true },
				ctx:     context.Background(),
			}, ipc.ResponseEntry{OK: true, Data: []byte(`"stored"`), IsBinary: true})
			if !ok {
				t.Fatalf("failed to store response for origin %q (https=%v)", docOrigin, https)
			}
			return tok
		}
		return handler, v, b, docs, docVal, makeToken
	}

	call := func(t *testing.T, handler rt.UriSchemeProtocolHandler, method, uri string, headers map[string]string, body []byte) uint16 {
		t.Helper()
		b := http.NewRequestBuilder().Method(method).URI(uri)
		for k, v := range headers {
			b = b.Header(k, v)
		}
		req, err := http.BuildRequest(b, body)
		if err != nil {
			t.Fatal(err)
		}
		var status uint16
		handler("main", req, func(res http.Response[[]byte]) { status = res.Status.Uint16() })
		return status
	}

	t.Run("windows accepts both raw and reverted spellings for direct and stored paths", func(t *testing.T) {
		for _, https := range []bool{false, true} {
			origin := TauriOrigin("windows", https)
			for _, withPolicy := range []bool{true, false} {
				handler, _, _, _, docVal, makeToken := setup(t, "windows", https, true, withPolicy, false, origin+"/index.html", true, false)
				wantStatus := uint16(200)
				if !withPolicy {
					wantStatus = 403
				}
				for _, base := range []string{origin, "tauri://localhost"} {
					// Direct call
					st := call(t, handler, "POST", base+"/__ipc__/echo?id=1", map[string]string{
						"Origin":            origin,
						"Tauri-Invoke-Key":  key,
						port.DocumentHeader: docVal,
					}, []byte(`{}`))
					if st != wantStatus {
						t.Errorf("https=%v withPolicy=%v direct %s: status=%d, want %d", https, withPolicy, base, st, wantStatus)
					}
					// Stored response path (fresh token per call; responses are one-shot).
					tok := makeToken()
					stRes := call(t, handler, "GET", base+"/__ipc_res__/"+tok, map[string]string{
						"Origin":            origin,
						"Tauri-Invoke-Key":  key,
						port.DocumentHeader: docVal,
					}, nil)
					if stRes != wantStatus {
						t.Errorf("https=%v withPolicy=%v stored %s: status=%d, want %d", https, withPolicy, base, stRes, wantStatus)
					}
				}
				// Reverted URI with tauri://localhost Origin header on Windows must be refused.
				stBadOrigin := call(t, handler, "POST", "tauri://localhost/__ipc__/echo?id=2", map[string]string{
					"Origin":            "tauri://localhost",
					"Tauri-Invoke-Key":  key,
					port.DocumentHeader: docVal,
				}, []byte(`{}`))
				if stBadOrigin != 403 {
					t.Errorf("https=%v wrong Origin tauri://localhost: status=%d, want 403", https, stBadOrigin)
				}
				// Absent Origin on Windows must be refused even with valid live document.
				stNoOrigin := call(t, handler, "POST", "tauri://localhost/__ipc__/echo?id=3", map[string]string{
					"Tauri-Invoke-Key":  key,
					port.DocumentHeader: docVal,
				}, []byte(`{}`))
				if stNoOrigin != 403 {
					t.Errorf("https=%v absent Origin on Windows: status=%d, want 403", https, stNoOrigin)
				}
				// Non-matching URIs must pass through (499).
				for _, badURI := range []string{
					"tauri://other/__ipc__/echo",
					"http://tauri.localhost.example/__ipc__/echo",
					"tauri://localhost:1234/__ipc__/echo",
					"tauri://user@localhost/__ipc__/echo",
					"other://localhost/__ipc__/echo",
				} {
					if st := call(t, handler, "POST", badURI, map[string]string{"Origin": origin}, []byte(`{}`)); st != 499 {
						t.Errorf("bad URI %q: status=%d, want 499 (not intercepted)", badURI, st)
					}
				}
			}
		}
	})

	t.Run("macos absent Origin requires live main-frame document matching request origin", func(t *testing.T) {
		for _, withPolicy := range []bool{true, false} {
			handler, _, _, docs, docVal, makeToken := setup(t, "darwin", false, true, withPolicy, true, "tauri://localhost/index.html", true, false)
			wantOK := uint16(200)
			if !withPolicy {
				wantOK = 403
			}
			// Absent Origin + live main-frame matching document (even with foreign Referer: Referer is ignored).
			st := call(t, handler, "POST", "tauri://localhost/__ipc__/echo?id=1", map[string]string{
				"Referer":           "https://evil.example/",
				"Tauri-Invoke-Key":  key,
				port.DocumentHeader: docVal,
			}, []byte(`{}`))
			if st != wantOK {
				t.Errorf("withPolicy=%v absent Origin direct: status=%d, want %d", withPolicy, st, wantOK)
			}
			tok := makeToken()
			stRes := call(t, handler, "GET", "tauri://localhost/__ipc_res__/"+tok, map[string]string{
				"Tauri-Invoke-Key":  key,
				port.DocumentHeader: docVal,
			}, nil)
			if stRes != wantOK {
				t.Errorf("withPolicy=%v absent Origin stored: status=%d, want %d", withPolicy, stRes, wantOK)
			}
			// Explicit empty Origin, null Origin, foreign Origin, and wrong-scheme Origin must all be refused.
			for _, badOrigin := range []string{"", "null", "https://evil.example", "http://tauri.localhost"} {
				stBad := call(t, handler, "POST", "tauri://localhost/__ipc__/echo?id=2", map[string]string{
					"Origin":            badOrigin,
					"Referer":           "tauri://localhost/",
					"Tauri-Invoke-Key":  key,
					port.DocumentHeader: docVal,
				}, []byte(`{}`))
				if stBad != 403 {
					t.Errorf("withPolicy=%v direct Origin=%q: status=%d, want 403", withPolicy, badOrigin, stBad)
				}
				tokBad := makeToken()
				stBadRes := call(t, handler, "GET", "tauri://localhost/__ipc_res__/"+tokBad, map[string]string{
					"Origin":            badOrigin,
					"Referer":           "tauri://localhost/",
					"Tauri-Invoke-Key":  key,
					port.DocumentHeader: docVal,
				}, nil)
				if stBadRes != 403 {
					t.Errorf("withPolicy=%v stored Origin=%q: status=%d, want 403", withPolicy, badOrigin, stBadRes)
				}
			}
			// Missing document value with Referer: tauri://localhost returns 412 immediately.
			if stDoc := call(t, handler, "POST", "tauri://localhost/__ipc__/echo?id=3", map[string]string{
				"Referer":          "tauri://localhost/",
				"Tauri-Invoke-Key": key,
			}, []byte(`{}`)); stDoc != uint16(port.DocumentRefused.Uint16()) {
				t.Errorf("withPolicy=%v missing doc: status=%d, want %d", withPolicy, stDoc, port.DocumentRefused.Uint16())
			}
			// Replaced (old) document value with Referer: tauri://localhost returns 412 immediately.
			docs.Announce(rt.CommittedSender{URL: "tauri://localhost/new.html", Label: "main", MainFrame: true, IsCurrent: func() bool { return true }}, docs.Prefix()+"fedcba9876543210fedcba9876543210:tauri://localhost/new.html")
			if stDoc := call(t, handler, "POST", "tauri://localhost/__ipc__/echo?id=3", map[string]string{
				"Referer":           "tauri://localhost/",
				"Tauri-Invoke-Key":  key,
				port.DocumentHeader: docVal,
			}, []byte(`{}`)); stDoc != uint16(port.DocumentRefused.Uint16()) {
				t.Errorf("withPolicy=%v old doc: status=%d, want %d", withPolicy, stDoc, port.DocumentRefused.Uint16())
			}
		}

		// Subframe: Documents refuses subframe announcements, so close waits return 412;
		// also test direct checkDirectOriginForRequest with a subframe sender -> 403.
		if _, st, _ := checkDirectOriginForRequest(true, "darwin", false, "main", "tauri://localhost/__ipc__/echo", map[string]string{"Referer": "tauri://localhost/"}, []byte(`{}`), true, rt.CommittedSender{
			Label: "main", URL: "tauri://localhost/frame.html", MainFrame: false, IsCurrent: func() bool { return true },
		}); st != 403 {
			t.Errorf("subframe absent Origin: status=%d, want 403", st)
		}

		// Different attested sender origin with absent Origin must be refused.
		otherHandler, _, _, _, otherDoc, _ := setup(t, "darwin", false, true, true, true, "https://other.example/index.html", true, false)
		if st := call(t, otherHandler, "POST", "tauri://localhost/__ipc__/echo?id=5", map[string]string{
			"Referer":           "tauri://localhost/",
			"Tauri-Invoke-Key":  key,
			port.DocumentHeader: otherDoc,
		}, []byte(`{}`)); st != 403 {
			t.Errorf("different sender origin absent Origin: status=%d, want 403", st)
		}
	})

	t.Run("default gouri origin mode stays unchanged", func(t *testing.T) {
		handler, _, _, _, docVal, _ := setup(t, "darwin", false, false, true, true, "gouri://localhost/index.html", true, false)
		// Default mode still accepts absent Origin on gouri://localhost with empty/same Referer.
		if st := call(t, handler, "POST", "gouri://localhost/__ipc__/echo?id=1", map[string]string{
			"Tauri-Invoke-Key":  key,
			port.DocumentHeader: docVal,
		}, []byte(`{}`)); st != 200 {
			t.Errorf("default mode absent Origin: status=%d, want 200", st)
		}
		// Default mode still rejects foreign Referer when Origin is absent.
		if st := call(t, handler, "POST", "gouri://localhost/__ipc__/echo?id=2", map[string]string{
			"Referer":           "https://evil.example/",
			"Tauri-Invoke-Key":  key,
			port.DocumentHeader: docVal,
		}, []byte(`{}`)); st != 403 {
			t.Errorf("default mode foreign Referer: status=%d, want 403", st)
		}
	})

	t.Run("raw router policy accepts app tauri origin via runtime guard", func(t *testing.T) {
		for _, tc := range []struct {
			goos   string
			https  bool
			apple  bool
			reqURI string
			origin string
			absent bool
		}{
			{"windows", false, false, "tauri://localhost/__ipc__/trace_obs?id=1", "http://tauri.localhost", false},
			{"darwin", false, true, "tauri://localhost/__ipc__/trace_obs?id=1", "tauri://localhost", true},
		} {
			target := acl.TargetMacOS
			if tc.goos == "windows" {
				target = acl.TargetWindows
			}
			a, err := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, target)
			if err != nil {
				t.Fatal(err)
			}
			a.AllowCommand("trace_obs", acl.LocalContext())
			rawPol := &ipc.IPCPolicy{
				Rules: []ipc.CapabilityRule{{
					ID:              "default",
					Windows:         []string{"*"},
					Local:           true,
					AllowedCommands: []string{"plugin:event|listen"},
				}},
				AllowLocalAppCommands: true,
			}
			router := ipc.NewRouter()
			router.SetPolicy(rawPol)
			called := false
			router.Bind("trace_obs", func(context.Context, json.RawMessage) (any, error) {
				called = true
				return "ok", nil
			})
			c := &tauri.Context{Authority: a}
			app := Application{UseTauriOrigin: true, GOOS: tc.goos, WindowHTTPS: map[string]bool{"main": tc.https}}
			if _, err := ConnectIPC(IPCOptions{Policy: rawPol})(nil, c, app); err != nil {
				t.Fatal(err)
			}
			b := NewBindings(BindingOptions{
				Router: func(ctx context.Context, raw []byte) (string, error) {
					return ipc.FormatResolveJSContext(ctx, router.HandleRaw(ctx, raw))
				},
			})
			if _, err := b.Connect(nil, c, app); err != nil {
				t.Fatal(err)
			}
			docs := port.NewDocuments("main")
			senderURL := TauriOrigin(tc.goos, tc.https) + "/index.html"
			docVal := announceForTest(t, docs, rt.CommittedSender{URL: senderURL, Label: "main", MainFrame: true, IsCurrent: func() bool { return true }})
			v := &httpsPolicyView{boundView: &boundView{policyView: &policyView{label: "main", window: "main"}}, https: tc.https}
			p := port.Protocol{Policy: c.DocumentPolicy, Authority: a, InvokeKey: key, Apple: tc.apple, Documents: func(port.ProtocolView) *port.Documents { return docs }, Lookup: func(string) port.ProtocolView { return v }}
			handler := b.Scheme(p, func(_ string, _ http.Request[[]byte], reply func(http.Response[[]byte])) { reply(failure(499)) })
			hdrs := map[string]string{"Tauri-Invoke-Key": key, port.DocumentHeader: docVal}
			if !tc.absent {
				hdrs["Origin"] = tc.origin
			}
			if st := call(t, handler, "POST", tc.reqURI, hdrs, []byte(`{}`)); st != 200 || !called {
				t.Errorf("%s: status=%d called=%v, want 200 true", tc.goos, st, called)
			}
			// Foreign origin must still be rejected by both runtime guard and router policy.
			called = false
			hdrs["Origin"] = "https://evil.example"
			if st := call(t, handler, "POST", tc.reqURI, hdrs, []byte(`{}`)); st != 403 || called {
				t.Errorf("%s foreign origin: status=%d called=%v, want 403 false", tc.goos, st, called)
			}
		}
	})
}
