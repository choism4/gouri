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

	"github.com/choism4/gouri/internal/port/tauri/event"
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
