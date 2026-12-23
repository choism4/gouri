// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

type gtkSenderFake struct {
	*fakeSystem
	stale      bool
	generation atomic.Uint64
	swaps      bool
	url        string
}

func (s *gtkSenderFake) committedGTK(*http.Extensions) (string, uint64, func() bool) {
	gen := s.generation.Load()
	return s.url, gen, func() bool { return !s.stale && gen == s.generation.Load() && gen != 0 }
}

func TestGTKSender(t *testing.T) {
	guitest.Headless(t, "Only the fake system supplies windows, messages and committed pages.")
	s := &gtkSenderFake{fakeSystem: newFakeSystem(OSLinux), url: "https://example.com/"}
	runtime, err := Type{System: s}.New(tauriruntime.RuntimeInitArgs{})
	if err != nil {
		t.Fatal(err)
	}
	r := runtime.(*Wry)
	defer r.Close()
	key := tauriruntime.InitializationScript{Script: "window.ipc.postMessage('__GOURI_GTK_READY_PREFIX__'+doc+':'+location.href)", InvokeKeyScript: true, ForMainFrameOnly: true}
	child := key
	child.ForMainFrameOnly = false
	for _, scripts := range [][]tauriruntime.InitializationScript{nil, {{Script: "unmarked", ForMainFrameOnly: true, InvokeKeyScript: true}}, {child}, {key, child}, {key, key}} {
		if newGTKSender(s, "a", scripts) != nil {
			t.Fatal("bad key script accepted")
		}
	}
	var received []tauriruntime.CommittedSender
	capture := func(e *http.Extensions) {
		sender, _ := http.GetExtension[tauriruntime.CommittedSender](e)
		received = append(received, sender)
	}
	for _, label := range []string{"a", "b"} {
		p := pendingWindow(t, s.fakeSystem, label, true)
		p.Webview.WebviewAttributes.InitializationScripts = []tauriruntime.InitializationScript{{Script: "/* all frames */"}, key}
		p.Webview.IpcHandler = func(_ tauriruntime.DetachedWebview, req http.Request[string]) { capture(req.Extensions) }
		p.Webview.RegisterUriSchemeProtocol("ipc", func(_ string, req http.Request[[]byte], _ func(http.Response[[]byte])) { capture(req.Extensions) })
		if _, err := r.CreateWindow(p, nil); err != nil {
			t.Fatal(err)
		}
	}
	a, b := s.webviews[0].attributes, s.webviews[1].attributes
	scripts := b.InitializationScripts
	if len(scripts) != 2 || scripts[0].Script != "/* all frames */" || scripts[0].ForMainFrameOnly || !scripts[1].ForMainFrameOnly {
		t.Fatal("frame settings changed")
	}
	_, tail, ok := strings.Cut(scripts[1].Script, "window.ipc.postMessage('")
	token, _, end := strings.Cut(tail, "'+doc+':'+location.href)")
	if !ok || !end || !validDocument(token) || strings.Contains(a.InitializationScripts[1].Script, token) {
		t.Fatal("missing or shared ready token")
	}
	post := func(text string) { b.IPCHandler(http.Request[string]{Extensions: http.NewExtensions(), Body: text}) }
	scheme := func(label string) {
		a.CustomProtocols["ipc"](label, http.Request[[]byte]{Extensions: http.NewExtensions()}, wry.NewRequestAsyncResponder(func(http.Response[[]byte]) {}))
	}
	const oldDoc = "0123456789abcdef0123456789abcdef"
	const newDoc = "123456789abcdef0123456789abcdef0"
	command := func(doc string) string { return `{"__TAURI_DOCUMENT__":"` + doc + `","cmd":"call"}` }
	ready := func(doc string) string { return token + doc + ":" + s.url }
	check := func(want bool) {
		t.Helper()
		if len(received) != 1 {
			t.Fatalf("got %d requests", len(received))
		}
		v := received[0]
		received = received[:0]
		if !want {
			if v.IsCurrent != nil {
				t.Fatal("unexpected sender", v)
			}
			return
		}
		if v.Label != "b" || !v.TopFrameOnly || v.MainFrame || !v.FrameUnknown || v.URL != s.url || v.IsCurrent == nil || !v.IsCurrent() {
			t.Fatal("wrong sender", v)
		}
	}
	post(ready(oldDoc))
	s.generation.Store(1)
	post(oldDoc + ":" + s.url) // no private tag
	check(false)
	post(token + oldDoc + ":https://different.example/")
	post(ready("bad"))
	post(command(oldDoc))
	check(false)
	scheme("b")
	check(false)
	post(ready(oldDoc))
	scheme("a")
	check(false)
	post(command(oldDoc))
	first := received[0]
	check(true)
	s.stale = true
	post(command(oldDoc))
	check(false)
	scheme("b")
	check(false)
	s.stale = false
	scheme("b")
	schemeFirst := received[0]
	check(true)
	s.url = "https://different.example/"
	s.generation.Store(2)
	if first.IsCurrent() || schemeFirst.IsCurrent() {
		t.Fatal("reply survived navigation")
	}
	post(command(newDoc))
	check(false)
	scheme("b")
	check(false)
	post(ready(newDoc))
	// An old message first delivered after the new commit carries the new
	// transport address, but still has the old document value.
	for _, body := range []string{command(oldDoc), "", "{}", `{"nested":` + command(newDoc) + `}`, `{"__TAURI_DOCUMENT__":"x","__TAURI_DOCUMENT__":"` + newDoc + `"}`, `["` + newDoc + `"]`, `{"__TAURI_DOCUMENT__":[]}`} {
		post(body)
		check(false)
	}
	post(ready(oldDoc))
	post(command(oldDoc))
	check(false)
	post(command(newDoc))
	check(true)
	scheme("b")
	check(true)
	s.generation.Store(3)
	post(command(newDoc))
	check(false)
	// Reload at the same address, then restore the first page from cache.
	post(ready(newDoc))
	post(command(newDoc))
	check(false)
	post(ready(oldDoc))
	post(command(oldDoc))
	check(false)
	const reload = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	post(ready(reload))
	post(command(reload))
	check(true)
	s.generation.Store(4)
	s.url = "https://example.com/"
	post(ready(oldDoc))
	scheme("b")
	check(false)
	const restored = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	post(ready(restored))
	post(command(restored))
	last := received[0]
	check(true)
	s.generation.Store(0)
	post(command(restored))
	check(false)
	if last.IsCurrent() {
		t.Fatal("closed view")
	}
}

type gtkSenderContexts struct{ *gtkSenderFake }

func (s *gtkSenderFake) WebContexts() wry.WebContextFactory  { return gtkSenderContexts{s} }
func (c gtkSenderContexts) New(*string) wry.WebContextImpl   { return c }
func (c gtkSenderContexts) NewEphemeral() wry.WebContextImpl { return c }
func (c gtkSenderContexts) SetAllowsAutomation(bool)         {}
func (c gtkSenderContexts) SwapsProcesses() (bool, error)    { return c.swaps, nil }

func TestGTKRejectProcessSwap(t *testing.T) {
	guitest.Headless(t, "Only a fake context reports the process swap property.")
	s := &gtkSenderFake{fakeSystem: newFakeSystem(OSLinux), swaps: true}
	rt, err := Type{System: s}.New(tauriruntime.RuntimeInitArgs{})
	if err != nil {
		t.Fatal(err)
	}
	r := rt.(*Wry)
	defer r.Close()
	if _, err := r.CreateWindow(pendingWindow(t, s.fakeSystem, "swap", true), nil); err == nil || !strings.Contains(err.Error(), "process swap") || len(s.webviews) != 0 {
		t.Fatalf("unexpected creation result %v", err)
	}
	if checkGTKContext(nil) == nil {
		t.Fatal("unchecked context")
	}
}

func TestGTKReopenDuringDestroyed(t *testing.T) {
	guitest.Headless(t, "The fake runtime delivers Destroyed without native windows.")
	for _, reopen := range []bool{false, true} {
		s := &gtkSenderFake{fakeSystem: newFakeSystem(OSLinux), url: "https://example.com/"}
		s.generation.Store(1)
		rt, err := Type{System: s}.New(tauriruntime.RuntimeInitArgs{})
		if err != nil {
			t.Fatal(err)
		}
		r := rt.(*Wry)
		var got []bool
		open := func() {
			p := pendingWindow(t, s.fakeSystem, "main", true)
			p.Webview.WebviewAttributes.InitializationScripts = []tauriruntime.InitializationScript{{Script: "postMessage('__GOURI_GTK_READY_PREFIX__'+doc)", InvokeKeyScript: true, ForMainFrameOnly: true}}
			p.Webview.RegisterUriSchemeProtocol("ipc", func(_ string, req http.Request[[]byte], _ func(http.Response[[]byte])) {
				_, ok := http.GetExtension[tauriruntime.CommittedSender](req.Extensions)
				got = append(got, ok)
			})
			p.Webview.IpcHandler = func(_ tauriruntime.DetachedWebview, req http.Request[string]) {
				_, ok := http.GetExtension[tauriruntime.CommittedSender](req.Extensions)
				got = append(got, ok)
			}
			if _, err := r.CreateWindow(p, nil); err != nil {
				t.Fatal(err)
			}
		}
		open()
		if reopen {
			s.windows[0].event(tao.WindowEventCloseRequested{})
			if err := r.RunIteration(func(e tauriruntime.RunEvent) {
				if w, ok := e.(tauriruntime.RunEventWindowEvent); ok {
					if _, ok := w.Event.(tauriruntime.WindowEventDestroyed); ok && len(s.windows) == 1 {
						open()
					}
				}
			}); err != nil {
				t.Fatal(err)
			}
			_ = r.RunIteration(func(tauriruntime.RunEvent) {})
		}
		v := s.webviews[len(s.webviews)-1].attributes
		_, tail, _ := strings.Cut(v.InitializationScripts[0].Script, "postMessage('")
		token, _, _ := strings.Cut(tail, "'+")
		v.IPCHandler(http.Request[string]{Extensions: http.NewExtensions(), Body: token + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa:https://example.com/"})
		v.IPCHandler(http.Request[string]{Extensions: http.NewExtensions(), Body: `{"__TAURI_DOCUMENT__":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`})
		s.webviews[0].attributes.CustomProtocols["ipc"]("main", http.Request[[]byte]{Extensions: http.NewExtensions()}, wry.NewRequestAsyncResponder(func(http.Response[[]byte]) {}))
		s.windows[len(s.windows)-1].event(tao.WindowEventCloseRequested{})
		for range 2 {
			if err := r.RunIteration(func(tauriruntime.RunEvent) {}); err != nil {
				t.Fatal(err)
			}
		}
		for _, ctx := range r.context.mainThread.WebContext.contexts {
			if len(ctx.gtkSenders) != 0 {
				t.Error("sender retained after final destruction")
			}
		}
		r.Close()
		if len(got) != 2 || !got[0] || !got[1] || reopen && len(s.windows) != 2 {
			t.Fatalf("reopen %t: %d windows, senders %v", reopen, len(s.windows), got)
		}
	}
}

type ownedTestMonitor struct {
	loopMonitor
	closes int
}

func (m *ownedTestMonitor) Ptr() uintptr { return uintptr(m.n) + 1 }
func (m *ownedTestMonitor) Close()       { m.closes++ }

type gtkTestWidgets struct {
	*gtkTestBuilder
	widgets int
}

func (s *gtkTestWidgets) ownWidget(p any) any {
	if p != nil {
		s.widgets++
	}
	return p
}

func TestGTKWindowOwners(t *testing.T) {
	guitest.Headless(t, "The fake windows count monitor and widget references without a display.")
	s := &gtkTestWidgets{gtkTestBuilder: &gtkTestBuilder{fakeSystem: newFakeSystem(OSLinux)}}
	var monitors []*ownedTestMonitor
	s.monitorFactory = func(n int32) tao.PlatformMonitorHandle {
		m := &ownedTestMonitor{loopMonitor: loopMonitor{n}}
		monitors = append(monitors, m)
		return m
	}
	rt, err := Type{System: s}.New(tauriruntime.RuntimeInitArgs{})
	if err != nil {
		t.Fatal(err)
	}
	r := rt.(*Wry)
	defer r.Close()
	p := pendingWindow(t, s.fakeSystem, "main", false)
	p.WindowBuilder = p.WindowBuilder.Position(2000, 5).Center().Fullscreen(true)
	w, err := r.CreateWindow(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := w.Dispatcher
	if _, err := d.AvailableMonitors(); err != nil {
		t.Fatal(err)
	}
	if err := d.SetFullscreenOnMonitor(dpi.PhysicalPositionF64{X: 5}); err != nil {
		t.Fatal(err)
	}
	// Fullscreen hands out an independent monitor on each native query.
	m := tao.NewMonitorHandle(s.monitorFactory(0))
	s.windows[0].fullscreen = &tao.Fullscreen{Monitor: &m}
	if yes, err := d.IsFullscreen(); err != nil || !yes {
		t.Fatal(yes, err)
	}
	if len(monitors) != 10 {
		t.Fatalf("got %d handles, want 5 in creation, 2 on enumeration, 2 setting fullscreen and 1 querying", len(monitors))
	}
	for i, m := range monitors {
		if m.closes != 1 {
			t.Errorf("monitor %d closed %d times", i, m.closes)
		}
	}
	for _, get := range []func() (any, error){d.GTKWindow, d.DefaultVBox} {
		if v, err := get(); err != nil || v == nil {
			t.Fatal(v, err)
		}
	}
	if s.widgets != 2 {
		t.Fatalf("owned widgets: %d", s.widgets)
	}
}

type gtkTestParent struct{ closed bool }
type gtkTestBuilder struct {
	*fakeSystem
	held int
}

func (s *gtkTestBuilder) retainParent(any) any  { s.held++; return &gtkTestParent{} }
func (s *gtkTestBuilder) cloneParent(p any) any { return s.retainParent(p) }
func (s *gtkTestBuilder) releaseParent(p any) {
	if r, ok := p.(*gtkTestParent); ok && !r.closed {
		r.closed = true
		s.held--
	}
}
func (s *gtkTestBuilder) ownWidget(p any) any { return p }
