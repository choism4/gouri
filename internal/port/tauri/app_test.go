// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/app.rs.

package tauri

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

func TestHostWindowSetupRetainsCreate(t *testing.T) {
	ctx := &Context{HostCreatesWindows: true}
	ctx.Config.App.Windows = []tauriutils.WindowConfig{tauriutils.DefaultWindowConfig(), tauriutils.DefaultWindowConfig()}
	ctx.Config.App.Windows[1].Label = "later"
	ctx.Config.App.Windows[1].Create = false
	ran := false
	ctx.SetupAssets = func(a *App) error {
		ran = true
		windows := a.Config().App.Windows
		if !windows[0].Create || windows[1].Create || len(a.Windows()) != 0 {
			t.Fatal("startup flags or existing windows changed")
		}
		return nil
	}
	b := fakeBuilder()
	b.owner.Load().configured = func(*App, *tauriutils.WindowConfig) (*WebviewWindow, error) {
		t.Fatal("duplicate window creation")
		return nil, nil
	}
	a, err := b.Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.setup(); err != nil || !ran {
		t.Fatalf("setup ran=%v, err=%v", ran, err)
	}
}

func fakeBuilder() *Builder { return AdapterBuilderForTest(&runtimetest.Fake{}) }

func runKind(e RunEvent) string {
	switch e.Runtime.(type) {
	case rt.RunEventReady:
		return "ready"
	case rt.RunEventExit:
		return "exit"
	case rt.RunEventExitRequested:
		return "request"
	case rt.RunEventWindowEvent:
		if _, ok := e.Runtime.(rt.RunEventWindowEvent).Event.(rt.WindowEventCloseRequested); ok {
			return "close"
		}
	}
	return "unexpected"
}

func TestApplicationRecording(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	data, e := os.ReadFile("testdata/application/trace.json")
	if e != nil {
		t.Fatal(e)
	}
	var rows []struct {
		Case  string
		Trace []string
	}
	if e = json.Unmarshal(data, &rows); e != nil || len(rows) != 5 {
		t.Fatal("invalid recording", e)
	}
	for _, row := range rows {
		t.Run(row.Case, func(t *testing.T) {
			var trace []string
			log := func(s string) { trace = append(trace, s) }
			plugin := func(name string) *Plugin {
				return &Plugin{Name: name,
					Initialize: func(_ *AppHandle, config json.RawMessage) error {
						if string(config) != "null" {
							t.Fatal("config")
						}
						log(name + ":init")
						if name == "bad" {
							return errors.New("bad")
						}
						return nil
					},
					WindowCreated:  func(w *Window) { log(name + ":window:" + w.Label()) },
					WebviewCreated: func(w *Webview) { log(name + ":view:" + w.Label()) },
					OnEvent: func(_ *AppHandle, e RunEvent) {
						if k := runKind(e); k != "unexpected" {
							log(name + ":" + k)
						}
					},
					OnDrop: func(*AppHandle) { log(name + ":drop") },
				}
			}
			b := fakeBuilder()
			for _, name := range []string{"a", "b"} {
				b, _ = b.Plugin(plugin(name))
			}
			if row.Case == "replace" {
				b, _ = b.Plugin(plugin("a"))
			}
			if row.Case == "failure" {
				b, _ = b.Plugin(plugin("bad"))
			}
			raw := map[string]string{"replace": "https://example.org/a/../b?x=1#", "dynamic": "https://example.org:443/c%20d"}[row.Case]
			if raw != "" {
				b.owner.Load().configured = func(a *App, c *tauriutils.WindowConfig) (*WebviewWindow, error) {
					dir := t.TempDir()
					p, e := rt.NewPendingWebview(rt.WebviewAttributes{URL: c.URL, DataDirectory: &dir}, c.Label)
					if e != nil {
						return nil, e
					}
					defer p.Close()
					if e = a.manager().PrepareWebview(a, p, c.Label); e != nil {
						return nil, e
					}
					w, e := configuredMock(a, c)
					log("url:" + p.URL)
					return w, e
				}
			}
			b, _ = b.Setup(func(a *App) error { log(fmt.Sprintf("setup:%d", len(a.WebviewWindows()))); return nil })
			ctx := &Context{}
			ctx.Config.App.Windows = []tauriutils.WindowConfig{tauriutils.DefaultWindowConfig()}
			if raw != "" {
				ctx.Config.App.Windows[0].URL = tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlExternal, Value: raw}
			}
			a, err := b.Build(ctx)
			if err != nil {
				if row.Case != "failure" {
					t.Fatal(err)
				}
				log("failed")
			} else {
				if row.Case == "dynamic" {
					if e := a.app.Plugin(plugin("a")); e != nil {
						t.Fatal(e)
					}
					a.app.RemovePlugin("b")
				}
				veto := row.Case == "veto"
				code, e := a.RunReturn(func(h *AppHandle, e RunEvent) {
					// Compare just the event kinds emitted by Rust MockRuntime.
					k := runKind(e)
					if k == "unexpected" {
						return
					}
					if k == "ready" || (k == "close" && veto) {
						if err := h.GetWindow("main").Dispatcher().Close(); err != nil {
							t.Fatal(err)
						}
					}
					log(k)
					if k == "close" && veto {
						veto = false
						if err := e.PreventClose(); err != nil {
							t.Fatal(err)
						}
					}
				})
				if e != nil {
					t.Fatal(e)
				}
				log(fmt.Sprintf("code:%d", code))
			}
			if !slices.Equal(row.Trace, trace) {
				t.Fatalf("got %v, want %v", trace, row.Trace)
			}
		})
	}
}

func TestPluginScriptForSourceVersion(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop")
	p := &Plugin{Name: "sample", InitializationScript: &rt.InitializationScript{Script: "default", ForMainFrameOnly: true},
		InitializationScriptForVersion: func(version string) string { return "from " + version },
	}
	b, err := fakeBuilder().Plugin(p)
	if err != nil {
		t.Fatal(err)
	}
	app, err := b.Build(&Context{TauriPluginVersions: map[string]string{"sample": "2.6.0"}})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if p.InitializationScript.Script != "default" {
		t.Fatal("builder changed the caller's plugin")
	}
	for _, s := range app.manager().plugins.scripts() {
		if s.ForMainFrameOnly && strings.Contains(s.Script, "from 2.6.0") {
			return
		}
	}
	t.Fatal("missing source plugin script")
}

func TestApplicationHooks(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	b := fakeBuilder()
	copyOfBuilder := *b
	var trace []string
	log := func(s string) { trace = append(trace, s) }
	b, _ = b.OnPageLoad(func(*Webview, PageLoadPayload) { log("app") })
	if _, e := copyOfBuilder.Build(&Context{}); !errors.Is(e, errMoved) {
		t.Fatal("copied builder usable")
	}
	for _, s := range []string{"one", "two", "three"} {
		b, _ = b.Plugin(&Plugin{Name: s, InitializationScript: &rt.InitializationScript{Script: s}, OnPageLoad: func(*Webview, PageLoadPayload) { log(s) }, OnNavigation: func(*Webview, *url.URL) bool { log(s); return s != "two" }})
	}
	ctx := &Context{GlobalScripts: []string{"global"}}
	ctx.Config.App.Windows = []tauriutils.WindowConfig{tauriutils.DefaultWindowConfig()}
	ctx.SetupAssets = func(*App) error { log("assets"); return nil }
	b, _ = b.Setup(func(*App) error { log("setup"); return nil })
	a, e := b.Build(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	dir := t.TempDir()
	p, e := rt.NewPendingWebview(rt.WebviewAttributes{URL: tauriutils.DefaultWebviewUrl(), DataDirectory: &dir, InitializationScripts: []rt.InitializationScript{{Script: "user"}}}, "main")
	if e != nil {
		t.Fatal(e)
	}
	p.NavigationHandler = func(*url.URL) bool { log("local"); return true }
	p.OnPageLoadHandler = func(*url.URL, rt.PageLoadEvent) { log("local") }
	m := a.manager()
	if e = m.PrepareWebview(a, p, "main"); e != nil {
		t.Fatal(e)
	}
	if p.UriSchemeProtocols["tauri"] == nil || p.UriSchemeProtocols["ipc"] == nil || p.IpcHandler == nil {
		t.Fatal("missing transport")
	}
	scripts := p.WebviewAttributes.InitializationScripts
	for i, s := range []string{"isTauri", m.InvokeKey(), "currentWindow", "__TAURI_INTERNALS__", "(function () { one })();", "(function () { two })();", "(function () { three })();", "global", "user"} {
		if len(scripts) != 9 || !strings.Contains(scripts[i].Script, s) || scripts[i].ForMainFrameOnly != (i < 4 || i == 7) {
			t.Fatalf("script %d", i)
		}
	}
	for i, script := range scripts {
		if strings.Contains(script.Script, m.InvokeKey()) != (i == 1) {
			t.Fatalf("key in wrong script %d", i)
		}
	}
	if len(m.InvokeKey()) != 20 {
		t.Fatal("invoke key length")
	}
	for range 2 {
		if e = a.RunIteration(nil); e != nil {
			t.Fatal(e)
		}
	}
	u, _ := url.Parse(p.URL)
	if p.NavigationHandler(u) {
		t.Fatal("ignored veto")
	}
	p.OnPageLoadHandler(u, rt.PageLoadEventStarted)
	if e = m.PrepareWebview(a, p, "main"); e == nil {
		t.Fatal("duplicate accepted")
	}
	a.dispatch(rt.RunEventWindowEvent{Label: "main", Event: rt.WindowEventDestroyed{}}, func(h *AppHandle, _ RunEvent) {
		if h.GetWindow("main") != nil || h.GetWebview("main") != nil {
			t.Fatal("destroyed view remained")
		}
	})
	p.OnPageLoadHandler(u, rt.PageLoadEventFinished)
	if got := strings.Join(trace, ","); got != "assets,setup,local,one,two,app,one,two,three,local,local" {
		t.Fatal(got)
	}
}

func TestApplicationAssets(t *testing.T) {
	ctx := &Context{Assets: tauriutils.NewEmbeddedAssets(map[string][]byte{"/a b.html": []byte(tauriutils.ScriptNonceToken + " " + tauriutils.ScriptNonceToken), "/index.html": []byte("index")}, []tauriutils.CspHash{{Kind: tauriutils.CspHashStyle, Value: "'hash'"}}, nil)}
	ctx.Config.App.Security.Csp = &tauriutils.Csp{Policy: "default-src 'self'", IsPolicy: true}
	m := &AppManager{context: ctx}
	v, e := m.GetAsset("/a%20b", false)
	if e != nil {
		t.Fatal(e)
	}
	nums := strings.Fields(string(v.Bytes))
	if len(nums) != 2 || nums[0] == nums[1] || v.CSPHeader == nil || !strings.Contains(*v.CSPHeader, "'nonce-"+nums[1]+"'") || !strings.Contains(*v.CSPHeader, "'hash'") {
		t.Fatal("CSP and bytes differ")
	}
	ctx.Dev = true
	ctx.Config.App.Security.DevCsp = &tauriutils.Csp{Policy: "default-src https://dev.example", IsPolicy: true}
	v, e = m.GetAsset("/a%20b", false)
	if e != nil || v.CSPHeader == nil || !strings.Contains(*v.CSPHeader, "https://dev.example") {
		t.Fatal("dev CSP", e)
	}
	v, e = m.GetAsset("/missing", false)
	if e != nil || string(v.Bytes) != "index" {
		t.Fatal("missing fallback", e)
	}
}

type trackedResource struct{ onClose func() }

func (t trackedResource) ResourceName() string { return "tracked" }
func (t trackedResource) Close()               { t.onClose() }

func TestRestartOnMainThread(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and the restart hooks only record events")
	var trace []string
	a, err := fakeBuilder().Build(&Context{
		MainThread:     func() bool { return true },
		ExitReturns:    true,
		RestartProcess: func() error { trace = append(trace, "queued"); return nil },
		RestartAndExit: func(tauriutils.Env) { trace = append(trace, "immediate") },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.table.Add(trackedResource{func() { trace = append(trace, "cleanup") }})
	if err := a.app.Restart(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(trace, ",") != "cleanup,immediate" {
		t.Fatal(trace)
	}
}

func TestRestartOrder(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	var trace []string
	a, e := fakeBuilder().Build(&Context{
		MainThread:     func() bool { return true },
		ExitReturns:    true,
		RestartProcess: func() error { trace = append(trace, "restart"); return nil },
		RestartAndExit: func(tauriutils.Env) { trace = append(trace, "immediate") },
	})
	if e != nil {
		t.Fatal(e)
	}
	a.table.Add(trackedResource{func() { trace = append(trace, "cleanup") }})
	if err := a.app.RequestRestart(); err != nil {
		t.Fatal(err)
	}
	// A second request prevents a broken restart veto from hanging the test.
	if err := a.app.RuntimeHandle().RequestExit(1); err != nil {
		t.Fatal(err)
	}
	code, e := a.RunReturn(func(_ *AppHandle, e RunEvent) {
		switch e.Runtime.(type) {
		case rt.RunEventExitRequested:
			trace = append(trace, "request")
			_ = e.PreventExit()
		case rt.RunEventExit:
			trace = append(trace, "exit")
		}
	})
	if e != nil || code != RestartExitCode || strings.Join(trace, ",") != "request,exit,cleanup,restart" {
		t.Fatal(code, e, trace)
	}
}

func TestApplicationCommandsAndTargets(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	if z85([]byte{0x86, 0x4F, 0xD2, 0x6F, 0xB5, 0x59, 0xF7, 0x5B}) != "HelloWorld" {
		t.Fatal("Z85")
	}
	if _, e := NewPluginBuilder("core").TryBuild(); e == nil {
		t.Fatal("reserved plugin")
	}
	b := NewPluginBuilder("x")
	copy := *b
	b, _ = b.JSInitScriptOnAllFrames("test")
	if _, e := copy.TryBuild(); !errors.Is(e, errMoved) {
		t.Fatal("plugin builder reused")
	}
	if b.Build().InitializationScript.ForMainFrameOnly {
		t.Fatal("wrong frame")
	}
	a, e := fakeBuilder().Build(&Context{})
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	hits := 0
	_, _ = a.OnceAny("test", func(e event.Event) {
		if e.Payload() != "[1]" {
			t.Fatal("payload")
		}
		hits++
	})
	_, _ = a.Listen("test", func(event.Event) { hits += 10 })
	if e = a.EmitStrTo(event.TargetOfWindow("a"), "test", "[1]"); e != nil || hits != 1 {
		t.Fatal(e, hits)
	}
	if e = a.Emit("test", true); e != nil || hits != 11 {
		t.Fatal(e, hits)
	}
}

func TestDevAssetsStayInsideRoot(t *testing.T) {
	dir := t.TempDir()
	if e := os.Mkdir(dir+"/dist", 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(dir+"/outside", []byte("outside"), 0600); e != nil {
		t.Fatal(e)
	}
	dev := "https://example.org"
	ctx := &Context{Dev: true, ConfigParent: &dir}
	ctx.Config.Build.DevURL = &dev
	ctx.Config.Build.FrontendDist = &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistDirectory, Directory: "dist"}
	r := AssetResolver{&AppManager{context: ctx}}
	if r.Get("../outside") != nil {
		t.Fatal("escaped dist")
	}
	if os.Symlink("../outside", dir+"/dist/link") == nil && r.Get("link") != nil {
		t.Fatal("followed link out")
	}
}

func TestApplicationProtocolAndClose(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	ctx := &Context{Assets: tauriutils.NewEmbeddedAssets(map[string][]byte{"/about/index.html": []byte("about")}, nil, nil)}
	b := fakeBuilder()
	ctx.Config.App.Security.Headers = &tauriutils.HeaderConfig{PermissionsPolicy: &tauriutils.HeaderSource{Inline: "camera=()"}}
	b, _ = b.InvokeSystem("const key=__INVOKE_KEY__;")
	b, _ = b.AppendInvokeInitializationScript("next()")
	var events []string
	b, _ = b.OnWindowEvent(func(_ *Window, e WindowEvent) {
		if _, ok := e.(rt.WindowEventDestroyed); ok {
			events = append(events, "global")
		}
	})
	a, e := b.Build(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	dir := t.TempDir()
	p, e := rt.NewPendingWebview(rt.WebviewAttributes{URL: tauriutils.DefaultWebviewUrl(), DataDirectory: &dir}, "main")
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	p.WebResourceRequestHandler = func(_ http.Request[[]byte], r *http.Response[[]byte]) { r.Body = append(r.Body, '!') }
	if e = a.manager().PrepareWebview(a, p, "main"); e != nil {
		t.Fatal(e)
	}
	if p.WebviewAttributes.InitializationScripts[1].Script != "const key=\""+a.InvokeKey()+"\";next()" {
		t.Fatal("custom invoke system")
	}
	request := http.NewRequest([]byte{})
	request.URI, e = http.ParseURI("tauri://localhost/about?x=1")
	if e != nil {
		t.Fatal(e)
	}
	ch := make(chan http.Response[[]byte], 1)
	p.UriSchemeProtocols["tauri"]("main", request, func(r http.Response[[]byte]) { ch <- r })
	if response := <-ch; response.Status.Uint16() != 200 || string(response.Body) != "about!" {
		t.Fatal("resource request")
	} else if v, ok := response.Headers.GetStr("permissions-policy"); !ok || string(v.Bytes()) != "camera=()" {
		t.Fatal("configured security header")
	}
	request.URI, _ = http.ParseURI("tauri://localhost/missing")
	p.UriSchemeProtocols["tauri"]("main", request, func(r http.Response[[]byte]) { ch <- r })
	if r := <-ch; r.Status.Uint16() != 500 || strings.HasSuffix(string(r.Body), "!") {
		t.Fatal("resource handler on error")
	}
	request.Method = http.MethodPOST
	p.UriSchemeProtocols["ipc"]("absent", request, func(r http.Response[[]byte]) { ch <- r })
	if response := <-ch; response.Status.Uint16() != 500 {
		t.Fatal("direct request accepted")
	}
	cfg := tauriutils.DefaultWindowConfig()
	ww, e := configuredMock(a, &cfg)
	if e != nil {
		t.Fatal(e)
	}
	w := ww.Window
	loop := a.runtime.(*runtimetest.FakeRuntime)
	if err := a.RunIteration(nil); err != nil {
		t.Fatal(err)
	}
	_, _ = w.Listen("tauri://destroyed", func(event.Event) { events = append(events, "listener") })
	a.manager().listeners.ListenJS(event.EventNameFromStatic("tauri://close-requested"), "source", event.TargetOfWindow("main"), 8)
	if err := loop.SendWindowEvent(w.detached.ID, rt.WindowEventCloseRequested{}); err != nil {
		t.Fatal(err)
	}
	if err := a.RunIteration(nil); err != nil || a.GetWindow("main") != w {
		t.Fatal("JS close veto", err)
	}
	if err := w.Dispatcher().Destroy(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := a.RunIteration(nil); err != nil {
			t.Fatal(err)
		}
	}
	_ = a.Emit("tauri://destroyed", nil)
	if strings.Join(events, ",") != "listener,global" {
		t.Fatal(events)
	}
}

func TestCoreRegistrationAndReentry(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	var log []string
	b := fakeBuilder()
	b.owner.Load().core = []func() (*Plugin, error){func() (*Plugin, error) {
		log = append(log, "core")
		return &Plugin{Name: "first", Initialize: func(*AppHandle, json.RawMessage) error { log = append(log, "initialize"); return nil }}, nil
	}}
	b, _ = b.Plugin(&Plugin{Name: "user", Initialize: func(h *AppHandle, c json.RawMessage) error {
		if string(c) != "{\"key\":1}" {
			t.Fatal("plugin config")
		}
		if _, ok := TryState[*ipc.ChannelDataIpcQueue](h); !ok {
			t.Fatal("queue initialized too late")
		}
		log = append(log, "user")
		return nil
	}, OnEvent: func(h *AppHandle, _ RunEvent) { log = append(log, "plugin"); h.RemovePlugin("user") }, OnDrop: func(*AppHandle) { log = append(log, "drop") }})
	ctx := &Context{}
	ctx.Config.Plugins = tauriutils.PluginConfig{"user": map[string]int{"key": 1}}
	a, e := b.Build(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	a.OnMenuEvent(func(*AppHandle, MenuEvent) { log = append(log, "menu") })
	a.dispatch(rt.RunEventUserEvent{Event: MenuEvent{ID: "a"}}, func(*AppHandle, RunEvent) { log = append(log, "callback") })
	if got := strings.Join(log, ","); got != "core,initialize,user,menu,plugin,drop,callback" {
		t.Fatal(got)
	}
}

func TestTypedPluginAndProtocolOwnership(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	type settings struct {
		Enabled bool `json:"enabled"`
	}
	builder, e := PluginSetup(NewPluginBuilder("sample"), func(h *AppHandle, api *PluginAPI[settings]) error {
		if !api.Config().Enabled || api.App() != h || api.Clone().App() != h {
			t.Fatal("configuration or owner")
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	b := fakeBuilder()
	b, _ = b.Plugin(builder.Build())
	b, _ = b.RegisterAsynchronousURISchemeProtocol("example", func(c URISchemeContext, r http.Request[[]byte], reply URISchemeResponder) {
		if c.AppHandle() == nil || c.WebviewLabel() != "main" {
			t.Fatal("wrong context")
		}
		copy := reply
		if e := reply.Respond(http.NewResponse(r.Body)); e != nil {
			t.Fatal(e)
		}
		if e := copy.Respond(http.NewResponse(r.Body)); !errors.Is(e, errMoved) {
			t.Fatal("second response")
		}
	})
	ctx := &Context{}
	ctx.Config.Plugins = tauriutils.PluginConfig{"sample": map[string]bool{"enabled": true}}
	a, e := b.Build(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	var calls int
	a.manager().protocols["example"]("main", http.NewRequest([]byte("data")), func(r http.Response[[]byte]) {
		calls++
		if string(r.Body) != "data" {
			t.Fatal("response")
		}
	})
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestLocalNetworkURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://localhost": true, "http://127.0.0.1:8080": true, "https://192.168.3.17": true,
		"https://tauri.app": false, "http://[::1]": true, "custom://127.0.0.1": false, "file:///index.html": false,
	} {
		u, err := url.Parse(raw)
		if err != nil || isLocalNetworkURL(u) != want {
			t.Errorf("%q expected local=%v, error %v", raw, want, err)
		}
	}
}

func TestAppRuntimeDuringSetup(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	for _, returning := range []bool{false, true} {
		var exit int32
		b := fakeBuilder()
		f := b.owner.Load().factory.(*runtimetest.Fake)
		f.Exit = func(n int32) { exit = n }
		b, _ = b.Setup(func(a *App) error {
			if managerRuntime(a).handle == nil {
				t.Fatal("lost handle")
			}
			if m, e := a.PrimaryMonitor(); e != nil || m == nil {
				t.Fatal(m, e)
			}
			if m, e := a.MonitorFromPoint(0, 0); e != nil || m == nil {
				t.Fatal(m, e)
			}
			if ms, e := a.AvailableMonitors(); e != nil || len(ms) != 1 {
				t.Fatal(ms, e)
			}
			if _, e := a.CursorPosition(); e != nil {
				t.Fatal(e)
			}
			if e := a.Show(); e != nil {
				t.Fatal(e)
			}
			if e := a.Hide(); e != nil {
				t.Fatal(e)
			}
			a.SetDockVisibility(false)
			var policy rt.ActivationPolicy
			a.SetActivationPolicy(policy)
			a.SetTheme(nil)
			var filter rt.DeviceEventFilter
			a.SetDeviceEventFilter(filter)
			return a.app.RuntimeHandle().RequestExit(37)
		})
		a, err := b.Build(&Context{})
		if err != nil {
			t.Fatal(err)
		}
		if managerRuntime(a).loop != a.runtime || managerRuntime(a.app).handle == nil {
			t.Fatal("runtime before setup")
		}
		f.TakeLog()
		if returning {
			exit, err = a.RunReturn(nil)
		} else {
			err = a.Run(nil)
		}
		if err != nil || exit != 37 {
			t.Fatal(err, exit)
		}
		log := f.TakeLog()
		for _, op := range []string{"show", "hide", "set dock visibility", "set activation policy", "set device event filter"} {
			if !slices.Contains(log, "app: "+op) {
				t.Fatal(log)
			}
		}
	}
}

func TestApplicationConstructors(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	scripts := []string{"first"}
	icon := []byte{1}
	ctx := NewContext(tauriutils.Config{}, nil, nil, icon, tauriutils.PackageInfo{}, Pattern{Kind: PatternIsolation, Key: "placeholder"}, nil, scripts)
	scripts[0] = "changed"
	icon[0] = 2
	if ctx.GlobalScripts[0] != "first" || ctx.AppIcon[0] != 1 || ctx.TrayIcon != nil || ctx.ConfigParent != nil {
		t.Fatal("context defaults or alias")
	}
	var previous string
	for range 2 {
		b := fakeBuilder()
		keyBeforeBuild := b.owner.Load().hooks.invokeKey
		if len(keyBeforeBuild) != 20 || !strings.Contains(b.owner.Load().hooks.script, keyBeforeBuild) {
			t.Fatal("invoke script missing builder key")
		}
		plugin := NewPluginBuilder("example").Build()
		if plugin.ExtendAPI(ipc.Invoke{}) || !plugin.OnNavigation(nil, nil) {
			t.Fatal("wrong plugin defaults")
		}
		plugin.OnPageLoad(nil, PageLoadPayload{})
		plugin.WindowCreated(nil)
		plugin.WebviewCreated(nil)
		plugin.OnEvent(nil, RunEvent{})
		if plugin.Name != "example" || plugin.InitializationScript != nil {
			t.Fatal("plugin defaults")
		}
		b, err := b.Plugin(plugin)
		if err != nil {
			t.Fatal(err)
		}
		a, err := b.Build(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if a.InvokeKey() != keyBeforeBuild || a.manager().RunInvokeHandler(ipc.Invoke{}) {
			t.Fatal("builder defaults")
		}
		if !mobileOS && (!a.SupportsMultipleWindows() || !a.app.SupportsMultipleWindows()) {
			t.Fatal("desktop window support")
		}
		key := a.manager().context.Pattern.Key
		if len(key) != 36 || key[14] != '4' || key == previous || ctx.Pattern.Key != "placeholder" {
			t.Fatal("isolation key was not generated per build")
		}
		previous = key
		a.Close()
	}
}

type mobileWindowProbe struct{ rt.WindowDispatch }

func (*mobileWindowProbe) ActivityName() (string, error)    { return "activity", nil }
func (*mobileWindowProbe) SceneIdentifier() (string, error) { return "scene", nil }

func TestManagerUntilDestroyed(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	b := fakeBuilder()
	var trace []string
	b, _ = b.OnWindowEvent(func(_ *Window, e WindowEvent) {
		if _, ok := e.(rt.WindowEventCloseRequested); ok {
			trace = append(trace, "close")
		}
	})
	b, _ = b.OnWebviewEvent(func(*Webview, WebviewEvent) { trace = append(trace, "webview") })
	a, err := b.Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	cfg := tauriutils.DefaultWindowConfig()
	ww, err := configuredMock(a, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	w := ww.Window
	d := w.Dispatcher()
	dst, _, err := fakePair(a, "dst", "other")
	if err != nil {
		t.Fatal(err)
	}
	next := &mobileWindowProbe{dst.Dispatcher()}
	dst.detached.Dispatcher = next
	loop := a.runtime.(*runtimetest.FakeRuntime)
	p, err := rt.NewPendingWebview(rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), "child")
	if err != nil {
		t.Fatal(err)
	}
	child, err := loop.CreateWebview(w.detached.ID, p)
	if err != nil {
		t.Fatal(err)
	}
	v := &Webview{managerRef: managerRef{a.app, resources.NewTable(), event.TargetOfWebview("child")}, window: w, detached: child}
	if err := a.manager().publishWebview(v); err != nil {
		t.Fatal(err)
	}
	turn := func() {
		if err := a.RunIteration(nil); err != nil {
			t.Fatal(err)
		}
	}
	turn()
	count := 0
	if _, err := ww.Webview.Listen("tauri://drag-leave", func(event.Event) { count++ }); err != nil {
		t.Fatal(err)
	}
	if err := a.manager().windowEvent(w, rt.WindowEventDragDrop{Event: rt.DragDropEventLeave{}}); err != nil || count != 0 {
		t.Fatal("window drag sent to child", err, count)
	}
	if err := loop.SendWebviewEvent(child, rt.WebviewEventDragDrop{Event: rt.DragDropEventLeave{}}); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	turn()
	if strings.Join(trace, ",") != "webview,close" || a.GetWindow(w.Label()) != w || a.GetWebview("child") != v {
		t.Fatal(trace)
	}
	if err := v.Dispatcher().Reparent(dst.detached.ID); err != nil {
		t.Fatal(err)
	}
	v.window = dst
	turn()
	if a.GetWindow(w.Label()) != nil || a.GetWebview(ww.Webview.Label()) != nil || a.GetWebview("child") != v {
		t.Fatal("wrong views removed")
	}
	if managerRuntime(dst).dispatcher != next || managerRuntime(ww).dispatcher != d {
		t.Fatal("window dispatcher")
	}
	for _, owner := range []Manager{dst, v} {
		if name, ok, e := managerActivityName(owner); !ok || name != "activity" || e != nil {
			t.Fatal("activity")
		}
		if id, ok, e := managerSceneIdentifier(owner); !ok || id != "scene" || e != nil {
			t.Fatal("scene")
		}
	}
}

func TestPreventExitAndCleanup(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	a, err := fakeBuilder().Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	var trace []string
	a.table.Add(trackedResource{func() { trace = append(trace, "cleanup") }})
	for _, code := range []int32{12, 37} {
		if err := a.app.Exit(code); err != nil {
			t.Fatal(err)
		}
	}
	code, err := a.RunReturn(func(_ *AppHandle, e RunEvent) {
		switch x := e.Runtime.(type) {
		case rt.RunEventExitRequested:
			trace = append(trace, fmt.Sprint(*x.Code))
			if *x.Code == 12 {
				if err := e.PreventExit(); err != nil {
					t.Fatal(err)
				}
			}
		case rt.RunEventExit:
			trace = append(trace, "exit")
		}
	})
	if err != nil || code != 37 || strings.Join(trace, ",") != "12,37,exit,cleanup" {
		t.Fatal(code, err, trace)
	}
}

func TestDestroyOrder(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	var trace []string
	log := func(s string) { trace = append(trace, s) }
	destroyed := func(e RunEvent) bool {
		x, ok := e.Runtime.(rt.RunEventWindowEvent)
		if !ok {
			return false
		}
		_, ok = x.Event.(rt.WindowEventDestroyed)
		return ok
	}
	b, _ := fakeBuilder().Plugin(&Plugin{Name: "watch", OnEvent: func(_ *AppHandle, e RunEvent) {
		if destroyed(e) {
			log("plugin")
		}
	}})
	b, _ = b.OnWindowEvent(func(_ *Window, e WindowEvent) {
		if _, ok := e.(rt.WindowEventDestroyed); ok {
			log("handler")
		}
	})
	a, err := b.Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	w, _, err := fakePair(a, "first", "first")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := fakePair(a, "other", "other")
	if err != nil {
		t.Fatal(err)
	}
	w.table.Add(trackedResource{func() { log("drop") }})
	for _, win := range []*Window{w, other} {
		if _, err := win.Listen("tauri://destroyed", func(event.Event) { log(win.Label()) }); err != nil {
			t.Fatal(err)
		}
	}
	_, err = a.RunReturn(func(h *AppHandle, e RunEvent) {
		if _, ok := e.Runtime.(rt.RunEventReady); ok {
			if err := w.Dispatcher().Close(); err != nil {
				t.Fatal(err)
			}
		}
		if destroyed(e) {
			log("callback")
			if h.GetWindow("first") != nil {
				t.Fatal("still registered")
			}
			_ = h.Exit(0)
		}
	})
	if err != nil || strings.Join(trace, ",") != "plugin,callback,first,handler,drop" {
		t.Fatal(err, trace)
	}
}

func TestIterationCloseAndPluginRemoval(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	var trace []string
	b, _ := fakeBuilder().Plugin(&Plugin{Name: "first", OnEvent: func(h *AppHandle, _ RunEvent) { h.RemovePlugin("second") }})
	b, _ = b.Plugin(&Plugin{Name: "second", OnDrop: func(*AppHandle) { trace = append(trace, "drop") }, OnEvent: func(*AppHandle, RunEvent) { trace = append(trace, "event") }})
	a, err := b.Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	err = a.RunIteration(func(*AppHandle, RunEvent) {
		a.Close()
		if a.runtime == nil {
			t.Fatal("closed in callback")
		}
	})
	if err != nil || a.runtime != nil || strings.Join(trace, ",") != "drop" {
		t.Fatal(err, trace)
	}
}

func TestDropScope(t *testing.T) {
	dir := t.TempDir()
	file := dir + "/file"
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	var got []string
	m := &AppManager{context: &Context{AllowDrop: func(path string, d, r bool) { got = append(got, fmt.Sprint(path == dir, d, r)) }}}
	drop := rt.DragDropEventDrop{Paths: []string{file, dir}}
	m.dragPayload(drop, true)
	m.dragPayload(drop, false)
	if strings.Join(got, ",") != "false false false,true true true,false false false,true true false" {
		t.Fatal(got)
	}
	m.context.AllowDrop = nil
	defer func() {
		if e, ok := recover().(MissingSliceError); !ok || e.Slice != "scope drop handler" {
			t.Fatal("missing scope handler accepted")
		}
	}()
	m.dragPayload(drop, false)
}

func TestRequiredHooks(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	ctx := &Context{}
	ctx.Config.App.TrayIcon = &tauriutils.TrayIconConfig{}
	var missing MissingSliceError
	if _, err := fakeBuilder().Build(ctx); !errors.As(err, &missing) {
		t.Fatal(err)
	}
	calls := 0
	ctx.BuildTray = func(*AppHandle, *tauriutils.TrayIconConfig) error { calls++; return nil }
	ctx.Config.App.Security.AssetProtocol.Enable = true
	a, err := fakeBuilder().Build(ctx)
	if err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	defer a.Close()
	p, err := rt.NewPendingWebview(rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), "main")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	u, _ := url.Parse("tauri://localhost/")
	if err = a.manager().prepareProtocols(p, u); !errors.As(err, &missing) || missing.Slice != "enabled asset protocol" {
		t.Fatal(err)
	}
}

func TestPendingOriginAndIsolation(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	u, _ := url.Parse("tauri://localhost/")
	for _, https := range []bool{false, true} {
		want := "tauri://localhost"
		if mappedScheme {
			want = "http://tauri.localhost"
			if https {
				want = "https://tauri.localhost"
			}
		}
		if got := windowOrigin(u, https); got != want {
			t.Fatal(got, want)
		}
	}
	a, err := fakeBuilder().Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	m := a.manager()
	m.context.Pattern = Pattern{Kind: PatternIsolation, Schema: "iso"}
	p, err := rt.NewPendingWebview(rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), "pending")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.NavigationHandler = func(*url.URL) bool { return false }
	p.PermissionRequestHandler = func(rt.PermissionKind) rt.PermissionResponse { return rt.PermissionResponseDefault }
	m.prepareHooks(p)
	if p.PermissionRequestHandler(0) != rt.PermissionResponseDefault {
		t.Fatal("permission default")
	}
	for raw, want := range map[string]bool{"iso://localhost/": true, "iso://other/": false, "other://localhost/": false} {
		target, _ := url.Parse(raw)
		if p.NavigationHandler(target) != want {
			t.Fatal(raw)
		}
	}
}

func TestEventCommandArgumentOrder(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake owns the event loop and creates only in-memory windows")
	a, err := fakeBuilder().Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	p, err := a.manager().eventPlugin()
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"listen", "emit_to"} {
		done := make(chan ipc.InvokeResponse, 1)
		body := ipc.NewInvokeBodyJSON(json.RawMessage(`{"event":"bad name","target":{}}`))
		invoke := ipc.Invoke{Message: ipc.NewInvokeMessage(nil, cmd, body, nil), Resolver: ipc.NewInvokeResolver(nil, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) { done <- r }, cmd, 1, 2)}
		if !p.ExtendAPI(invoke) {
			t.Fatal(cmd)
		}
		answer := <-done
		if !answer.IsErr {
			t.Fatal(cmd)
		}
		var msg string
		if err := json.Unmarshal(answer.Err.Value, &msg); err != nil {
			t.Fatal(err)
		}
		if cmd == "listen" && msg != "invalid args `event` for command `listen`: "+event.ErrInvalidEventNameDeserialize.Error() {
			t.Fatal(msg)
		}
		if cmd == "emit_to" && !strings.HasPrefix(msg, "invalid args `target` for command `emit_to`: ") {
			t.Fatal(msg)
		}
	}
}

func TestDisplayHandle(t *testing.T) {
	guitest.Headless(t, "the shared fake returns a display token without connecting to a display")
	a, err := fakeBuilder().Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if got, err := a.DisplayHandle(); err != nil || got != "display" {
		t.Fatalf("App.DisplayHandle() = %v, %v", got, err)
	}
	if got, err := a.Handle().DisplayHandle(); err != nil || got != "display" {
		t.Fatalf("AppHandle.DisplayHandle() = %v, %v", got, err)
	}
	window := &Window{managerRef: managerRef{app: a.Handle()}}
	if got, err := window.DisplayHandle(); err != nil || got != "display" {
		t.Fatalf("Window.DisplayHandle() = %v, %v", got, err)
	}
}

// Releasing an app resource can call back into a different resource table.
// As of Tauri 2.13 those tables must already be empty when that happens.
func TestExitDetachesAllResourcesBeforeCleanup(t *testing.T) {
	guitest.Headless(t, "runtimetest.Fake uses in-memory windows and resource tables")
	a, err := fakeBuilder().Build(&Context{TauriCrateVersion: "2.13.1"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	w, v, err := fakePair(a, "cleanup", "child")
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	tables := []*resources.ResourceTable{a.table, w.table, v.table}
	for i, table := range tables {
		name := []string{"app", "window", "webview"}[i]
		table.Add(trackedResource{func() {
			for j, other := range tables {
				if len(other.Names()) != 0 {
					t.Errorf("closing %s still exposes table %d", name, j)
				}
			}
			order = append(order, name)
		}})
	}
	a.CleanupBeforeExit()
	a.CleanupBeforeExit()
	if got := strings.Join(order, ","); got != "app,window,webview" {
		t.Fatal(got)
	}
}

func TestLockedMonitorLayout(t *testing.T) {
	for _, tt := range []struct {
		version    string
		linux, mac rt.MonitorLayout
	}{
		{"", rt.PhysicalWorkArea, rt.PhysicalWorkArea},
		{"invalid", rt.PhysicalWorkArea, rt.PhysicalWorkArea},
		{"2.5.1", rt.FullMonitor, rt.FullMonitor},
		{"2.6.0", rt.GTKLogicalWorkArea, rt.CocoaVisibleOrigin},
		{"2.7.0", rt.GTKLogicalWorkArea, rt.CocoaMonitorY},
		{"2.9.2", rt.GTKLogicalWorkArea, rt.CocoaMonitorY},
		{"2.9.3", rt.PhysicalWorkArea, rt.CocoaMonitorY},
		{"2.10.1", rt.PhysicalWorkArea, rt.CocoaMonitorY},
		{"2.11.0", rt.PhysicalWorkArea, rt.PhysicalWorkArea},
		{"2.14.0", rt.PhysicalWorkArea, rt.PhysicalWorkArea},
	} {
		if monitorLayout("linux", tt.version) != tt.linux || monitorLayout("darwin", tt.version) != tt.mac || monitorLayout("windows", tt.version) != rt.PhysicalWorkArea {
			t.Errorf("monitor selection for tauri-runtime-wry %q", tt.version)
		}
	}
}

type invokeScriptHost struct {
	DesktopIPC
	scripts, schemes int
}

func (h *invokeScriptHost) KeyScript(string, bool) (string, error) {
	h.scripts++
	return "adapted();", nil
}
func (h *invokeScriptHost) Scheme(_ ipc.Protocol, next rt.UriSchemeProtocolHandler) rt.UriSchemeProtocolHandler {
	h.schemes++
	return next
}

func TestDesktopInvokeSystem(t *testing.T) {
	guitest.Headless(t, "inspect the prepared scripts of an in-memory webview")
	for _, tc := range []struct {
		name         string
		custom       bool
		source, want string
		calls        int
	}{
		{"default", false, "", "adapted();", 1},
		{"custom", true, "window.transport=1;", "window.transport=1;", 0},
		{"empty", true, "", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := &invokeScriptHost{}
			b := fakeBuilder()
			if tc.custom {
				b, _ = b.AppendInvokeInitializationScript("discarded();")
				b, _ = b.InvokeSystem("old();")
				b, _ = b.AppendInvokeInitializationScript("alsoDiscarded();")
				b, _ = b.InvokeSystem(tc.source)
			}
			b, _ = b.AppendInvokeInitializationScript(`window.fragment="const process`)
			b, _ = b.AppendInvokeInitializationScript(`IpcMessage =";`)
			a, err := b.Build(&Context{DesktopIPC: host, HostCreatesWindows: true})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			dir := t.TempDir()
			p, err := rt.NewPendingWebview(rt.WebviewAttributes{URL: tauriutils.DefaultWebviewUrl(), DataDirectory: &dir}, "main")
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			if err := a.manager().PrepareWebview(a, p, "main"); err != nil {
				t.Fatal(err)
			}
			script := p.WebviewAttributes.InitializationScripts[1]
			if !script.ForMainFrameOnly || !script.InvokeKeyScript || script.Script != tc.want+`window.fragment="const processIpcMessage =";` {
				t.Error("invoke initialization changed")
			}
			if host.scripts != tc.calls || host.schemes != tc.calls {
				t.Errorf("adapted %d scripts and %d schemes, want %d", host.scripts, host.schemes, tc.calls)
			}
		})
	}
}
