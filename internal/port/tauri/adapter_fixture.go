// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// AdapterManagerForTest exposes the manager for pending protocol comparisons.
func AdapterManagerForTest(a *App) *AppManager { return a.manager() }

// Start with real dispatchers from the shared fake. Only the construction
// of the two tauri wrappers is local until window and webview are joined.
func fakePair(a *App, label, viewLabel string) (*Window, *Webview, error) {
	factory := a.app.RuntimeType().(recordingRuntime)
	p, e := rt.NewPendingWindow(factory.NewWindowBuilder(), label)
	if e != nil {
		return nil, nil, e
	}
	defer p.Close()
	v, e := rt.NewPendingWebview(rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), viewLabel)
	if e != nil {
		return nil, nil, e
	}
	// A webview that is made with its window gets the label of the window. Another one is added to it.
	same := viewLabel == label
	if same {
		p.SetWebview(v)
	} else {
		defer v.Close()
	}
	d, e := a.app.RuntimeHandle().CreateWindow(p, nil)
	if e != nil {
		return nil, nil, e
	}
	var detached rt.DetachedWebview
	if same {
		detached = d.Webview.Webview
	} else if detached, e = d.Dispatcher.CreateWebview(v); e != nil {
		return nil, nil, e
	}
	w := &Window{managerRef: managerRef{a.app, resources.NewTable(), event.TargetOfWindow(label)}, detached: d}
	a.manager().publishWindow(w)
	view := &Webview{managerRef: managerRef{a.app, resources.NewTable(), event.TargetOfWebview(viewLabel)}, window: w, detached: detached}
	return w, view, a.manager().publishWebview(view)
}
func configuredMock(a *App, c *tauriutils.WindowConfig) (*WebviewWindow, error) {
	_, _, e := fakePair(a, c.Label, c.Label)
	return a.GetWebviewWindow(c.Label), e
}

// Only the recording runtime implements this contract. Native factories
// must never be used to create windows from test fixtures.
type recordingRuntime interface {
	rt.RuntimeType
	TakeLog() []string
}

// AdapterBuilderForTest builds a fake application without native plugins.
// The caller supplies the in-memory runtime so the port does not import
// the testing package. It must never pass a native runtime.
func AdapterBuilderForTest(factory recordingRuntime) *Builder {
	b := NewBuilder(factory)
	o := b.owner.Load()
	o.configured = configuredMock
	o.defaultMenu = false
	o.core = []func() (*Plugin, error){}
	return b
}

// AdapterPairForTest binds the prepared callbacks to one live fake view.
func AdapterPairForTest(a *App, p *rt.PendingWebview) (*Webview, error) {
	id := new(viewIdentity)
	if err := a.manager().prepareWebview(a, p, "main", id); err != nil {
		return nil, err
	}
	_, w, err := fakePair(a, "main", p.Label)
	if err == nil {
		w.identity = id
	}
	return w, err
}

// AdapterMoveForTest puts the view into a window with this label, as a reparent does.
func AdapterMoveForTest(w *Webview, label string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.window = &Window{managerRef: w.window.managerRef, detached: rt.DetachedWindow{ID: w.window.detached.ID, Label: label, Dispatcher: w.window.detached.Dispatcher}}
}
