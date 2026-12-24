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
	generation atomic.Uint64 // 0 before the first commit and after the end
	swaps      bool
	url        string
}

// gtkTestPage stands for webkitgtk.CommittedPage, for a test with several webviews.
type gtkTestPage struct{ generation *atomic.Uint64 }

func (s *gtkSenderFake) committedGTK(ext *http.Extensions) (string, func() bool) {
	generation := &s.generation
	if page, ok := http.GetExtension[gtkTestPage](ext); ok {
		generation = page.generation
	}
	gen := generation.Load()
	return s.url, func() bool { return gen == generation.Load() && gen != 0 }
}

func TestGTKSender(t *testing.T) {
	guitest.Headless(t, "Only the fake system supplies windows, messages and committed pages.")
	key := tauriruntime.InitializationScript{Script: "key", InvokeKeyScript: true, ForMainFrameOnly: true}
	child, other := key, tauriruntime.InitializationScript{Script: "other"}
	child.ForMainFrameOnly = false
	for i, c := range []struct {
		scripts []tauriruntime.InitializationScript
		want    bool
	}{{nil, false}, {[]tauriruntime.InitializationScript{other}, false}, {[]tauriruntime.InitializationScript{child}, false},
		{[]tauriruntime.InitializationScript{key, child}, false}, {[]tauriruntime.InitializationScript{key, key}, false}, {[]tauriruntime.InitializationScript{other, key}, true}} {
		s := &gtkSenderFake{fakeSystem: newFakeSystem(OSLinux), url: "https://example.com/"}
		runtime, err := Type{System: s}.New(tauriruntime.RuntimeInitArgs{})
		if err != nil {
			t.Fatal(err)
		}
		r := runtime.(*Wry)
		var got []tauriruntime.CommittedSender
		p := pendingWindow(t, s.fakeSystem, "main", true)
		p.Webview.WebviewAttributes.InitializationScripts = c.scripts
		p.Webview.IpcHandler = func(_ tauriruntime.DetachedWebview, req http.Request[string]) {
			sender, _ := http.GetExtension[tauriruntime.CommittedSender](req.Extensions)
			got = append(got, sender)
		}
		p.Webview.RegisterUriSchemeProtocol("ipc", func(_ string, req http.Request[[]byte], _ func(http.Response[[]byte])) {
			if _, ok := http.GetExtension[tauriruntime.CommittedSender](req.Extensions); ok {
				t.Error("a scheme request claims a sender")
			}
		})
		if _, err := r.CreateWindow(p, nil); err != nil {
			t.Fatal(err)
		}
		a := s.webviews[0].attributes
		for n, script := range c.scripts {
			if a.InitializationScripts[n].Script != script.Script || a.InitializationScripts[n].ForMainFrameOnly != script.ForMainFrameOnly {
				t.Error("a script changed")
			}
		}
		post := func() tauriruntime.CommittedSender {
			got = nil
			a.IPCHandler(http.Request[string]{Extensions: http.NewExtensions(), Body: "message"})
			if len(got) != 1 {
				t.Fatalf("case %d: %d messages", i, len(got))
			}
			return got[0]
		}
		if v := post(); v.IsCurrent != nil {
			t.Error("a sender before the first commit")
		}
		s.generation.Store(1)
		v := post()
		if (v.IsCurrent != nil) != c.want {
			t.Fatalf("case %d: sender %v", i, v)
		}
		if c.want {
			if v.Label != "main" || v.URL != s.url || !v.FrameUnknown || !v.TopFrameOnly || v.MainFrame || !v.IsCurrent() {
				t.Error("wrong sender", v)
			}
			s.generation.Store(2)
			if v.IsCurrent() || !post().IsCurrent() {
				t.Error("the sender does not follow the commit")
			}
		}
		a.CustomProtocols["ipc"]("main", http.Request[[]byte]{Extensions: http.NewExtensions()}, wry.NewRequestAsyncResponder(func(http.Response[[]byte]) {}))
		r.Close()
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
