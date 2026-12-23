// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriruntimewry

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tao"
	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
	jni "github.com/choism4/gouri/internal/port/wry/android"
)

// Only the JVM calls are fakes. Use tao's real selection and lifetime checks.
type activityHost struct {
	a.Native
	a.WindowEnv
	glue    *a.Glue
	globals map[a.Ref]a.Ref
}

func (*activityHost) First()                                    {}
func (*activityHost) Setup(a.ActivityID, a.Ref)                 {}
func (*activityHost) Intent(a.Ref)                              {}
func (*activityHost) Lifecycle(a.ActivityID, string)            {}
func (h *activityHost) WithEnv(f func(a.WindowEnv) error) error { return f(h) }
func (h *activityHost) Global(r a.Ref) (a.Ref, error) {
	n := a.Ref(1)
	for h.globals[n] != 0 {
		n++
	}
	h.globals[n] = r
	return n, nil
}
func (h *activityHost) DeleteGlobal(n a.Ref) {
	if h.globals[n] == 0 {
		panic("double release")
	}
	delete(h.globals, n)
}
func (h *activityHost) Local(n a.Ref) (a.Ref, error) {
	if h.globals[n] == 0 {
		panic("stale global")
	}
	return h.globals[n] + 100, nil
}
func (h *activityHost) AppClass(r a.Ref, name string) (a.Ref, error) {
	if r != 110 || name != "org.example.Child" {
		return 0, errors.New("wrong parent or class")
	}
	return 7, nil
}
func (h *activityHost) StartActivity(r, cls a.Ref) (a.ActivityID, error) {
	if r != 110 || cls != 7 {
		return 0, errors.New("wrong launch")
	}
	return 2, h.glue.OnCreate(h, 2, "Child", 1, 20, 21, 0)
}

type frame struct {
	jni.Env
	host *activityHost
}

func (e frame) TaoEnv() a.Env { return e.host }
func (frame) AppClass(r jni.Ref, s string) (jni.Ref, error) {
	if r != 12 || s != "org.example.Plugin" {
		return 0, errors.New("ClassNotFoundException")
	}
	return 43, nil
}
func TestActivityLifetime(t *testing.T) {
	h := &activityHost{globals: make(map[a.Ref]a.Ref)}
	h.glue = a.New("org.example", h)
	b := a.Backend{Native: h, Glue: h.glue}
	sys := &androidSystem{backend: &b}
	create := func(r a.Ref) {
		if err := h.glue.OnCreate(h, 1, "Main", 1, r, r+1, 0); err != nil {
			t.Fatal(err)
		}
	}
	create(10)
	open := func(builder rt.WindowBuilder, name string) jni.WindowHandle {
		attrs := sys.BuilderAttributes(builder.(WindowBuilderWrapper).inner.Platform)
		raw, err := sys.Windows().NewWindow(nil, tao.WindowAttributes{}, attrs)
		if err != nil {
			t.Fatal(err)
		}
		w := tao.WrapWindow(raw)
		t.Cleanup(func() {
			if err := w.Close(); err != nil {
				t.Error(err)
			}
		})
		if sys.ActivityName(w) != name {
			t.Fatal(sys.ActivityName(w))
		}
		handle, err := sys.WindowHandle(w)
		if err != nil {
			t.Fatal(err)
		}
		return handle.(jni.WindowHandle)
	}
	factory := Type{System: sys}
	parent := open(factory.NewWindowBuilder(), "Main")
	builder := factory.NewWindowBuilder().ActivityName("Child").CreatedByActivityName("Main")
	attrs := sys.BuilderAttributes(builder.(WindowBuilderWrapper).inner.Platform).(a.PlatformSpecificWindowBuilderAttributes)
	if attrs.CreatedByActivityName == nil || *attrs.CreatedByActivityName != "Main" {
		t.Fatal("missing launch parent")
	}
	child := open(builder, "Child")
	check := func(handle jni.WindowHandle, want jni.Ref) {
		if got, err := handle(frame{host: h}); err != nil || got != want {
			t.Fatalf("manager %d, %v, want %d", got, err, want)
		}
	}
	check(parent, 111)
	check(child, 121)
	h.glue.OnDestroy(h, 1, true)
	create(30)
	check(parent, 131)
	check(child, 121)
	h.glue.OnDestroy(h, 1, false)
	create(40)
	if _, err := parent(frame{host: h}); !errors.Is(err, a.ErrNoAvailableActivity) {
		t.Fatal("accepted recycled ID", err)
	}
	check(child, 121)
	h.glue.OnDestroy(h, 1, false)
	h.glue.OnDestroy(h, 2, false)
	if len(h.globals) != 1 {
		t.Fatal("expected only application", h.globals)
	}
}
func TestBorrowedContext(t *testing.T) {
	sys := &androidSystem{}
	c := sys.CreationContext(jni.Context{Env: frame{}, Activity: 12, WebView: 23})
	if c.Env != (frame{}) || c.Activity != jni.Ref(12) || c.Webview != jni.Ref(23) {
		t.Fatal(c)
	}
	if got, err := sys.FindClass(c.Env, c.Activity, "org/example/Plugin"); err != nil || got != jni.Ref(43) {
		t.Fatal(got, err)
	}
	if got, err := sys.FindClass(c.Env, c.Activity, "missing"); got != nil || err == nil || err.Error() != "ClassNotFoundException" {
		t.Fatal(got, err)
	}
	if _, err := sys.FindClass(nil, nil, "missing"); err == nil {
		t.Fatal("missing activity")
	}
}

// UI local frames are synchronous here. The pipe's own tests exercise
// the queued path and the cancellation of work during shutdown.
type uiFrame struct {
	jni.Env
	next  jni.Ref
	refs  map[jni.Ref]jni.Ref
	depth int
	wake  chan struct{}
	host  *activityHost
}

func (u *uiFrame) WithEnv(f func(jni.Env) error) error {
	u.depth++
	defer func() { u.depth-- }()
	return f(u)
}
func (*uiFrame) OnUI() bool { return true }
func (u *uiFrame) Wake() error {
	if u.wake != nil {
		u.wake <- struct{}{}
	}
	return nil
}
func (u *uiFrame) TaoEnv() a.Env { return u.host }
func (u *uiFrame) Global(r jni.Ref) (jni.Ref, error) {
	n := jni.Ref(1)
	for u.refs[n] != 0 {
		n++
	}
	u.refs[n] = r
	return n, nil
}
func (u *uiFrame) Local(r jni.Ref) (jni.Ref, error) {
	if u.refs[r] == 0 {
		panic("expired")
	}
	return u.refs[r], nil
}
func (u *uiFrame) DeleteGlobal(r jni.Ref) {
	if u.refs[r] == 0 {
		panic("double delete")
	}
	delete(u.refs, r)
}
func (*uiFrame) AppClass(jni.Ref, string) (jni.Ref, error)          { return 80, nil }
func (*uiFrame) String(string) (jni.Ref, error)                     { return 81, nil }
func (*uiFrame) Strings([]string) (jni.Ref, error)                  { return 82, nil }
func (u *uiFrame) New(jni.Ref, string, ...jni.Ref) (jni.Ref, error) { u.next++; return u.next, nil }
func (*uiFrame) Call(r jni.Ref, method, _ string, args ...jni.Arg) (jni.Value, error) {
	var v jni.Value
	switch method {
	case "getId":
		v.Int = int32(r % 10)
	case "getWindowManager":
		v.Object = r + 100
	case "equals":
		if r == args[0].Object {
			v.Int = 1
		}
	case "getSettings":
		v.Object = 50
	}
	return v, nil
}
func TestPluginHandle(t *testing.T) {
	u := &uiFrame{refs: map[jni.Ref]jni.Ref{}, next: 1000}
	p := jni.NewMainPipe(u, "org.example", false)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	defer p.Shutdown(u)
	must(p.AndroidSetup(u, 11))
	sys := &androidSystem{pipe: p}
	check := func(activity, view any) {
		called := false
		sys.RunOnAndroidContext(func(env, a, v any) {
			if called || env != u || a != activity || v != view || u.depth == 0 {
				t.Fatalf("context %v %v, depth %d", a, v, u.depth)
			}
			called = true
		})
		if !called {
			t.Fatal("UI thread waited for its own queue")
		}
	}
	check(jni.Ref(11), nil)
	manager := jni.WindowHandle(func(jni.Env) (jni.Ref, error) { return 111, nil })
	var created []jni.Context
	v, err := wry.NewWebViewBuilder().OnWebViewCreated(func(raw any) error {
		created = append(created, raw.(jni.Context))
		return nil
	}).BuildWith(p, manager)
	must(err)
	must(p.Recv())
	if len(created) != 1 {
		t.Fatal(created)
	}
	check(jni.Ref(11), created[0].WebView)
	platform, release := sys.Webview(nil, v)
	if release != nil {
		t.Fatal("unexpected owned JNI reference")
	}
	handle := platform.(jni.JniHandle)
	must(p.Destroy(1, "", true))
	var got jni.Context
	must(handle.Exec(func(c jni.Context) { got = c }))
	must(p.AndroidSetup(u, 21))
	must(p.Recv())
	if len(created) != 2 || got != created[1] || got.Activity != 21 || got.WebView == 0 || got.WebView == created[0].WebView {
		t.Fatal(created, got)
	}
	check(jni.Ref(21), got.WebView)
	must(p.Destroy(1, "", false))
	must(p.Recv())
	if err := handle.Exec(func(jni.Context) { t.Fatal("late callback") }); !errors.Is(err, jni.ErrGone) {
		t.Fatal(err)
	}
	must(v.Close())
	callbacks := 0
	sys.RunOnAndroidContext(func(env, activity, view any) {
		callbacks++
		if env != nil || activity != nil || view != nil {
			t.Fatal("retired activity exposed")
		}
	})
	if callbacks != 1 {
		t.Fatal("missing registration completion")
	}
	if len(u.refs) != 0 {
		t.Fatal(u.refs)
	}
}

// The looper and JNI calls are fakes. Type.New, webview creation, the
// runtime message dispatch and the last-window exit path all run here.
type fixtureLooper struct {
	*activityHost
	records []a.Kind
	owner   bool
	closes  int
}

func (*fixtureLooper) Attach() error { return nil }
func (l *fixtureLooper) Owner() bool { return l.owner }
func (l *fixtureLooper) Poll(d time.Duration) (int, error) {
	if len(l.records) > 0 {
		return a.PipeIdent, nil
	}
	if d != 0 {
		return 0, errors.New("wait after destroy")
	}
	return -1, nil
}
func (l *fixtureLooper) Read() (a.Record, error) {
	k := l.records[0]
	l.records = l.records[1:]
	return a.Record{ID: 1, Kind: k}, nil
}
func (l *fixtureLooper) Close() error { l.closes++; return nil }

func newAndroidFixture(t *testing.T) (Type, *Wry, *fixtureLooper, *uiFrame, *jni.MainPipe) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	h := &activityHost{globals: map[a.Ref]a.Ref{}}
	h.glue = a.New("org.example", h)
	must(h.glue.OnCreate(h, 1, "Main", 1, 11, 11, 0))
	t.Cleanup(func() {
		h.glue.OnDestroy(h, 1, false)
		if len(h.globals) != 1 {
			t.Error("expected only the application", h.globals)
		}
	})
	l := &fixtureLooper{activityHost: h, records: []a.Kind{a.Started, a.Pause, a.Resume, a.Destroyed}}
	b := &a.Backend{Native: l, Glue: h.glue, Events: &a.Events{}}
	loop, err := b.Attach()
	must(err)
	ui := &uiFrame{host: h, refs: map[jni.Ref]jni.Ref{}, next: 1000, wake: make(chan struct{}, 5)}
	pipe := jni.NewMainPipe(ui, "org.example", false)
	t.Cleanup(func() {
		pipe.Shutdown(ui)
		if len(ui.refs) != 0 {
			t.Error("JNI globals after shutdown", ui.refs)
		}
	})
	must(pipe.AndroidSetup(ui, 11))
	sys := &androidSystem{backend: b, attached: loop, pipe: pipe, thread: func() uint64 { return 10 }}
	if _, err := sys.NewEventLoop(EventLoopOptions{}); !errors.Is(err, a.ErrWrongThread) {
		t.Fatal(err)
	}
	l.owner = true
	factory := Type{System: sys}
	version := make(chan error, 1)
	go func() { <-ui.wake; version <- pipe.Recv() }()
	app, err := factory.New(rt.RuntimeInitArgs{})
	must(err)
	t.Cleanup(app.Close)
	must(<-version)
	if _, err := sys.NewEventLoop(EventLoopOptions{}); err == nil {
		t.Fatal("second loop")
	}
	return factory, app.(*Wry), l, ui, pipe
}

// Android Window.Close itself is a no-op. Observe its invocation while
// unwinding before the runtime has transferred ownership to its store.
type observedAndroidSystem struct {
	System
	drops int
}

func (s *observedAndroidSystem) Windows() tao.PlatformWindowBackend { return s }
func (s *observedAndroidSystem) NewWindow(target tao.PlatformEventLoopWindowTarget, attrs tao.WindowAttributes, platform tao.PlatformSpecificWindowBuilderAttributes) (tao.PlatformWindow, error) {
	window, err := s.System.Windows().NewWindow(target, attrs, platform)
	if err != nil {
		return nil, err
	}
	return &observedAndroidWindow{window, s}, nil
}

type observedAndroidWindow struct {
	tao.PlatformWindow
	owner *observedAndroidSystem
}

func (w *observedAndroidWindow) Close() { w.owner.drops++; w.PlatformWindow.Close() }

func TestAndroidWindowCreationInterrupted(t *testing.T) {
	guitest.Headless(t, "fake activity and JNI pipe, no native calls")
	for _, reason := range []string{"close", "close with webview", "panic with webview"} {
		t.Run(reason, func(t *testing.T) {
			factory, app, l, ui, pipe := newAndroidFixture(t)
			observed := &observedAndroidSystem{System: app.context.system}
			if reason == "panic with webview" {
				app.context.system = observed
			}
			pending, err := rt.NewPendingWindow(factory.NewWindowBuilder(), "main")
			if err != nil {
				t.Fatal(err)
			}
			if reason != "close" {
				pending.Webview, err = rt.NewPendingWebview(rt.WebviewAttributes{}, "main")
				if err != nil {
					t.Fatal(err)
				}
				pending.Webview.URL = "about:blank"
				pending.Webview.OnWebviewCreated = func(rt.CreationContext) error { t.Fatal("created view after interrupted window"); return nil }
			}
			hit := false
			var caught any
			func() {
				defer func() { caught = recover() }()
				_, err = app.CreateWindow(pending, func(rt.RawWindow) {
					hit = true
					if reason == "panic with webview" {
						panic("hook")
					}
					app.Close()
					if l.closes != 0 {
						t.Error("loop ended inside hook")
					}
				})
			}()
			if !hit || (reason == "panic with webview" && caught != "hook") || (reason != "panic with webview" && (caught != nil || err != nil)) {
				t.Errorf("hook=%v panic=%v error=%v", hit, caught, err)
			}
			if reason == "panic with webview" && observed.drops != 1 {
				t.Error("window drops on unwind", observed.drops)
			}
			// WindowIDMap keeps historical IDs. The live store owns windows.
			if len(app.context.mainThread.windows.ids()) != 0 {
				t.Error("window still owned")
			}
			app.Close()
			if l.closes != 1 {
				t.Error("loop close count", l.closes)
			}
			// The activity belongs to Android and remains available. Only
			// its two proxy references may survive until onDestroy.
			if id, _, ok := l.glue.NextAvailableActivity(); !ok || id != 1 {
				t.Error("lost activity")
			}
			// Wry queues create and remove on a different thread. Drain
			// both before checking globals and pending construction.
			select {
			case <-ui.wake:
			default:
			}
			if err := pipe.Recv(); err != nil {
				t.Fatal(err)
			}
			if len(ui.wake) != 0 || len(ui.refs) != 2 || ui.next != 1000 {
				t.Error("unexpected work or view globals", len(ui.wake), ui.refs)
			}
		})
	}
}

func TestAndroidRuntimeLifecycle(t *testing.T) {
	guitest.Headless(t, "in-memory event pipe, activity and webview with no native calls")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	factory, app, l, ui, pipe := newAndroidFixture(t)
	pending, err := rt.NewPendingWindow(factory.NewWindowBuilder(), "main")
	must(err)
	pending.Webview, err = rt.NewPendingWebview(rt.WebviewAttributes{UseHTTPSScheme: true}, "main")
	must(err)
	pending.Webview.URL = "about:blank"
	pending.Webview.UriSchemeProtocols["tauri"] = func(string, http.Request[[]byte], func(http.Response[[]byte])) {}
	var sender rt.CommittedSender
	pending.Webview.IpcHandler = func(_ rt.DetachedWebview, r http.Request[string]) {
		sender, _ = http.GetExtension[rt.CommittedSender](r.Extensions)
	}
	var created rt.CreationContext
	pending.Webview.OnWebviewCreated = func(c rt.CreationContext) error { created = c; return nil }
	win, err := app.CreateWindow(pending, nil)
	must(err)
	must(pipe.Recv())
	if created.Activity != jni.Ref(11) || created.Env != ui || created.Webview == nil {
		t.Fatal(created)
	}
	const origin = "https://tauri.localhost"
	const document = origin + "/folder?q=2#top"
	const spoof = `{"url":"https://example.org/","label":"other","mainFrame":true}`
	if pipe.IPC("1", document, spoof, origin, false) || pipe.IPC("1", document, spoof, "https://example.org", true) || sender.URL != "" {
		t.Fatal("untrusted frame")
	}
	if !pipe.IPC("1", document, spoof, origin, true) || sender.URL != document || sender.Label != "main" || sender.FrameUnknown || !sender.MainFrame {
		t.Fatal(sender)
	}
	t.Run("Back to cached document", func(t *testing.T) {
		// The provider reports a different page and then the restored
		// history entry. No initialization script or ready event reruns.
		const away = origin + "/away"
		if !pipe.IPC("1", away, spoof, origin, true) || sender.URL != away {
			t.Fatal(sender)
		}
		sender = rt.CommittedSender{}
		if pipe.IPC("1", document, spoof, origin, false) || pipe.IPC("1", document, spoof, "https://away.example", true) || sender.URL != "" {
			t.Fatal("untrusted sender after Back")
		}
		if !pipe.IPC("1", document, spoof, origin, true) || sender.URL != document || sender.Label != "main" || !sender.MainFrame || sender.FrameUnknown {
			t.Fatal(sender)
		}
	})
	name, err := win.Dispatcher.ActivityName()
	must(err)
	if name != "Main" {
		t.Fatal(name)
	}
	var handle any
	must(win.Webview.Webview.Dispatcher.WithWebview(func(value any) { handle = value }))
	if _, ok := handle.(jni.JniHandle); !ok {
		t.Fatalf("wrong handle %T", handle)
	}
	var got []string
	code, err := app.RunReturn(func(event rt.RunEvent) {
		switch e := event.(type) {
		case rt.RunEventReady:
			got = append(got, "ready")
		case rt.RunEventWindowEvent:
			switch e.Event.(type) {
			case rt.WindowEventSuspended:
				got = append(got, "pause")
			case rt.WindowEventResumed:
				got = append(got, "resume")
			case rt.WindowEventDestroyed:
				got = append(got, "destroy")
			}
		case rt.RunEventSceneRequested:
			t.Fatal("iOS only")
		case rt.RunEventExitRequested:
			got = append(got, "request")
		case rt.RunEventExit:
			got = append(got, "exit")
		}
	})
	must(err)
	if code != 0 || l.closes != 1 || !slices.Equal(got, []string{"ready", "pause", "resume", "destroy", "request", "exit"}) {
		t.Fatal(code, l.closes, got)
	}
	must(pipe.Recv())
}

// Document negotiation belongs to the manager. Preserve the first message,
// lifecycle notifications and headers verbatim even on a large delayed reply.
func TestAndroidDocumentTransport(t *testing.T) {
	guitest.Headless(t, "fakeSystem and in-memory protocol handlers")
	s := newFakeSystem(OSAndroid)
	r := newRuntime(t, s)
	p := pendingWindow(t, s, "main", true)
	const page = "http://tauri.localhost/path"
	const value = "0123456789abcdef0123456789abcdef"
	const first = "opaque-prefix" + value + ":" + page
	var events []string
	p.Webview.IpcHandler = func(_ rt.DetachedWebview, req http.Request[string]) {
		sender, ok := http.GetExtension[rt.CommittedSender](req.Extensions)
		if !ok || sender.Label != "main" || sender.URL != page || !sender.MainFrame || sender.FrameUnknown {
			t.Fatal(sender)
		}
		events = append(events, req.Body)
	}
	p.Webview.OnPageLoadHandler = func(u *url.URL, e rt.PageLoadEvent) {
		if u.String() != page || e != rt.PageLoadEventStarted {
			t.Fatal(u, e)
		}
		events = append(events, "started")
	}
	var reply func(http.Response[[]byte])
	p.Webview.UriSchemeProtocols["ipc"] = func(label string, req http.Request[[]byte], respond func(http.Response[[]byte])) {
		if _, ok := http.GetExtension[rt.CommittedSender](req.Extensions); ok || label != "main" {
			t.Fatal(label, ok)
		}
		if h, ok := req.Headers.GetStr("gouri-document"); !ok || string(h.Bytes()) != value {
			t.Fatal("lost document header")
		}
		reply = respond
	}
	if _, err := r.CreateWindow(p, nil); err != nil {
		t.Fatal(err)
	}
	a := s.webviews[0].attributes
	load, err := http.BuildRequest(http.NewRequestBuilder().URI("ipc://localhost/fetch").Header("Gouri-Document", value), []byte{})
	if err != nil {
		t.Fatal(err)
	}
	size := 0
	a.CustomProtocols["ipc"]("main", load, wry.NewRequestAsyncResponder(func(res http.Response[[]byte]) { size = len(res.Body) }))
	for _, main := range []bool{false, true} {
		msg := http.NewRequest(first)
		msg.Extensions.Insert(jni.CommittedDocument{URL: page, MainFrame: main})
		a.IPCHandler(msg)
	}
	a.OnPageLoadHandler(wry.PageLoadStarted, page)
	if reply == nil || size != 0 || !slices.Equal(events, []string{first, "started"}) {
		t.Fatal(events, size)
	}
	reply(http.NewResponse(make([]byte, 8192)))
	if size != 8192 {
		t.Fatal(size)
	}
}
