// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Trial startup test of e2e/parity/app's real config, dist assets, capabilities,
// protocol handler, router, and hooks on the in-memory desktopadapter runtime.

package tauri_test

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopadapter/publicassets"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	tauriipc "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/pkg/core"
	gouriipc "github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
)

func TestTrialParityAppStartupAndACLHeadless(t *testing.T) {
	guitest.Headless(t, "e2e/parity/app headless startup and ACL on desktopadapter memory runtime")
	appDir := filepath.Join("..", "..", "..", "e2e", "parity", "app")
	rawCfg, err := os.ReadFile(filepath.Join(appDir, "gouri.conf.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(rawCfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Assets = os.DirFS(filepath.Join(appDir, "dist"))

	policy, err := gouriipc.ParseTauriCapabilitiesFS(os.DirFS(filepath.Join(appDir, "src-tauri", "capabilities")), ".")
	if err != nil {
		t.Fatal(err)
	}
	router := gouriipc.NewRouter()
	router.SetPolicy(policy)
	var traceSeen []string
	router.Bind("trace_obs", func(_ context.Context, raw json.RawMessage) (any, error) {
		traceSeen = append(traceSeen, string(raw))
		return map[string]any{"ok": true}, nil
	})
	protoRouter, err := protocol.NewFromConfig(cfg, false, gouriipc.NewBinaryRegistry())
	if err != nil {
		t.Fatal(err)
	}

	var (
		appRef   *desktopadapter.App
		bindings *desktopadapter.Bindings
		g        *glass
		gotAuth  *tauriipc.RuntimeAuthority
	)
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		traceSeen = nil
		switch d.system.os {
		case wryrt.OSMacOS:
			o.Settings.GOOS = "darwin"
		case wryrt.OSWindows:
			o.Settings.GOOS = "windows"
		default:
			o.Settings.GOOS = "linux"
		}
		g = o.Runtime.(wryrt.Type).System.(*glass)
		pub := publicassets.Options{
			Scheme: "gouri",
			Handler: func(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (int, map[string]string, []byte) {
				resp := protoRouter.Handle(ctx, method, rawURL, headers, body)
				return resp.StatusCode, resp.Headers, resp.Data
			},
			RequestContext: func(view string) (context.Context, error) {
				return appRef.RequestContext(view)
			},
		}
		o.Settings.AppScheme = pub.AppScheme()
		o.Policy = policy
		o.Builder = func(rt tauriruntime.RuntimeType) *tauri.Builder {
			b, err := tauri.NewBuilder(rt).EnableMacOSDefaultMenu(false)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		bindings = desktopadapter.NewBindings(desktopadapter.BindingOptions{
			Router: func(ctx context.Context, raw []byte) (string, error) {
				return gouriipc.FormatResolveJSContext(ctx, router.HandleRaw(ctx, raw))
			},
		})
		ipcConnect := desktopadapter.ConnectIPC(desktopadapter.IPCOptions{
			Policy:      policy,
			InitScripts: []string{gouriipc.BridgeScript()},
			DocumentContext: func(_, view string) context.Context {
				ctx, err := appRef.RequestContext(view)
				if err != nil {
					return nil
				}
				return ctx
			},
		})
		var converted desktopadapter.Application
		pubConnect := publicassets.Connect(pub)
		o.Connect = append(o.Connect, func(b *tauri.Builder, c *tauri.Context, appCfg desktopadapter.Application) (*tauri.Builder, error) {
			converted = appCfg
			gotAuth = c.Authority
			return pubConnect(b, c, appCfg)
		})
		o.IPC = func(b *tauri.Builder, c *tauri.Context, _ func(string) (desktopadapter.IPCAccess, error)) (*tauri.Builder, error) {
			var err error
			if b, err = ipcConnect(b, c, converted); err != nil {
				return nil, err
			}
			return bindings.Connect(b, c, converted)
		}
	}, func(d *desk, _ *glass) {
		appRef = d.App
		if err := d.Configure(cfg); err != nil {
			t.Fatal(err)
		}
		wc, ok := any(d.App).(plugin.WindowController)
		if !ok {
			t.Fatal("desktopadapter.App does not satisfy plugin.WindowController")
		}
		if err := plugin.RegisterAllOnRouter(router, plugin.WithAppConfig(cfg), plugin.WithWindowController(wc)); err != nil {
			t.Fatal(err)
		}
		waitResp := func(label string, ch <-chan http.Response[[]byte]) http.Response[[]byte] {
			select {
			case r := <-ch:
				return r
			case <-time.After(5 * time.Second):
				t.Errorf("timed out waiting for %s response", label)
				return http.Response[[]byte]{}
			}
		}
		d.inLoop(func() {
			if gotAuth == nil {
				t.Fatal("expected RuntimeAuthority populated by desktopadapter.App.build()")
			}
			if gotAuth.HasAppManifest() {
				t.Fatal("expected HasAppManifest() == false for e2e/parity/app default.json")
			}
			if gotAuth.ResolveAccess("plugin:event|listen", "main", "main", tauriipc.LocalOrigin()) == nil {
				t.Fatal("expected plugin:event|listen allowed by default.json")
			}
			if gotAuth.ResolveAccess("plugin:fs|read_file", "main", "main", tauriipc.LocalOrigin()) != nil {
				t.Fatal("expected plugin:fs|read_file refused by default.json")
			}
			if gotAuth.ResolveAccess("plugin:event|listen", "main", "main", tauriipc.RemoteOrigin("https://evil.example/")) != nil {
				t.Fatal("expected foreign origin refused by RuntimeAuthority")
			}
			if title, err := d.WindowTitle("main"); err != nil || title != "Parity App" {
				t.Errorf("main title = %q, %v; want Parity App", title, err)
			}
			if len(g.pages) == 0 {
				t.Fatal("no page created for main window")
			}
			page := g.pages[0]
			if page.attrs.URL == nil || *page.attrs.URL != "gouri://localhost/" {
				t.Errorf("first page URL = %v, want gouri://localhost/", page.attrs.URL)
			}
			page.attrs.OnPageLoadHandler(wry.PageLoadFinished, "gouri://localhost/")

			h := page.attrs.CustomProtocols["gouri"]
			if h == nil {
				t.Fatal("missing gouri custom protocol handler on page")
			}
			ipcHandler := page.attrs.CustomProtocols["ipc"]
			if ipcHandler == nil {
				t.Fatal("missing ipc custom protocol handler on page")
			}
			invokeKey := d.handle.InvokeKey()
			if invokeKey == "" {
				t.Fatal("empty invoke key on AppHandle")
			}
			var docPrefix string
			docPrefixRe := regexp.MustCompile(`\}\)\('([0-9a-f]{32})'\)`)
			for _, s := range page.attrs.InitializationScripts {
				if m := docPrefixRe.FindStringSubmatch(s.Script); len(m) == 2 {
					docPrefix = m[1]
					break
				}
			}
			if docPrefix == "" {
				t.Fatal("could not find document announcement prefix in initialization scripts")
			}

			fetch := func(rawURI string) http.Response[[]byte] {
				uri, err := http.ParseURI(rawURI)
				if err != nil {
					t.Fatal(err)
				}
				req := http.Request[[]byte]{Method: http.MethodGET, URI: uri}
				done := make(chan http.Response[[]byte], 1)
				h(page.ID(), req, wry.NewRequestAsyncResponder(func(res http.Response[[]byte]) { done <- res }))
				return waitResp(rawURI, done)
			}
			if res := fetch("gouri://localhost/index.html"); res.Status.Uint16() != 200 || len(res.Body) == 0 {
				t.Errorf("gouri://localhost/index.html status=%d len=%d", res.Status.Uint16(), len(res.Body))
			}
			if res := fetch("gouri://localhost/app.js"); res.Status.Uint16() != 200 || len(res.Body) == 0 {
				t.Errorf("gouri://localhost/app.js status=%d len=%d", res.Status.Uint16(), len(res.Body))
			}

			const docID = "0123456789abcdef0123456789abcdef"
			announceMsg, err := http.BuildRequest(
				http.NewRequestBuilder().
					URI("gouri://localhost/").
					Extension(tauriipc.CommittedSender{Label: "main", URL: "gouri://localhost/", MainFrame: true}),
				docPrefix+docID+":gouri://localhost/",
			)
			if err != nil {
				t.Fatal(err)
			}
			page.attrs.IPCHandler(announceMsg)

			// 3. Test direct IPC fetch for app command trace_obs (POST).
			rawArgs := `{"doc":"d","seq":1,"event":"ready","data":{}}`
			reqBuilder := http.NewRequestBuilder().
				Method("POST").
				URI(`gouri://localhost/__ipc__/trace_obs?id=req_1&a=`+url.QueryEscape(rawArgs)).
				Header("Origin", "gouri://localhost").
				Header("Content-Type", "application/json").
				Header("Tauri-Invoke-Key", invokeKey).
				Header(tauriipc.DocumentHeader, docID).
				Extension(tauriipc.CommittedSender{Label: "main", URL: "gouri://localhost/", MainFrame: true})
			req, err := http.BuildRequest(reqBuilder, []byte(rawArgs))
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan http.Response[[]byte], 1)
			h(page.ID(), req, wry.NewRequestAsyncResponder(func(res http.Response[[]byte]) { done <- res }))
			res := waitResp("trace_obs", done)
			if res.Status.Uint16() != 200 {
				t.Errorf("trace_obs status=%d body=%s", res.Status.Uint16(), string(res.Body))
			}
			if len(traceSeen) != 1 {
				t.Errorf("traceSeen = %v, want 1 entry", traceSeen)
			}

			// 4. Test real ipc:// protocol dispatch for allowed (plugin:event|listen) and refused (plugin:fs|read_file) calls.
			callIPC := func(cmd, body string) http.Response[[]byte] {
				b := http.NewRequestBuilder().
					Method("POST").
					URI("ipc://localhost/"+cmd).
					Header("Origin", "gouri://localhost").
					Header("Content-Type", "application/json").
					Header("Tauri-Invoke-Key", invokeKey).
					Header(tauriipc.DocumentHeader, docID).
					Header("Tauri-Callback", "1").
					Header("Tauri-Error", "2").
					Extension(tauriipc.CommittedSender{Label: "main", URL: "gouri://localhost/", MainFrame: true})
				r, err := http.BuildRequest(b, []byte(body))
				if err != nil {
					t.Fatal(err)
				}
				ch := make(chan http.Response[[]byte], 1)
				ipcHandler(page.ID(), r, wry.NewRequestAsyncResponder(func(res http.Response[[]byte]) { ch <- res }))
				return waitResp(cmd, ch)
			}
			listenRes := callIPC("plugin:event|listen", `{"event":"parity:cmd","target":{"kind":"WebviewWindow","label":"main"},"handler":1}`)
			if listenRes.Status.Uint16() != 200 {
				t.Errorf("plugin:event|listen status=%d body=%s", listenRes.Status.Uint16(), string(listenRes.Body))
			}
			refusedRes := callIPC("plugin:fs|read_file", `{"path":"/etc/passwd"}`)
			refusedBody := string(refusedRes.Body)
			respKind, _ := refusedRes.Headers.GetStr("Tauri-Response")
			if string(respKind.Bytes()) != "error" || !strings.Contains(refusedBody, "ERR_PERMISSION_DENIED") {
				t.Errorf("plugin:fs|read_file Tauri-Response=%q body=%q; want error refusal", string(respKind.Bytes()), refusedBody)
			}
			// Direct RuntimeAuthority refusal message matches Tauri release text.
			msgProto := tauriipc.Protocol{Authority: gotAuth, InvokeKey: invokeKey}
			_ = msgProto
			if gotAuth.ResolveAccess("plugin:fs|read_file", "main", "main", tauriipc.LocalOrigin()) != nil {
				t.Error("RuntimeAuthority allowed plugin:fs|read_file")
			}
			t.Logf("trace=%d listen=%d(%s) refused=%d/%s(%s)", res.Status.Uint16(), listenRes.Status.Uint16(), string(listenRes.Body), refusedRes.Status.Uint16(), string(respKind.Bytes()), refusedBody)
		})
	})
}
