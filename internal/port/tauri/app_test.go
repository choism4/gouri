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

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

type appFactory struct {
	rt.RuntimeType
	loop *mockLoop
}

func (f appFactory) New(rt.RuntimeInitArgs) (rt.Runtime, error) { return f.loop, nil }

type mockLoop struct {
	rt.Runtime
	closed bool
}

func (l *mockLoop) Handle() rt.RuntimeHandle                  { return nil }
func (l *mockLoop) SetActivateIgnoringOtherApps(bool)         {}
func (l *mockLoop) SetDeviceEventFilter(rt.DeviceEventFilter) {}
func (l *mockLoop) Close()                                    { l.closed = true }
func (l *mockLoop) RunIteration(func(rt.RunEvent)) error      { return nil }
func (l *mockLoop) RunReturn(cb func(rt.RunEvent)) (int32, error) {
	cb(rt.RunEventReady{})
	for range 2 {
		tx, rx := rt.NewChannel[bool]()
		cb(rt.RunEventWindowEvent{Label: "main", Event: rt.WindowEventCloseRequested{SignalTx: tx}})
		veto, _ := rx.TryRecv()
		rx.Close()
		if !veto {
			break
		}
	}
	tx, rx := rt.NewChannel[rt.ExitRequestedEventAction]()
	cb(rt.RunEventExitRequested{Tx: tx})
	rx.Close()
	cb(rt.RunEventExit{})
	return 0, nil
}

type appWindowDispatch struct {
	rt.WindowDispatch
	cb func(rt.WindowEvent)
}

func (d *appWindowDispatch) OnWindowEvent(f func(rt.WindowEvent)) rt.WindowEventID {
	d.cb = f
	return 0
}

func (d *appWindowDispatch) RunOnMainThread(f func()) error { f(); return nil }
func (d *appWindowDispatch) Hide() error                    { return nil }

type appViewDispatch struct{ rt.WebviewDispatch }

func (d appViewDispatch) OnWebviewEvent(func(rt.WebviewEvent)) rt.WebviewEventID { return 0 }
func (d appViewDispatch) RunOnMainThread(f func()) error                         { f(); return nil }
func configuredMock(a *App, c *tauriutils.WindowConfig) (*WebviewWindow, error) {
	label := c.Label
	w := &Window{managerRef: managerRef{a.app, resources.NewTable(), event.TargetOfWindow(label)}, detached: rt.DetachedWindow{Label: label, Dispatcher: &appWindowDispatch{}}}
	a.manager().publishWindow(w)
	v := &Webview{managerRef: managerRef{a.app, resources.NewTable(), event.TargetOfWebview(label)}, window: w, detached: rt.DetachedWebview{Label: label, Dispatcher: appViewDispatch{}}}
	a.manager().publishWebview(v)
	return a.GetWebviewWindow(label), nil
}

func fakeBuilder(l *mockLoop) *Builder {
	b := NewBuilder(appFactory{loop: l})
	o := b.owner.Load()
	o.configured = configuredMock
	o.defaultMenu = false
	o.core = []func() (*Plugin, error){}
	return b
}

func runKind(e RunEvent) string {
	switch e.Runtime.(type) {
	case rt.RunEventReady:
		return "ready"
	case rt.RunEventExit:
		return "exit"
	case rt.RunEventExitRequested:
		return "request"
	case rt.RunEventWindowEvent:
		return "close"
	}
	return "unexpected"
}

func TestApplicationRecording(t *testing.T) {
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
					OnEvent:        func(_ *AppHandle, e RunEvent) { log(name + ":" + runKind(e)) },
					OnDrop:         func(*AppHandle) { log(name + ":drop") },
				}
			}
			loop := &mockLoop{}
			b := fakeBuilder(loop)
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
				if !loop.closed {
					t.Fatal("runtime leaked")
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
				code, e := a.RunReturn(func(_ *AppHandle, e RunEvent) {
					k := runKind(e)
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

func TestApplicationHooks(t *testing.T) {
	b := fakeBuilder(&mockLoop{})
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
	v, e = m.GetAsset("/missing", false)
	if e != nil || string(v.Bytes) != "index" {
		t.Fatal("missing fallback", e)
	}
}

type trackedResource struct{ onClose func() }

func (t trackedResource) ResourceName() string { return "tracked" }
func (t trackedResource) Close()               { t.onClose() }

type exitHandle struct {
	rt.RuntimeHandle
	code int32
}

func (h *exitHandle) RequestExit(code int32) error { h.code = code; return nil }
func TestRestartOrder(t *testing.T) {
	var trace []string
	a, e := fakeBuilder(&mockLoop{}).Build(&Context{RestartProcess: func() error { trace = append(trace, "restart"); return nil }})
	if e != nil {
		t.Fatal(e)
	}
	h := &exitHandle{}
	a.app.handle = h
	a.table.Add(trackedResource{func() { trace = append(trace, "cleanup") }})
	if e = a.app.RequestRestart(); e != nil || h.code != RestartExitCode {
		t.Fatal("restart code")
	}
	tx, rx := rt.NewChannel[rt.ExitRequestedEventAction]()
	defer rx.Close()
	cb := a.runCallback(func(_ *AppHandle, e RunEvent) { trace = append(trace, runKind(e)); _ = e.PreventExit() })
	cb(rt.RunEventExitRequested{Code: &h.code, Tx: tx})
	if _, ok := rx.TryRecv(); ok {
		t.Fatal("vetoed restart")
	}
	cb(rt.RunEventExit{})
	if strings.Join(trace, ",") != "request,exit,cleanup,restart" {
		t.Fatal(trace)
	}
	a.Close()
}

func TestApplicationCommandsAndTargets(t *testing.T) {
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
	a, e := fakeBuilder(&mockLoop{}).Build(&Context{})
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
	ctx := &Context{Assets: tauriutils.NewEmbeddedAssets(map[string][]byte{"/about/index.html": []byte("about")}, nil, nil)}
	b := fakeBuilder(&mockLoop{})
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
	dispatch := w.Dispatcher().(*appWindowDispatch)
	_, _ = w.Listen("tauri://destroyed", func(event.Event) { events = append(events, "listener") })
	a.manager().listeners.ListenJS(event.EventNameFromStatic("tauri://close-requested"), "source", event.TargetOfWindow("main"), 8)
	tx, rx := rt.NewChannel[bool]()
	defer rx.Close()
	dispatch.cb(rt.WindowEventCloseRequested{SignalTx: tx})
	if veto, ok := rx.TryRecv(); !ok || !veto {
		t.Fatal("JS close veto")
	}
	a.dispatch(rt.RunEventWindowEvent{Label: "main", Event: rt.WindowEventDestroyed{}}, nil)
	dispatch.cb(rt.WindowEventDestroyed{})
	_ = a.Emit("tauri://destroyed", nil)
	if strings.Join(events, ",") != "listener,global" {
		t.Fatal(events)
	}
}

func TestCoreRegistrationAndReentry(t *testing.T) {
	var log []string
	b := fakeBuilder(&mockLoop{})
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
	b := fakeBuilder(&mockLoop{})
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

type appProbeHandle struct {
	rt.RuntimeHandle
	calls []string
}

func (h *appProbeHandle) DisplayHandle() (any, error) { return h, nil }
func (h *appProbeHandle) PrimaryMonitor() (*rt.Monitor, error) {
	h.calls = append(h.calls, "monitor")
	return nil, nil
}
func (h *appProbeHandle) Show() error                  { h.calls = append(h.calls, "show"); return nil }
func (h *appProbeHandle) Hide() error                  { h.calls = append(h.calls, "hide"); return nil }
func (h *appProbeHandle) SetDockVisibility(bool) error { h.calls = append(h.calls, "dock"); return nil }
func (h *appProbeHandle) SetActivationPolicy(rt.ActivationPolicy) error {
	h.calls = append(h.calls, "policy")
	return nil
}
func (h *appProbeHandle) SetTheme(*tauriutils.Theme) { h.calls = append(h.calls, "theme") }

func TestAppRuntimeDuringSetup(t *testing.T) {
	loop := &mockLoop{}
	b := fakeBuilder(loop)
	handle := &appProbeHandle{}
	b, err := b.Setup(func(a *App) error {
		if managerRuntime(a).handle != handle {
			t.Fatal("setup lost the handle")
		}
		if _, e := a.PrimaryMonitor(); e != nil {
			return e
		}
		if e := a.Show(); e != nil {
			return e
		}
		if e := a.Hide(); e != nil {
			return e
		}
		a.SetDockVisibility(false)
		var policy rt.ActivationPolicy
		a.SetActivationPolicy(policy)
		a.SetTheme(nil)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := b.Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	a.app.handle = handle
	if managerRuntime(a).loop != loop || managerRuntime(a.app).handle != handle {
		t.Fatal("runtime variants before run")
	}
	for _, m := range []Manager{a, a.app} {
		if _, ok, e := managerActivityName(m); e != nil || ok {
			t.Fatal("unexpected activity")
		}
		if _, ok, e := managerSceneIdentifier(m); e != nil || ok {
			t.Fatal("unexpected scene")
		}
	}
	for _, display := range []func() (any, error){a.DisplayHandle, a.app.DisplayHandle} {
		if v, e := display(); e != nil || v != handle {
			t.Fatal("display handle")
		}
	}
	if _, err := a.RunReturn(nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join(handle.calls, ",") != "monitor,show,hide,dock,policy,theme" {
		t.Fatal(handle.calls)
	}
}

func TestApplicationConstructors(t *testing.T) {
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
		b := fakeBuilder(&mockLoop{})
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

type mobileWindowProbe struct{ appWindowDispatch }

func (*mobileWindowProbe) ActivityName() (string, error)    { return "activity", nil }
func (*mobileWindowProbe) SceneIdentifier() (string, error) { return "scene", nil }

type viewEventProbe struct {
	appViewDispatch
	callback func(rt.WebviewEvent)
}

func (p *viewEventProbe) OnWebviewEvent(f func(rt.WebviewEvent)) rt.WebviewEventID {
	p.callback = f
	return 0
}

func TestManagerUntilDestroyed(t *testing.T) {
	b := fakeBuilder(&mockLoop{})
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
	d := w.Dispatcher().(*appWindowDispatch)
	next := &mobileWindowProbe{}
	dst := &Window{managerRef: managerRef{a.app, resources.NewTable(), event.TargetOfWindow("dst")}, detached: rt.DetachedWindow{Label: "dst", Dispatcher: next}}
	a.manager().publishWindow(dst)
	probe := &viewEventProbe{}
	v := &Webview{managerRef: managerRef{a.app, resources.NewTable(), event.TargetOfWebview("child")}, window: w, detached: rt.DetachedWebview{Label: "child", Dispatcher: probe}}
	a.manager().publishWebview(v)
	for range 2 {
		tx, rx := rt.NewChannel[bool]()
		e := rt.WindowEventCloseRequested{SignalTx: tx}
		a.dispatch(rt.RunEventWindowEvent{Label: w.Label(), Event: e}, nil)
		d.cb(e)
		if _, veto := rx.TryRecv(); veto {
			t.Fatal("unexpected veto")
		}
		rx.Close()
	}
	probe.callback(rt.WebviewEventDragDrop{Event: rt.DragDropEventLeave{}})
	if strings.Join(trace, ",") != "close,close,webview" || a.GetWindow(w.Label()) != w || a.GetWebview("child") != v {
		t.Fatal(trace)
	}
	// Model the successful move reported by the webview slice.
	v.window = dst
	a.dispatch(rt.RunEventWindowEvent{Label: w.Label(), Event: rt.WindowEventDestroyed{}}, nil)
	if a.GetWindow(w.Label()) != nil || a.GetWebview(ww.Webview.Label()) != nil || a.GetWebview("child") != v {
		t.Fatal("wrong views removed on destruction")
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
