// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Trial startup test of e2e/parity/app's real config, dist assets, capabilities,
// protocol handler, router, and hooks on the in-memory desktopadapter runtime.

package tauri_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopadapter/publicassets"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/pkg/core"
	gouriipc "github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
)

func TestTrialParityAppStartupHeadless(t *testing.T) {
	guitest.Headless(t, "e2e/parity/app headless startup on desktopadapter memory runtime")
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
	var traceSeen bool
	router.Bind("trace_obs", func(_ context.Context, raw json.RawMessage) (any, error) {
		traceSeen = true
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
	)
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		traceSeen = false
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
		d.inLoop(func() {
			if title, err := d.WindowTitle("main"); err != nil || title != "Parity App" {
				t.Errorf("main title = %q, %v; want Parity App", title, err)
			}
			// 1. Check gouri://localhost/index.html is served through the custom scheme handler.
			if len(g.pages) == 0 {
				t.Fatal("no page created for main window")
			}
			page := g.pages[0]
			if page.attrs.URL == nil || *page.attrs.URL != "gouri://localhost/" {
				t.Errorf("first page URL = %v, want gouri://localhost/", page.attrs.URL)
			}
			if h := page.attrs.CustomProtocols["gouri"]; h == nil {
				t.Fatal("missing gouri custom protocol handler on page")
			} else {
				uri, err := http.ParseURI("gouri://localhost/index.html")
				if err != nil {
					t.Fatal(err)
				}
				req := http.Request[[]byte]{Method: http.MethodGET, URI: uri}
				done := make(chan http.Response[[]byte], 1)
				h(page.ID(), req, wry.NewRequestAsyncResponder(func(res http.Response[[]byte]) { done <- res }))
				res := <-done
				if res.Status.Uint16() != 200 || len(res.Body) == 0 {
					t.Errorf("gouri://localhost/index.html status=%d len=%d", res.Status.Uint16(), len(res.Body))
				}
				uriJS, err := http.ParseURI("gouri://localhost/app.js")
				if err != nil {
					t.Fatal(err)
				}
				reqJS := http.Request[[]byte]{Method: http.MethodGET, URI: uriJS}
				doneJS := make(chan http.Response[[]byte], 1)
				h(page.ID(), reqJS, wry.NewRequestAsyncResponder(func(res http.Response[[]byte]) { doneJS <- res }))
				resJS := <-doneJS
				if resJS.Status.Uint16() != 200 || len(resJS.Body) == 0 {
					t.Errorf("gouri://localhost/app.js status=%d len=%d", resJS.Status.Uint16(), len(resJS.Body))
				}
			}
			// 2. Check main webview exists and IPC script / handler were wired.
			d.on(func() {
				wv := d.handle.GetWebview("main")
				if wv == nil {
					t.Fatal("missing main webview")
				}
				if page.attrs.IPCHandler == nil {
					t.Error("missing IPC handler on main page")
				}
				if len(page.attrs.InitializationScripts) == 0 {
					t.Error("missing initialization scripts on main page")
				}
				if bindings.UseTauriOrigin() {
					t.Error("expected gouri origin mode for current e2e/parity/app/gouri.conf.json")
				}
			})
			_ = traceSeen
		})
	})
}
