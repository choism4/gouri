// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

type lifecycleViewDispatch struct {
	rt.WebviewDispatch
	mu          sync.Mutex
	onClose     func()
	onEvent     func(rt.WebviewEvent)
	closed      int
	evalScripts []string
	closeErr    error
	runMainErr  error
	runMainFn   func(func()) error
}

func (d *lifecycleViewDispatch) Close() error {
	d.mu.Lock()
	d.closed++
	cb := d.onClose
	err := d.closeErr
	d.mu.Unlock()
	if cb != nil {
		cb()
	}
	return err
}

func (d *lifecycleViewDispatch) OnWebviewEvent(f func(rt.WebviewEvent)) rt.WebviewEventID {
	d.mu.Lock()
	d.onEvent = f
	d.mu.Unlock()
	return 1
}

func (d *lifecycleViewDispatch) EvalScript(s string) error {
	d.mu.Lock()
	d.evalScripts = append(d.evalScripts, s)
	d.mu.Unlock()
	return nil
}

func (d *lifecycleViewDispatch) RunOnMainThread(f func()) error {
	d.mu.Lock()
	fn := d.runMainFn
	err := d.runMainErr
	d.mu.Unlock()
	if fn != nil {
		return fn(f)
	}
	if err != nil {
		return err
	}
	f()
	return nil
}

func (d *lifecycleViewDispatch) closedCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed
}

type lifecycleWindowDispatch struct {
	rt.WindowDispatch
	mu         sync.Mutex
	runMainFn  func(func()) error
	createFn   func(*rt.PendingWebview) (rt.DetachedWebview, error)
	created    []*rt.PendingWebview
	lastBounds *rt.Rect
	closed     int
}

func (d *lifecycleWindowDispatch) RunOnMainThread(f func()) error {
	d.mu.Lock()
	fn := d.runMainFn
	d.mu.Unlock()
	if fn != nil {
		return fn(f)
	}
	f()
	return nil
}

func (d *lifecycleWindowDispatch) OnWindowEvent(func(rt.WindowEvent)) rt.WindowEventID { return 1 }

func (d *lifecycleWindowDispatch) CreateWebview(p *rt.PendingWebview) (rt.DetachedWebview, error) {
	d.mu.Lock()
	if p != nil && p.WebviewAttributes.Bounds != nil {
		b := *p.WebviewAttributes.Bounds
		d.lastBounds = &b
	}
	d.created = append(d.created, p)
	fn := d.createFn
	d.mu.Unlock()
	if fn != nil {
		return fn(p)
	}
	return rt.DetachedWebview{
		Label:      p.Label,
		Dispatcher: &lifecycleViewDispatch{},
	}, nil
}

func (d *lifecycleWindowDispatch) Close() error {
	d.mu.Lock()
	d.closed++
	d.mu.Unlock()
	return nil
}

func newLifecycleTestEnv(t *testing.T) (*AppHandle, *Window, *lifecycleWindowDispatch, *Plugin) {
	t.Helper()
	auth, err := ipc.NewRuntimeAuthority(nil, &acl.Resolved{}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	m := &AppManager{
		state:     NewStateManager(),
		key:       "test-key",
		context:   &Context{Authority: auth},
		windows:   map[string]*Window{},
		webviews:  map[string]*Webview{},
		listeners: event.NewListeners(),
		channels:  ipc.NewChannelDataIpcQueue(),
		protocols: map[string]rt.UriSchemeProtocolHandler{},
	}
	h := &AppHandle{core: m}
	h.managerRef.app = h
	wp, err := webviewPluginForOS("darwin", false)
	if err != nil {
		t.Fatal(err)
	}
	m.plugins.entries = []*Plugin{wp}
	winDisp := &lifecycleWindowDispatch{}
	win, err := m.AttachWindow(h, rt.DetachedWindow{
		Label:      "main",
		ID:         1,
		Dispatcher: winDisp,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return h, win, winDisp, wp
}

type lifecycleTrackedResource struct {
	closed atomic.Bool
}

func (r *lifecycleTrackedResource) ResourceName() string { return "lifecycleTrackedResource" }
func (r *lifecycleTrackedResource) Close()               { r.closed.Store(true) }

func attachTestChild(t *testing.T, win *Window, label string, disp *lifecycleViewDispatch) *Webview {
	t.Helper()
	v, err := newWebview(win, rt.DetachedWebview{Label: label, Dispatcher: disp}, false)
	if err != nil {
		t.Fatal(err)
	}
	m := win.manager()
	m.mu.Lock()
	m.webviews[label] = v
	m.mu.Unlock()
	return v
}

func TestWebviewCloseOneOfTwoAndReuseLabel(t *testing.T) {
	guitest.Headless(t, "uses in-memory fake window and webview dispatchers")
	h, win, winDisp, wp := newLifecycleTestEnv(t)
	m := h.manager()

	d1 := &lifecycleViewDispatch{}
	d2 := &lifecycleViewDispatch{}
	wv1 := attachTestChild(t, win, "wv1", d1)
	wv2 := attachTestChild(t, win, "wv2", d2)

	// Record whether wv2 is still registered when Dispatcher.Close runs (must match upstream order).
	var stillRegisteredInClose bool
	d2.onClose = func() {
		stillRegisteredInClose = m.GetWebview("wv2") == wv2
	}

	var wv1Hits, wv2Hits int
	m.listeners.Listen(event.EventNameFromStatic("ping"), event.TargetOfWebview("wv1"), func(event.Event) { wv1Hits++ })
	m.listeners.Listen(event.EventNameFromStatic("ping"), event.TargetOfWebview("wv2"), func(event.Event) { wv2Hits++ })
	m.channels.Insert("wv1", ipc.NewInvokeResponseBodyJSON(`1`))
	m.channels.Insert("wv2", ipc.NewInvokeResponseBodyJSON(`2`))
	res1 := &lifecycleTrackedResource{}
	res2 := &lifecycleTrackedResource{}
	wv1.table.Add(res1)
	wv2.table.Add(res2)

	handled, resp, got := dispatchPlugin(t, wp, wv1, "plugin:webview|webview_close", []byte(`{"label":"wv2"}`))
	if !handled || !got || resp.IsErr {
		t.Fatalf("webview_close wv2: handled=%v got=%v isErr=%v err=%s", handled, got, resp.IsErr, resp.Err.Error())
	}
	if !stillRegisteredInClose {
		t.Fatal("Dispatcher.Close must run before AppManager.closeWebview unregisters wv2")
	}
	if d2.closedCount() != 1 || d1.closedCount() != 0 {
		t.Fatalf("close counts: wv1=%d wv2=%d, want 0 and 1", d1.closedCount(), d2.closedCount())
	}
	if m.GetWebview("wv2") != nil || m.GetWebview("wv1") != wv1 {
		t.Fatalf("registry mismatch after close: wv1=%v wv2=%v", m.GetWebview("wv1"), m.GetWebview("wv2"))
	}
	if m.channels.Len("wv1") != 1 || m.channels.Len("wv2") != 0 {
		t.Fatalf("channel queue len: wv1=%d wv2=%d, want 1 and 0", m.channels.Len("wv1"), m.channels.Len("wv2"))
	}
	if res1.closed.Load() || !res2.closed.Load() {
		t.Fatalf("resource close: res1=%v res2=%v, want false and true", res1.closed.Load(), res2.closed.Load())
	}
	_ = m.listeners.Emit(event.EmitArgs{Event: event.EventNameFromStatic("ping"), Payload: "null"})
	if wv1Hits != 1 || wv2Hits != 0 {
		t.Fatalf("listener hits: wv1=%d wv2=%d, want 1 and 0", wv1Hits, wv2Hits)
	}

	// Label "wv2" is free again and can be reused via AddChild.
	var createdOnMain bool
	winDisp.runMainFn = func(f func()) error {
		createdOnMain = true
		f()
		return nil
	}
	pos := dpi.LogicalPosition{X: 10, Y: 20}
	sz := dpi.LogicalSize{Width: 300, Height: 200}
	recreated, err := win.AddChild(NewWebviewBuilder("wv2", tauriutils.DefaultWebviewUrl()), pos, sz)
	if err != nil {
		t.Fatalf("AddChild reusing label wv2 failed: %v", err)
	}
	if !createdOnMain {
		t.Fatal("AddChild did not run Build via RunOnMainThread")
	}
	if recreated == wv2 || m.GetWebview("wv2") != recreated {
		t.Fatal("recreated webview was not registered under reused label wv2")
	}
	if winDisp.lastBounds == nil || winDisp.lastBounds.Position != pos || winDisp.lastBounds.Size != sz {
		t.Fatalf("AddChild bounds = %+v, want pos=%+v size=%+v", winDisp.lastBounds, pos, sz)
	}
}

func TestWebviewCloseFromInsideOwnCommand(t *testing.T) {
	guitest.Headless(t, "uses in-memory fake window and webview dispatchers")
	h, win, _, wp := newLifecycleTestEnv(t)
	m := h.manager()

	d1 := &lifecycleViewDispatch{}
	d2 := &lifecycleViewDispatch{}
	wv1 := attachTestChild(t, win, "wv1", d1)
	wv2 := attachTestChild(t, win, "wv2", d2)
	m.listeners.Listen(event.EventNameFromStatic("ev"), event.TargetOfWebview("wv2"), func(event.Event) {
		t.Error("listener on closed wv2 must not fire")
	})
	m.channels.Insert("wv2", ipc.NewInvokeResponseBodyJSON(`42`))

	// Empty label resolves to caller wv2 itself.
	handled, resp, got := dispatchPlugin(t, wp, wv2, "plugin:webview|webview_close", []byte(`{}`))
	if !handled || !got || resp.IsErr {
		t.Fatalf("self webview_close: handled=%v got=%v isErr=%v err=%s", handled, got, resp.IsErr, resp.Err.Error())
	}
	if resp.Ok.JSON != "null" {
		t.Fatalf("self webview_close json = %q, want null", resp.Ok.JSON)
	}
	if d2.closedCount() != 1 || d1.closedCount() != 0 {
		t.Fatalf("close counts: wv1=%d wv2=%d, want 0 and 1", d1.closedCount(), d2.closedCount())
	}
	if m.GetWebview("wv2") != nil || m.GetWebview("wv1") != wv1 {
		t.Fatalf("registry after self-close: wv1=%v wv2=%v", m.GetWebview("wv1"), m.GetWebview("wv2"))
	}
	if m.channels.Len("wv2") != 0 {
		t.Fatalf("wv2 channel entries left: %d", m.channels.Len("wv2"))
	}
	_ = m.listeners.Emit(event.EmitArgs{Event: event.EventNameFromStatic("ev"), Payload: "null"})

	// Re-adding "wv2" afterwards succeeds.
	rebuilt, err := win.AddChild(NewWebviewBuilder("wv2", tauriutils.DefaultWebviewUrl()), dpi.LogicalPosition{}, dpi.LogicalSize{Width: 100, Height: 100})
	if err != nil || rebuilt == nil || m.GetWebview("wv2") != rebuilt {
		t.Fatalf("reuse label wv2 after self-close: rebuilt=%v err=%v", rebuilt, err)
	}
}

func TestWindowAddChildClosingWindowAndLabelFree(t *testing.T) {
	guitest.Headless(t, "uses in-memory fake window and webview dispatchers")
	t.Run("runtime rejects because window is gone", func(t *testing.T) {
		h, win, winDisp, _ := newLifecycleTestEnv(t)
		m := h.manager()
		winDisp.createFn = func(p *rt.PendingWebview) (rt.DetachedWebview, error) {
			p.Close()
			return rt.DetachedWebview{}, rt.FailedToReceiveMessageError{}
		}
		ref := &countedViewRef{}
		b := NewWebviewBuilder("child", tauriutils.DefaultWebviewUrl()).WithEnvironment(rt.NewNativeRef(ref, nil, ref.Release))
		_, err := win.AddChild(b, dpi.LogicalPosition{}, dpi.LogicalSize{Width: 50, Height: 50})
		if err == nil {
			t.Fatal("expected error when runtime window is gone")
		}
		if ref.released != 1 {
			t.Fatalf("native ref released %d times, want 1", ref.released)
		}
		if m.GetWebview("child") != nil {
			t.Fatal("child should not be registered")
		}
		m.mu.RLock()
		stillPreparing := m.preparing["child"] != nil
		m.mu.RUnlock()
		if stillPreparing {
			t.Fatal("label child must be cleared from preparing")
		}
	})

	t.Run("window closes during CreateWebview before attach", func(t *testing.T) {
		h, win, winDisp, _ := newLifecycleTestEnv(t)
		m := h.manager()
		childDisp := &lifecycleViewDispatch{}
		winDisp.createFn = func(p *rt.PendingWebview) (rt.DetachedWebview, error) {
			m.OnWindowClose(win.Label())
			return rt.DetachedWebview{Label: p.Label, Dispatcher: childDisp}, nil
		}
		_, err := win.AddChild(NewWebviewBuilder("child", tauriutils.DefaultWebviewUrl()), dpi.LogicalPosition{}, dpi.LogicalSize{Width: 50, Height: 50})
		if err == nil {
			t.Fatal("expected error when window closes before attach")
		}
		if childDisp.closedCount() != 1 {
			t.Fatalf("detached runtime webview closed %d times, want 1", childDisp.closedCount())
		}
		if m.GetWebview("child") != nil {
			t.Fatal("child should not be registered")
		}
		m.mu.RLock()
		stillPreparing := m.preparing["child"] != nil
		m.mu.RUnlock()
		if stillPreparing {
			t.Fatal("label child must be cleared from preparing")
		}

		// Attach a new window under the same label and verify "child" label is free.
		winDisp.createFn = nil
		win2, err := m.AttachWindow(h, rt.DetachedWindow{Label: "main", ID: 2, Dispatcher: winDisp}, nil)
		if err != nil {
			t.Fatal(err)
		}
		rebuilt, err := win2.AddChild(NewWebviewBuilder("child", tauriutils.DefaultWebviewUrl()), dpi.LogicalPosition{}, dpi.LogicalSize{Width: 50, Height: 50})
		if err != nil || rebuilt == nil || m.GetWebview("child") != rebuilt {
			t.Fatalf("expected label child to be free after failed AddChild: rebuilt=%v err=%v", rebuilt, err)
		}
	})

	t.Run("window closes during WebviewCreated hook", func(t *testing.T) {
		h, win, winDisp, _ := newLifecycleTestEnv(t)
		m := h.manager()
		childDisp := &lifecycleViewDispatch{}
		winDisp.createFn = func(p *rt.PendingWebview) (rt.DetachedWebview, error) {
			return rt.DetachedWebview{Label: p.Label, Dispatcher: childDisp}, nil
		}
		m.plugins.entries = append(m.plugins.entries, &Plugin{
			Name: "closer",
			WebviewCreated: func(w *Webview) {
				m.OnWindowClose(win.Label())
			},
		})
		_, err := win.AddChild(NewWebviewBuilder("child", tauriutils.DefaultWebviewUrl()), dpi.LogicalPosition{}, dpi.LogicalSize{Width: 50, Height: 50})
		if err == nil {
			t.Fatal("expected error when window closes in WebviewCreated hook")
		}
		if childDisp.closedCount() != 1 {
			t.Fatalf("child dispatcher closed %d times, want 1", childDisp.closedCount())
		}
		if m.GetWebview("child") != nil {
			t.Fatal("child should be unregistered after WebviewCreated close")
		}
	})

	t.Run("event loop ends before queued closure runs", func(t *testing.T) {
		h, win, winDisp, _ := newLifecycleTestEnv(t)
		m := h.manager()
		queued := make(chan struct{}, 1)
		winDisp.runMainFn = func(func()) error {
			queued <- struct{}{}
			return nil
		}
		ref := &countedViewRef{}
		b := NewWebviewBuilder("child", tauriutils.DefaultWebviewUrl()).WithEnvironment(rt.NewNativeRef(ref, nil, ref.Release))
		done := make(chan error, 1)
		go func() {
			_, err := win.AddChild(b, dpi.LogicalPosition{}, dpi.LogicalSize{Width: 50, Height: 50})
			done <- err
		}()
		<-queued
		m.jobs.end()
		select {
		case err := <-done:
			if !errors.Is(err, rt.FailedToSendMessageError{}) {
				t.Fatalf("got err=%v, want FailedToSendMessageError", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("AddChild deadlocked after event loop ended")
		}
		if ref.released != 1 {
			t.Fatalf("native ref released %d times, want 1", ref.released)
		}
	})

	t.Run("nil dispatcher and panic inside main-thread closure", func(t *testing.T) {
		ref := &countedViewRef{}
		b := NewWebviewBuilder("x", tauriutils.DefaultWebviewUrl()).WithEnvironment(rt.NewNativeRef(ref, nil, ref.Release))
		if _, err := (&Window{}).AddChild(b, dpi.LogicalPosition{}, dpi.LogicalSize{Width: 1, Height: 1}); err == nil {
			t.Fatal("expected error for nil window dispatcher")
		}
		if ref.released != 1 {
			t.Fatalf("native ref released %d times, want 1", ref.released)
		}

		_, win, winDisp, _ := newLifecycleTestEnv(t)
		winDisp.createFn = func(*rt.PendingWebview) (rt.DetachedWebview, error) {
			panic("boom")
		}
		winDisp.runMainFn = func(f func()) error {
			defer func() { _ = recover() }()
			f()
			return nil
		}
		ref2 := &countedViewRef{}
		b2 := NewWebviewBuilder("panic-child", tauriutils.DefaultWebviewUrl()).WithEnvironment(rt.NewNativeRef(ref2, nil, ref2.Release))
		_, err := win.AddChild(b2, dpi.LogicalPosition{}, dpi.LogicalSize{Width: 1, Height: 1})
		if !errors.Is(err, rt.FailedToSendMessageError{}) {
			t.Fatalf("panic path got err=%v, want FailedToSendMessageError", err)
		}
		if ref2.released != 1 {
			t.Fatalf("native ref released %d times, want 1", ref2.released)
		}
	})
}

func TestWebviewChildFeature(t *testing.T) {
	guitest.Headless(t, "The app window dispatcher records child bounds in memory.")
	h, win, disp, wp := newLifecycleTestEnv(t)
	main := attachTestChild(t, win, "main", &lifecycleViewDispatch{})
	command := func(name, body, want string) {
		t.Helper()
		handled, result, got := dispatchPlugin(t, wp, main, "plugin:webview|"+name, []byte(body))
		if !handled || !got || result.IsErr != (want != "") || result.IsErr && result.Err.Error() != want {
			t.Fatalf("%s(%s) got %+v, expected %q", name, body, result, want)
		}
	}
	const args = `{"windowLabel":"main","options":{"label":"pane","x":3.5,"y":-4,"width":200,"height":110}}`
	const required = "this feature requires the `unstable` flag on Cargo.toml"
	command("create_webview", "{}", required)
	command("create_webview", args, required)
	command("reparent", `{"window":"absent"}`, "")
	command("reparent", `{"window":"main"}`, "cannot reparent when using a WebviewWindow")
	if len(disp.created) != 0 || main.Window() != win {
		t.Fatal("stable build changed the view hierarchy")
	}
	h.core.context.Unstable = true
	command("create_webview", `{"windowLabel":"missing","options":{}}`, "window not found")
	command("create_webview", `{"windowLabel":"main","options":{}}`, "missing parameter `options.x`")
	command("create_webview", `{"windowLabel":"main","options":{"x":1}}`, "missing parameter `options.y`")
	command("create_webview", args, "")
	child := h.GetWebview("pane")
	if child == nil || child.Window() != win || disp.lastBounds == nil || disp.lastBounds.Position != (dpi.LogicalPosition{X: 3.5, Y: -4}) || disp.lastBounds.Size != (dpi.LogicalSize{Width: 200, Height: 110}) {
		t.Fatalf("child bounds: %+v", disp.lastBounds)
	}
	command("create_webview", args, "a webview with label `pane` already exists")
	if len(disp.created) != 1 || h.GetWebview("pane") != child {
		t.Fatal("duplicate insertion changed the registered view")
	}
	command("webview_close", `{"label":"pane"}`, "")
	if h.GetWebview("pane") != nil || h.GetWebview("main") != main {
		t.Fatal("wrong webview closed")
	}

	// Before 2.6 the label was a separate argument and the builder used
	// a WebviewConfig with required bounds, even for a missing parent.
	h.core.context.TauriCrateVersion = "2.5.0"
	h.core.context.TauriDependencies = map[string]string{"tauri/tauri-utils": "2.4.0"}
	command("create_webview", args, "invalid args `label` for command `create_webview`: command create_webview missing required key label")
	command("create_webview", `{"label":"old","windowLabel":"absent","options":{"x":1,"y":2,"width":3}}`,
		"invalid args `options` for command `create_webview`: missing field `height`")
	// The runtime consumes the pending attributes during creation.
	var a rt.WebviewAttributes
	disp.createFn = func(p *rt.PendingWebview) (rt.DetachedWebview, error) {
		a = p.WebviewAttributes
		return rt.DetachedWebview{Label: p.Label, Dispatcher: &lifecycleViewDispatch{}}, nil
	}
	command("create_webview", `{"label":"old","windowLabel":"main","options":{"label":"other","x":5,"y":6,"width":90,"height":80,"autoResize":true,"dragDropEnabled":null,"focus":false,"javascriptDisabled":true,"allowLinkPreview":false}}`, "")
	if h.GetWebview("old") == nil || h.GetWebview("other") != nil || len(disp.created) != 2 {
		t.Fatal("legacy child did not use the separate label")
	}
	if a.AutoResize || !a.DragDropHandlerEnabled || a.Focus || !a.JavaScriptDisabled || a.AllowLinkPreview {
		t.Fatalf("legacy child attributes: %+v", a)
	}
	if disp.lastBounds == nil || disp.lastBounds.Position != (dpi.LogicalPosition{X: 5, Y: 6}) || disp.lastBounds.Size != (dpi.LogicalSize{Width: 90, Height: 80}) {
		t.Fatalf("legacy child bounds: %+v", disp.lastBounds)
	}
	command("webview_close", `{"label":"old"}`, "")
}
