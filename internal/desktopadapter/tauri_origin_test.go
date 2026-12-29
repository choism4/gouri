package desktopadapter

import (
	"context"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestConvertConfigTauriOriginURLs(t *testing.T) {
	t.Run("default false keeps gouri://localhost/", func(t *testing.T) {
		cfg := core.Config{
			ProductName: "Legacy",
			Identifier:  "com.example.legacy",
			App:         core.AppConfig{Windows: []core.WindowOptions{{Label: "main"}}},
		}
		app, err := ConvertConfig(cfg, Settings{GOOS: "darwin"})
		if err != nil {
			t.Fatal(err)
		}
		if app.UseTauriOrigin {
			t.Fatal("expected UseTauriOrigin=false")
		}
		got := app.Config.App.Windows[0].URL
		if got.Kind != tauriutils.WebviewUrlCustomProtocol || got.Value != "gouri://localhost/" {
			t.Fatalf("got %+v, want gouri://localhost/", got)
		}
	})

	for _, tc := range []struct {
		name      string
		goos      string
		https     bool
		own       string
		devURL    string
		devMode   bool
		wantKind  tauriutils.WebviewUrlKind
		wantValue string
	}{
		{"darwin default app url", "darwin", false, "", "", false, tauriutils.WebviewUrlApp, "index.html"},
		{"linux default app url", "linux", false, "", "", false, tauriutils.WebviewUrlApp, "index.html"},
		{"windows http default app url", "windows", false, "", "", false, tauriutils.WebviewUrlApp, "index.html"},
		{"windows https default app url", "windows", true, "", "", false, tauriutils.WebviewUrlApp, "index.html"},
		{"linux explicit index", "linux", false, "index.html", "", false, tauriutils.WebviewUrlApp, "index.html"},
		{"darwin explicit index", "darwin", false, "index.html", "", false, tauriutils.WebviewUrlApp, "index.html"},
		{"windows https explicit index", "windows", true, "index.html", "", false, tauriutils.WebviewUrlApp, "index.html"},
		{"dev explicit index keeps base", "darwin", false, "index.html", "http://localhost:5173/site/?dev=1", true, tauriutils.WebviewUrlExternal, "http://localhost:5173/site/?dev=1"},
		{"explicit root path", "linux", false, "/index.html", "", false, tauriutils.WebviewUrlCustomProtocol, "tauri://localhost/index.html"},
		{"index with arguments", "linux", false, "index.html?args=a#page", "", false, tauriutils.WebviewUrlCustomProtocol, "tauri://localhost/index.html?args=a#page"},
		{"absolute index", "darwin", false, "https://example.org/index.html", "", false, tauriutils.WebviewUrlExternal, "https://example.org/index.html"},
		{"darwin relative", "darwin", false, "settings.html", "", false, tauriutils.WebviewUrlCustomProtocol, "tauri://localhost/settings.html"},
		{"linux relative query hash", "linux", false, "/hub?a=1#b", "", false, tauriutils.WebviewUrlCustomProtocol, "tauri://localhost/hub?a=1#b"},
		{"windows http relative", "windows", false, "settings.html", "", false, tauriutils.WebviewUrlExternal, "http://tauri.localhost/settings.html"},
		{"windows https relative", "windows", true, "settings.html", "", false, tauriutils.WebviewUrlExternal, "https://tauri.localhost/settings.html"},
		{"android https relative", "android", true, "/page", "", false, tauriutils.WebviewUrlExternal, "https://tauri.localhost/page"},
		{"absolute external", "darwin", false, "https://example.org/app", "", false, tauriutils.WebviewUrlExternal, "https://example.org/app"},
		{"dev server unchanged", "darwin", false, "", "http://localhost:5173", true, tauriutils.WebviewUrlExternal, "http://localhost:5173/"},
		{"windows dev server unchanged", "windows", true, "", "http://localhost:5173", true, tauriutils.WebviewUrlExternal, "http://localhost:5173/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := core.Config{
				ProductName: "OriginApp",
				Identifier:  "com.example.origin",
				Build:       core.BuildConfig{DevURL: tc.devURL},
				App: core.AppConfig{
					UseTauriOrigin: true,
					Windows:        []core.WindowOptions{{Label: "main", URL: tc.own, UseHTTPSScheme: tc.https}},
				},
			}
			app, err := ConvertConfig(cfg, Settings{GOOS: tc.goos, DevMode: tc.devMode})
			if err != nil {
				t.Fatal(err)
			}
			if !app.UseTauriOrigin {
				t.Fatal("expected UseTauriOrigin=true")
			}
			if app.WindowHTTPS["main"] != tc.https {
				t.Fatalf("WindowHTTPS[main]=%v, want %v", app.WindowHTTPS["main"], tc.https)
			}
			w := app.Config.App.Windows[0]
			if w.UseHTTPSScheme != tc.https {
				t.Fatalf("WindowConfig.UseHTTPSScheme=%v, want %v", w.UseHTTPSScheme, tc.https)
			}
			if w.URL.Kind != tc.wantKind || w.URL.Value != tc.wantValue {
				t.Fatalf("URL = %+v, want kind=%v value=%q", w.URL, tc.wantKind, tc.wantValue)
			}
		})
	}
}

func TestTauriOriginKeyScript(t *testing.T) {
	const stub = "const processIpcMessage = () => {};"
	for _, tc := range []struct {
		name  string
		tauri bool
		goos  string
		https bool
		want  string
	}{
		{"legacy darwin", false, "darwin", false, `"gouri://localhost"`},
		{"legacy windows", false, "windows", true, `"gouri://localhost"`},
		{"tauri darwin", true, "darwin", false, `"tauri://localhost"`},
		{"tauri linux", true, "linux", true, `"tauri://localhost"`},
		{"tauri windows http", true, "windows", false, `"http://tauri.localhost"`},
		{"tauri windows https", true, "windows", true, `"https://tauri.localhost"`},
		{"tauri android https", true, "android", true, `"https://tauri.localhost"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := NewBindings(BindingOptions{})
			b.useTauriOrigin = tc.tauri
			b.goos = tc.goos
			if b.UseTauriOrigin() != tc.tauri {
				t.Fatalf("UseTauriOrigin()=%v, want %v", b.UseTauriOrigin(), tc.tauri)
			}
			js, err := b.KeyScript(stub, tc.https)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(js, "const gouriBase = "+tc.want) {
				t.Fatalf("KeyScript did not set gouriBase to %s:\n%s", tc.want, js)
			}
		})
	}
}

func TestTauriOriginSenderTable(t *testing.T) {
	type originCase struct {
		name     string
		document string
		want     bool
	}
	commonRejected := []originCase{
		// Dual-origin union refused
		{"gouri unix", "gouri://localhost/index.html", false},
		{"gouri http", "http://gouri.localhost/index.html", false},
		{"gouri https", "https://gouri.localhost/index.html", false},
		// Uppercase refused
		{"upper scheme tauri", "TAURI://localhost/index.html", false},
		{"upper scheme http", "HTTP://tauri.localhost/index.html", false},
		{"upper host tauri.localhost", "http://TAURI.LOCALHOST/index.html", false},
		{"mixed host localhost", "tauri://Localhost/index.html", false},
		// Ports refused (default and non-default)
		{"tauri port 1234", "tauri://localhost:1234/index.html", false},
		{"http port 8080", "http://tauri.localhost:8080/index.html", false},
		{"http default port 80", "http://tauri.localhost:80/index.html", false},
		{"https default port 443", "https://tauri.localhost:443/index.html", false},
		// Trailing dot refused
		{"trailing dot tauri", "tauri://localhost./index.html", false},
		{"trailing dot http", "http://tauri.localhost./index.html", false},
		{"trailing dot https", "https://tauri.localhost./index.html", false},
		// User info refused
		{"userinfo tauri", "tauri://user@localhost/index.html", false},
		{"userinfo http", "http://user@tauri.localhost/index.html", false},
		{"userinfo pass http", "http://a:b@tauri.localhost/index.html", false},
		// Similar hosts / subdomains / suffix lookalikes refused
		{"subdomain evil", "http://evil.tauri.localhost/index.html", false},
		{"suffix evil", "http://tauri.localhost.evil.com/index.html", false},
		{"similar prefix", "http://not-tauri.localhost/index.html", false},
		{"tauri suffix evil", "tauri://localhost.evil.com/index.html", false},
		// Opaque origins refused (including about:blank)
		{"about blank", "about:blank", false},
		{"about srcdoc", "about:srcdoc", false},
		{"data url", "data:text/html,hi", false},
		{"blob url", "blob:http://tauri.localhost/1", false},
		{"null", "null", false},
		// Custom scheme does not gain tauri IPC access
		{"custom unix", "custom://localhost/index.html", false},
		{"custom win", "http://custom.localhost/index.html", false},
	}

	envs := []struct {
		name     string
		goos     string
		https    bool
		devURL   string
		accepted []string
		rejected []string
	}{
		{
			name:     "darwin",
			goos:     "darwin",
			accepted: []string{"tauri://localhost/index.html"},
			rejected: []string{"http://tauri.localhost/index.html", "https://tauri.localhost/index.html"},
		},
		{
			name:     "linux",
			goos:     "linux",
			accepted: []string{"tauri://localhost/index.html"},
			rejected: []string{"http://tauri.localhost/index.html", "https://tauri.localhost/index.html"},
		},
		{
			name:     "windows_http",
			goos:     "windows",
			https:    false,
			accepted: []string{"http://tauri.localhost/index.html"},
			rejected: []string{"tauri://localhost/index.html", "https://tauri.localhost/index.html"},
		},
		{
			name:     "windows_https",
			goos:     "windows",
			https:    true,
			accepted: []string{"https://tauri.localhost/index.html"},
			rejected: []string{"tauri://localhost/index.html", "http://tauri.localhost/index.html"},
		},
		{
			name:     "darwin_with_dev",
			goos:     "darwin",
			devURL:   "http://localhost:5173",
			accepted: []string{"tauri://localhost/index.html", "http://localhost:5173/page"},
			rejected: []string{"http://localhost:9999/page", "http://tauri.localhost/index.html"},
		},
	}

	for _, env := range envs {
		t.Run(env.name, func(t *testing.T) {
			a, err := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
			if err != nil {
				t.Fatal(err)
			}
			c := &tauri.Context{Authority: a}
			app := Application{
				UseTauriOrigin: true,
				GOOS:           env.goos,
				DevURL:         env.devURL,
				WindowHTTPS:    map[string]bool{"main": env.https},
			}
			if _, err := ConnectIPC(IPCOptions{Policy: allowPolicy("read")})(nil, c, app); err != nil {
				t.Fatal(err)
			}
			var cases []originCase
			for _, u := range env.accepted {
				cases = append(cases, originCase{"accept " + u, u, true})
			}
			for _, u := range env.rejected {
				cases = append(cases, originCase{"reject " + u, u, false})
			}
			cases = append(cases, commonRejected...)
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					_, _, err := c.DocumentPolicy.Authorize("main", "main", tc.document, "read")
					if got := (err == nil); got != tc.want {
						t.Errorf("Authorize(%q) allowed=%v, want %v (err=%v)", tc.document, got, tc.want, err)
					}
				})
			}
		})
	}

	// Verify false mode refuses tauri:// origins (no dual-origin union).
	t.Run("legacy_mode_refuses_tauri_origin", func(t *testing.T) {
		a, err := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
		if err != nil {
			t.Fatal(err)
		}
		c := &tauri.Context{Authority: a}
		if _, err := ConnectIPC(IPCOptions{Policy: allowPolicy("read")})(nil, c, Application{UseTauriOrigin: false, GOOS: "darwin"}); err != nil {
			t.Fatal(err)
		}
		for _, doc := range []string{"tauri://localhost/index.html", "http://tauri.localhost/index.html", "https://tauri.localhost/index.html"} {
			if _, _, err := c.DocumentPolicy.Authorize("main", "main", doc, "read"); err == nil {
				t.Errorf("legacy mode unexpectedly allowed %q", doc)
			}
		}
		if _, _, err := c.DocumentPolicy.Authorize("main", "main", "gouri://localhost/index.html", "read"); err != nil {
			t.Errorf("legacy mode unexpectedly refused gouri://localhost: %v", err)
		}
	})
}

func TestTauriOriginSchemeIsolationAndCORS(t *testing.T) {
	a, err := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	a.AllowCommand("echo", acl.LocalContext())
	c := &tauri.Context{Authority: a}
	app := Application{UseTauriOrigin: true, GOOS: "darwin"}
	if _, err := ConnectIPC(IPCOptions{Policy: allowPolicy("echo")})(nil, c, app); err != nil {
		t.Fatal(err)
	}
	b := NewBindings(BindingOptions{})
	if _, err := b.Connect(nil, c, app); err != nil {
		t.Fatal(err)
	}
	v := &policyView{label: "main", window: "main"}
	p := port.Protocol{Policy: c.DocumentPolicy, Authority: a, InvokeKey: "k", Lookup: func(string) port.ProtocolView { return v }}

	nextCalls := 0
	next := func(_ string, _ http.Request[[]byte], reply func(http.Response[[]byte])) {
		nextCalls++
		reply(failure(404))
	}
	handler := b.Scheme(p, next)

	// Cross-scheme gouri:// IPC and response URLs must NOT be intercepted.
	for _, uri := range []string{
		"gouri://__ipc__/echo",
		"gouri://__ipc_res__/tok",
		"gouri://localhost/__ipc__/echo",
		"http://gouri.localhost/__ipc__/echo",
		"https://gouri.localhost/__ipc_res__/tok",
		"http://tauri.localhost/__ipc__/echo",
		"tauri://localhost:1234/__ipc__/echo",
		"tauri://user@localhost/__ipc__/echo",
	} {
		req, err := http.BuildRequest(http.NewRequestBuilder().Method("OPTIONS").URI(uri), []byte(nil))
		if err != nil {
			t.Fatal(err)
		}
		before := nextCalls
		var status uint16
		handler("main", req, func(res http.Response[[]byte]) { status = res.Status.Uint16() })
		if nextCalls != before+1 || status != 404 {
			t.Errorf("%q was intercepted instead of passing through (next=%d status=%d)", uri, nextCalls-before, status)
		}
	}

	// OPTIONS on tauri://localhost/__ipc__/echo emits the single window origin, never "*".
	req, err := http.BuildRequest(http.NewRequestBuilder().Method("OPTIONS").URI("tauri://localhost/__ipc__/echo"), []byte(nil))
	if err != nil {
		t.Fatal(err)
	}
	var gotOrigin string
	var gotStatus uint16
	handler("main", req, func(res http.Response[[]byte]) {
		gotStatus = res.Status.Uint16()
		if val, ok := res.Headers.GetStr("Access-Control-Allow-Origin"); ok {
			gotOrigin = string(val.Bytes())
		}
	})
	if gotStatus != 204 && gotStatus != 200 {
		t.Fatalf("OPTIONS status=%d", gotStatus)
	}
	if gotOrigin != "tauri://localhost" {
		t.Fatalf("Access-Control-Allow-Origin=%q, want %q (never *)", gotOrigin, "tauri://localhost")
	}

	// Response queue accepts only the window's strict OS Tauri origin.
	if !b.responses.canUseResponseScheme("tauri://localhost", false) {
		t.Fatal("expected tauri://localhost accepted on darwin")
	}
	for _, bad := range []string{"gouri://localhost", "http://tauri.localhost", "TAURI://localhost", "tauri://localhost.", "tauri://user@localhost", "tauri://localhost:1234", "about:blank"} {
		if b.responses.canUseResponseScheme(bad, false) {
			t.Errorf("canUseResponseScheme(%q, false) unexpectedly returned true", bad)
		}
	}
	b.responses.goos = "windows"
	if !b.responses.canUseResponseScheme("http://tauri.localhost", false) {
		t.Fatal("expected http://tauri.localhost accepted on windows http window")
	}
	if b.responses.canUseResponseScheme("https://tauri.localhost", false) {
		t.Fatal("expected https://tauri.localhost refused on windows http window")
	}
	if !b.responses.canUseResponseScheme("https://tauri.localhost", true) {
		t.Fatal("expected https://tauri.localhost accepted on windows https window")
	}
	if b.responses.canUseResponseScheme("http://tauri.localhost", true) {
		t.Fatal("expected http://tauri.localhost refused on windows https window")
	}
	if b.responses.canUseResponseScheme("tauri://localhost", false) || b.responses.canUseResponseScheme("tauri://localhost", true) || b.responses.canUseResponseScheme("gouri://localhost", false) {
		t.Fatal("expected tauri://localhost and gouri://localhost refused on windows")
	}

	// Windows and Android accept tauri://localhost (after wry.RevertURIWorkAround)
	// and their configured HTTP/HTTPS scheme, and never intercept the other
	// HTTP/HTTPS scheme or any other host/scheme.
	for _, tc := range []struct {
		name   string
		goos   string
		https  bool
		accept []string
		reject []string
	}{
		{
			name:   "windows_http",
			goos:   "windows",
			https:  false,
			accept: []string{"http://tauri.localhost/__ipc__/echo", "tauri://localhost/__ipc__/echo", "tauri://localhost/__ipc_res__/tok"},
			reject: []string{
				"tauri://other/__ipc__/echo",
				"http://tauri.localhost.example/__ipc__/echo",
				"tauri://localhost:1234/__ipc__/echo",
				"tauri://user@localhost/__ipc__/echo",
				"other://localhost/__ipc__/echo",
				"https://tauri.localhost/__ipc__/echo",
				"https://tauri.localhost/__ipc_res__/tok",
				"gouri://localhost/__ipc__/echo",
				"http://gouri.localhost/__ipc__/echo",
			},
		},
		{
			name:   "windows_https",
			goos:   "windows",
			https:  true,
			accept: []string{"https://tauri.localhost/__ipc__/echo", "tauri://localhost/__ipc__/echo", "tauri://localhost/__ipc_res__/tok"},
			reject: []string{
				"tauri://other/__ipc__/echo",
				"https://tauri.localhost.example/__ipc__/echo",
				"http://tauri.localhost/__ipc__/echo",
				"http://tauri.localhost/__ipc_res__/tok",
			},
		},
		{
			name:   "android_https",
			goos:   "android",
			https:  true,
			accept: []string{"https://tauri.localhost/__ipc__/echo", "tauri://localhost/__ipc__/echo"},
			reject: []string{
				"tauri://other/__ipc__/echo",
				"http://tauri.localhost/__ipc__/echo",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wv := &httpsPolicyView{boundView: &boundView{policyView: &policyView{label: "main", window: "main"}}, https: tc.https}
			wb := NewBindings(BindingOptions{})
			wb.useTauriOrigin = true
			wb.goos = tc.goos
			wp := port.Protocol{Policy: c.DocumentPolicy, Authority: a, InvokeKey: "k", Lookup: func(string) port.ProtocolView { return wv }}
			wnext := 0
			wh := wb.Scheme(wp, func(_ string, _ http.Request[[]byte], reply func(http.Response[[]byte])) {
				wnext++
				reply(failure(404))
			})
			for _, uri := range tc.reject {
				wreq, err := http.BuildRequest(http.NewRequestBuilder().Method("OPTIONS").URI(uri), []byte(nil))
				if err != nil {
					t.Fatal(err)
				}
				before := wnext
				var st uint16
				wh("main", wreq, func(res http.Response[[]byte]) { st = res.Status.Uint16() })
				if wnext != before+1 || st != 404 {
					t.Errorf("%s: %q was intercepted instead of passing through (next=%d status=%d)", tc.name, uri, wnext-before, st)
				}
			}
			for _, accept := range tc.accept {
				wreq, err := http.BuildRequest(http.NewRequestBuilder().Method("OPTIONS").URI(accept), []byte(nil))
				if err != nil {
					t.Fatal(err)
				}
				var st uint16
				var acao string
				wh("main", wreq, func(res http.Response[[]byte]) {
					st = res.Status.Uint16()
					if val, ok := res.Headers.GetStr("Access-Control-Allow-Origin"); ok {
						acao = string(val.Bytes())
					}
				})
				wantOrigin := TauriOrigin(tc.goos, tc.https)
				if st != 204 && st != 200 || acao != wantOrigin {
					t.Errorf("%s: OPTIONS %q -> status=%d ACAO=%q, want 200/204 and %q", tc.name, accept, st, acao, wantOrigin)
				}
			}
		})
	}

	// Live WindowHTTPS callback takes precedence over stale static snapshot on reused labels.
	t.Run("live_window_https_overrides_stale_snapshot", func(t *testing.T) {
		c2 := &tauri.Context{Authority: a}
		app2 := Application{
			UseTauriOrigin: true,
			GOOS:           "windows",
			WindowHTTPS:    map[string]bool{"reused": true},
		}
		live := false
		if _, err := ConnectIPC(IPCOptions{
			Policy:      allowPolicy("echo"),
			WindowHTTPS: func(string) bool { return live },
		})(nil, c2, app2); err != nil {
			t.Fatal(err)
		}
		if _, _, err := c2.DocumentPolicy.Authorize("reused", "reused", "http://tauri.localhost/index.html", "echo"); err != nil {
			t.Fatalf("expected live=false to allow http://tauri.localhost, got %v", err)
		}
		if _, _, err := c2.DocumentPolicy.Authorize("reused", "reused", "https://tauri.localhost/index.html", "echo"); err == nil {
			t.Fatal("expected live=false to refuse https://tauri.localhost even with stale snapshot true")
		}
		live = true
		if _, _, err := c2.DocumentPolicy.Authorize("reused", "reused", "https://tauri.localhost/index.html", "echo"); err != nil {
			t.Fatalf("expected live=true to allow https://tauri.localhost, got %v", err)
		}
		if _, _, err := c2.DocumentPolicy.Authorize("reused", "reused", "http://tauri.localhost/index.html", "echo"); err == nil {
			t.Fatal("expected live=true to refuse http://tauri.localhost")
		}
	})

	// Uppercase IPv6 hex is rejected by parseStrictOrigin.
	if _, err := parseStrictOrigin("http://[2001:DB8::1]:5173"); err == nil {
		t.Fatal("expected parseStrictOrigin to reject uppercase IPv6 host")
	}
	_ = context.Background()
	_ = rt.CommittedSender{}
}

// Verifies Bindings.Scheme rejects non-strict HTTP Origin headers in useTauriOrigin mode
// even though internal/port/tauri/ipc/protocol.go uses url.Parse when the switch is off.
func TestTauriOriginSchemeRejectsNonStrictOriginHeader(t *testing.T) {
	a, err := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	a.AllowCommand("echo", acl.LocalContext())
	c := &tauri.Context{Authority: a}
	app := Application{UseTauriOrigin: true, GOOS: "darwin"}
	if _, err := ConnectIPC(IPCOptions{Policy: allowPolicy("echo")})(nil, c, app); err != nil {
		t.Fatal(err)
	}
	b := NewBindings(BindingOptions{})
	if _, err := b.Connect(nil, c, app); err != nil {
		t.Fatal(err)
	}
	const key = "strict-key"
	docs := port.NewDocuments("main")
	sender := rt.CommittedSender{URL: "tauri://localhost/index.html", Label: "main", MainFrame: true, IsCurrent: func() bool { return true }}
	docVal := announceForTest(t, docs, sender)
	v := &boundView{policyView: &policyView{label: "main", window: "main"}}
	p := port.Protocol{
		Policy:    c.DocumentPolicy,
		Authority: a,
		InvokeKey: key,
		Documents: func(port.ProtocolView) *port.Documents { return docs },
		Lookup:    func(string) port.ProtocolView { return v },
	}
	handler := b.Scheme(p, func(_ string, _ http.Request[[]byte], reply func(http.Response[[]byte])) { reply(failure(404)) })

	for _, origin := range []string{
		"",
		"TAURI://localhost",
		"tauri://Localhost",
		"tauri://localhost.",
		"tauri://user@localhost",
		"tauri://localhost/page",
		"http://tauri.localhost:80",
		"https://tauri.localhost:443",
	} {
		t.Run(origin, func(t *testing.T) {
			req, err := http.BuildRequest(
				http.NewRequestBuilder().Method("POST").URI("tauri://localhost/__ipc__/echo?id=1").
					Header("Origin", origin).
					Header("Tauri-Invoke-Key", key).
					Header(port.DocumentHeader, docVal),
				[]byte(`{}`),
			)
			if err != nil {
				t.Fatal(err)
			}
			var status uint16
			handler("main", req, func(res http.Response[[]byte]) { status = res.Status.Uint16() })
			if status != 403 {
				t.Errorf("Origin %q: status=%d, want 403", origin, status)
			}
			if v.calls != 0 {
				t.Errorf("Origin %q: command ran unexpectedly (calls=%d)", origin, v.calls)
			}
		})
	}
}

// Covers every route by which a request can reach a command under useTauriOrigin:true
// and confirms a foreign origin is refused on each.
func TestTauriOriginAllEntryPointsRefuseForeignOrigin(t *testing.T) {
	a, err := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	a.AllowCommand("echo", acl.LocalContext())
	c := &tauri.Context{Authority: a}
	app := Application{UseTauriOrigin: true, GOOS: "darwin"}
	if _, err := ConnectIPC(IPCOptions{Policy: allowPolicy("echo")})(nil, c, app); err != nil {
		t.Fatal(err)
	}
	b := NewBindings(BindingOptions{})
	if _, err := b.Connect(nil, c, app); err != nil {
		t.Fatal(err)
	}
	const key = "entry-key"
	const foreign = "https://evil.example"
	docs := port.NewDocuments("main")
	localSender := rt.CommittedSender{URL: "tauri://localhost/index.html", Label: "main", MainFrame: true, IsCurrent: func() bool { return true }}
	foreignSender := rt.CommittedSender{URL: foreign + "/index.html", Label: "main", MainFrame: true, IsCurrent: func() bool { return true }}
	docVal := announceForTest(t, docs, localSender)
	v := &boundView{policyView: &policyView{label: "main", window: "main"}}
	p := port.Protocol{
		Policy:    c.DocumentPolicy,
		Authority: a,
		InvokeKey: key,
		Documents: func(port.ProtocolView) *port.Documents { return docs },
		Lookup:    func(string) port.ProtocolView { return v },
	}
	handler := b.Scheme(p, func(_ string, _ http.Request[[]byte], reply func(http.Response[[]byte])) { reply(failure(404)) })

	t.Run("message", func(t *testing.T) {
		msg, err := http.BuildRequest(http.NewRequestBuilder().URI(foreign).Extension(foreignSender), `["echo",1,2,{},null,"`+key+`"]`)
		if err != nil {
			t.Fatal(err)
		}
		p.MessageHandler()("main", msg)
		if v.calls != 0 {
			t.Fatalf("message route accepted foreign origin (calls=%d)", v.calls)
		}
	})

	t.Run("fetch_by_scheme", func(t *testing.T) {
		req, err := http.BuildRequest(
			http.NewRequestBuilder().Method("POST").URI("tauri://localhost/__ipc__/echo?id=1").
				Header("Origin", foreign).
				Header("Tauri-Invoke-Key", key).
				Header(port.DocumentHeader, docVal),
			[]byte(`{}`),
		)
		if err != nil {
			t.Fatal(err)
		}
		var status uint16
		var ipcStatus string
		handler("main", req, func(res http.Response[[]byte]) {
			status = res.Status.Uint16()
			if val, ok := res.Headers.GetStr("X-Gouri-IPC-Status"); ok {
				ipcStatus = string(val.Bytes())
			}
		})
		if (status != 403 && ipcStatus != "err") || v.calls != 0 {
			t.Fatalf("scheme fetch status=%d ipcStatus=%q calls=%d, want refusal and 0 calls", status, ipcStatus, v.calls)
		}
	})

	t.Run("response_store", func(t *testing.T) {
		d := document{view: v, window: "main", origin: "tauri://localhost", command: "echo", current: func() bool { return true }, ctx: context.Background()}
		tok, ok := b.responses.put(d, ipc.ResponseEntry{OK: true, Data: make([]byte, ipc.LargePayloadThreshold+1)})
		if !ok {
			t.Fatal("failed to store test response")
		}
		req, err := http.BuildRequest(
			http.NewRequestBuilder().Method("GET").URI("tauri://localhost/__ipc_res__/"+tok).
				Header("Origin", foreign).
				Header("Tauri-Invoke-Key", key).
				Header(port.DocumentHeader, docVal),
			[]byte(nil),
		)
		if err != nil {
			t.Fatal(err)
		}
		var status uint16
		handler("main", req, func(res http.Response[[]byte]) { status = res.Status.Uint16() })
		if status != 403 {
			t.Fatalf("response store status=%d, want 403", status)
		}
		if b.responses.lookup(tok) == nil {
			t.Fatal("foreign request consumed stored response")
		}
	})

	t.Run("preflight", func(t *testing.T) {
		req, err := http.BuildRequest(
			http.NewRequestBuilder().Method("OPTIONS").URI("tauri://localhost/__ipc__/echo").
				Header("Origin", foreign),
			[]byte(nil),
		)
		if err != nil {
			t.Fatal(err)
		}
		var acao string
		handler("main", req, func(res http.Response[[]byte]) {
			if val, ok := res.Headers.GetStr("Access-Control-Allow-Origin"); ok {
				acao = string(val.Bytes())
			}
		})
		if acao != "tauri://localhost" {
			t.Fatalf("preflight ACAO=%q, want single window origin %q", acao, "tauri://localhost")
		}
	})

	t.Run("channel", func(t *testing.T) {
		if _, _, err := c.DocumentPolicy.Authorize("main", "main", foreign+"/index.html", port.FetchChannelCommand); err == nil {
			t.Fatal("channel fetch unexpectedly allowed foreign origin")
		}
	})

	t.Run("custom_scheme", func(t *testing.T) {
		if _, _, err := c.DocumentPolicy.Authorize("main", "main", "custom://localhost/index.html", "echo"); err == nil {
			t.Fatal("custom scheme unexpectedly gained tauri command access")
		}
		req, err := http.BuildRequest(http.NewRequestBuilder().Method("OPTIONS").URI("custom://localhost/__ipc__/echo").Header("Origin", "custom://localhost"), []byte(nil))
		if err != nil {
			t.Fatal(err)
		}
		var passed bool
		handler("main", req, func(res http.Response[[]byte]) { passed = res.Status.Uint16() == 404 })
		if !passed {
			t.Fatal("custom scheme IPC path was unexpectedly intercepted by Bindings.Scheme")
		}
	})
}

func announceForTest(t *testing.T, docs *port.Documents, sender rt.CommittedSender) string {
	t.Helper()
	const val = "0123456789abcdef0123456789abcdef"
	if !docs.Announce(sender, docs.Prefix()+val+":"+sender.URL) {
		t.Fatal("announce failed")
	}
	return val
}

type httpsPolicyView struct {
	*boundView
	https bool
}

func (v *httpsPolicyView) UseHTTPSScheme() bool { return v.https }
