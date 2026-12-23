// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

type gtkSenderFake struct {
	*fakeSystem
	generation atomic.Uint64
}

func (s *gtkSenderFake) committedGTK(*http.Extensions) (string, uint64, func() bool) {
	gen := s.generation.Load()
	return "https://example.com/", gen, func() bool { return gen == s.generation.Load() && gen != 0 }
}

func TestGTKSender(t *testing.T) {
	guitest.Headless(t, "Only the fake system supplies windows, messages and committed pages.")
	s := &gtkSenderFake{fakeSystem: newFakeSystem(OSLinux)}
	runtime, err := Type{System: s}.New(tauriruntime.RuntimeInitArgs{})
	if err != nil {
		t.Fatal(err)
	}
	r := runtime.(*Wry)
	defer r.Close()
	key := tauriruntime.InitializationScript{Script: "/* key */", InvokeKeyScript: true, ForMainFrameOnly: true}
	child := key
	child.ForMainFrameOnly = false
	for _, scripts := range [][]tauriruntime.InitializationScript{nil, {child}, {key, child}, {key, key}} {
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
	token, _, end := strings.Cut(tail, "'+window.location.href)")
	if !ok || !end || token == "" || strings.Contains(a.InitializationScripts[1].Script, token) {
		t.Fatal("missing or shared ready token")
	}
	post := func(text string) { b.IPCHandler(http.Request[string]{Extensions: http.NewExtensions(), Body: text}) }
	scheme := func(label string) {
		a.CustomProtocols["ipc"](label, http.Request[[]byte]{Extensions: http.NewExtensions()}, wry.NewRequestAsyncResponder(func(http.Response[[]byte]) {}))
	}
	ready := token + "https://example.com/"
	post(ready) // no commit
	s.generation.Store(1)
	post(token + "https://other.example/")
	post("untrusted")
	scheme("b")
	post(ready)
	scheme("a") // first view has not signalled readiness
	post("command")
	scheme("b") // shared protocol must look up the calling view
	if len(received) != 5 {
		t.Fatal(len(received))
	}
	for i, v := range received {
		if i < 3 {
			if v.IsCurrent != nil {
				t.Fatal("premature", i)
			}
			continue
		}
		if v.Label != "b" || !v.TopFrameOnly || v.MainFrame || !v.FrameUnknown || v.URL != "https://example.com/" || !v.IsCurrent() {
			t.Fatal("wrong sender", i)
		}
	}
	s.generation.Store(2)
	post("late")
	scheme("b")
	if received[3].IsCurrent() || received[4].IsCurrent() || received[5].IsCurrent != nil || received[6].IsCurrent != nil {
		t.Fatal("stale sender")
	}
	post(ready)
	post("new")
	s.generation.Store(0)
	if received[7].IsCurrent() {
		t.Fatal("closed view")
	}
}
