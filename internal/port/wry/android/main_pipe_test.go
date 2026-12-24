package android

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/wry"
)

// Globals and local objects have deliberately different values. Allocate
// the lowest free global each time, including across activity ID reuse.
type fake struct {
	globals      map[Ref]Ref
	used         map[Ref]int
	names        map[Ref]string
	next         Ref
	trace        []string
	evalID       int32
	fail         string
	ui           bool
	wakes        chan struct{}
	constructors []string
}

func newFake(t *testing.T) (*fake, *MainPipe) {
	f := &fake{globals: map[Ref]Ref{}, used: map[Ref]int{}, names: map[Ref]string{}, next: 1000, ui: true, wakes: make(chan struct{}, 100)}
	p := NewMainPipe(f, "org.example", true)
	t.Cleanup(func() {
		if len(f.globals) != 0 || len(p.evals) != 0 || len(p.proxies) != 0 {
			t.Errorf("leaked globals %v, evaluations %v, proxies %v", f.globals, p.evals, p.proxies)
		}
	})
	return f, p
}
func (f *fake) mark(name string) error {
	f.trace = append(f.trace, name)
	if f.fail == name {
		return errors.New(name)
	}
	return nil
}
func (f *fake) WithEnv(run func(Env) error) error { return run(f) }
func (f *fake) OnUI() bool                        { return f.ui }
func (f *fake) Wake() error                       { f.wakes <- struct{}{}; return nil }
func (f *fake) Global(r Ref) (Ref, error) {
	if err := f.mark(fmt.Sprint("global ", r)); err != nil {
		return 0, err
	}
	h := Ref(1)
	for f.globals[h] != 0 {
		h++
	}
	f.globals[h] = r
	f.used[h]++
	return h, nil
}
func (f *fake) DeleteGlobal(h Ref) {
	if f.globals[h] == 0 {
		panic("double global release")
	}
	f.mark(fmt.Sprint("release ", f.globals[h]))
	delete(f.globals, h)
}
func (f *fake) Local(h Ref) (Ref, error) {
	r := f.globals[h]
	if r == 0 {
		panic("use after release")
	}
	return r, nil
}
func (f *fake) AppClass(a Ref, name string) (Ref, error) {
	f.next++
	f.names[f.next] = name
	return f.next, f.mark("class " + name)
}
func (f *fake) String(s string) (Ref, error) {
	f.next++
	f.names[f.next] = s
	return f.next, f.mark("string " + s)
}
func (f *fake) Strings(s []string) (Ref, error) {
	f.next++
	return f.next, f.mark("scripts " + strings.Join(s, ","))
}
func (f *fake) Headers(h map[string]string) (Ref, error) {
	f.next++
	return f.next, f.mark(fmt.Sprint(h))
}
func (f *fake) New(c Ref, sig string, args ...Ref) (Ref, error) {
	f.next++
	f.names[f.next] = f.names[c]
	f.constructors = append(f.constructors, fmt.Sprint(f.names[c], sig, args))
	return f.next, f.mark("new " + f.names[c])
}
func (f *fake) Debugging(_ Ref, b bool) error { return f.mark(fmt.Sprint("debug ", b)) }
func (f *fake) Call(o Ref, method, sig string, args ...Arg) (Value, error) {
	var v Value
	switch method {
	case "getId":
		v.Int = int32(o % 100)
	case "getWindowManager":
		v.Object = o + 500
	case "equals":
		if o == args[0].Object {
			v.Int = 1
		}
	case "getSettings":
		v.Object = 800
	case "evalScript":
		f.evalID = args[0].Int
	case "setBackgroundColor", "setJavaScriptEnabled", "setMediaPlaybackRequiresUserGesture":
		method += fmt.Sprint(" ", args[0].Int)
	case "getVersion":
		v.Text = fmt.Sprint("version ", o)
	case "getUrl":
		v.Text = "https://example.org"
	case "getCookies":
		v.Text = "a=b; bad; c=d=e"
	case "canGoForward":
		v.Int = 1
	}
	return v, f.mark(method)
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func (f *fake) create(t *testing.T, p *MainPipe, a Ref, attrs wry.WebViewAttributes, pl wry.PlatformSpecificWebViewAttributes) *InnerWebView {
	t.Helper()
	must(t, p.AndroidSetup(f, a))
	h := WindowHandle(func(Env) (Ref, error) { return a + 500, nil })
	v, err := p.NewAsChild(h, &attrs, &pl)
	must(t, err)
	must(t, p.Recv())
	return v.(*InnerWebView)
}
func (f *fake) empty(t *testing.T, p *MainPipe, id ActivityID) {
	t.Helper()
	must(t, p.Destroy(id, "", false))
	must(t, p.Recv())
}
func TestConstructionOrder(t *testing.T) {
	f, p := newFake(t)
	a := wry.NewWebViewAttributes(true)
	url, html, ua := "demo://app/", "ignored", "agent"
	a.UserAgent = &ua
	a.URL = &url
	a.HTML = &html
	a.CustomProtocols["demo"] = nil
	a.InitializationScripts = []wry.InitializationScript{{Script: "a"}, {Script: "b", ForMainFrameOnly: true}}
	a.JavaScriptDisabled = true
	a.Transparent = true
	a.BackgroundColor = &wry.RGBA{R: 42}
	a.Headers = wry.NewHeaderMap()
	pl := wry.PlatformSpecificWebViewAttributes{UseHTTPS: true, OnWebViewCreated: func(c any) error {
		ctx := c.(Context)
		if ctx.Activity != 101 || ctx.WebView == 0 || len(f.globals) != 2 {
			t.Fatal(ctx)
		}
		f.mark("hook")
		return errors.New("ignored")
	}}
	v := f.create(t, p, 101, a, pl)
	want := []string{"getId", "getWindowManager", "global 101", "global 601", "equals", "scripts a,b", "string 1", "class org.example.RustWebView", "new org.example.RustWebView", "getSettings", "setMediaPlaybackRequiresUserGesture 0", "string agent", "setUserAgentString", "setJavaScriptEnabled 0", "setWebView", "string https://demo.app/", "map[]", "loadUrlMainThread", "debug true", "setBackgroundColor 0", "class org.example.RustWebViewClient", "new org.example.RustWebViewClient", "setWebViewClient", "class org.example.RustWebChromeClient", "new org.example.RustWebChromeClient", "setWebChromeClient", "class org.example.Ipc", "new org.example.Ipc", "setContentView", "hook", "global 1004"}
	if !slices.Equal(f.trace, want) {
		t.Fatalf("got %q, want %q", f.trace, want)
	}
	if !slices.Equal(f.constructors, []string{
		"org.example.RustWebView(Landroid/content/Context;[Ljava/lang/String;Ljava/lang/String;)V[101 1001 1002]",
		"org.example.RustWebViewClient(Lorg/example/RustWebView;Landroid/content/Context;)V[1004 101]",
		"org.example.RustWebChromeClient(Lorg/example/WryActivity;Ljava/lang/String;)V[101 1002]",
		"org.example.Ipc(Lorg/example/RustWebView;Lorg/example/RustWebViewClient;)V[1004 1009]",
	}) {
		t.Fatal(f.constructors)
	}
	must(t, v.SetBackgroundColor(wry.RGBA{A: 1, R: 2, G: 3, B: 4}))
	must(t, p.Recv())
	if got := f.trace[len(f.trace)-1]; got != "setBackgroundColor 16909060" {
		t.Fatal(got)
	}
	if v.ID() != "1" {
		t.Fatal(v.ID())
	}
	f.empty(t, p, 1)
}

func TestIndependentRemovalAndLateResults(t *testing.T) {
	f, p := newFake(t)
	a := wry.NewWebViewAttributes(false)
	pl := wry.DefaultPlatformSpecificWebViewAttributes()
	v := f.create(t, p, 101, a, pl)
	u := f.create(t, p, 102, a, pl)
	if len(f.globals) != 6 {
		t.Fatal(f.globals)
	}
	var got string
	must(t, v.Eval("1", func(string) { t.Fatal("stale result delivered") }))
	must(t, p.Recv())
	late := f.evalID
	must(t, u.Eval("2", func(s string) { got = s }))
	must(t, p.Recv())
	live := f.evalID
	must(t, v.Close())
	must(t, p.Recv())
	if len(f.globals) != 5 || len(p.evals) != 1 {
		t.Fatal(f.globals, p.evals)
	}
	f.empty(t, p, 1)
	if len(f.globals) != 3 {
		t.Fatal(f.globals)
	}
	a.ID = &v.id
	replacement := f.create(t, p, 201, a, pl)
	if f.used[3] != 2 {
		t.Fatal("handle was not reused")
	}
	if p.CompleteEval(v.ID(), late, "stale") || p.CompleteEval(v.ID(), live, "wrong") {
		t.Fatal("accepted stale result")
	}
	if !p.CompleteEval(u.ID(), live, "ok") || got != "ok" || p.CompleteEval(u.ID(), live, "twice") {
		t.Fatal(got)
	}
	must(t, v.Close())
	must(t, p.Recv())
	if p.proxies[1].view != replacement {
		t.Fatal("stale removal")
	}
	f.empty(t, p, 2)
	if len(f.globals) != 3 {
		t.Fatal(f.globals)
	}
	f.empty(t, p, 1)
}
func TestRotationWorkerAndShutdown(t *testing.T) {
	f, p := newFake(t)
	html := "page"
	v := f.create(t, p, 101, wry.WebViewAttributes{HTML: &html}, wry.PlatformSpecificWebViewAttributes{})
	must(t, v.Eval("old", func(string) { t.Fatal("old instance completed") }))
	must(t, p.Recv())
	old := f.evalID
	must(t, p.Destroy(1, v.ID(), true))
	must(t, p.Recv())
	if len(f.globals) != 3 {
		t.Fatal("released before replacement")
	}
	must(t, p.AndroidSetup(f, 201))
	if p.CompleteEval(v.ID(), old, "late") {
		t.Fatal("accepted old result")
	}
	done := make(chan error, 1)
	go func() {
		done <- v.Handle().(JniHandle).Exec(func(ctx Context) {
			if ctx.Activity != 201 || ctx.WebView != f.globals[p.proxies[1].webview] {
				t.Error("wrong instance", ctx)
			}
			f.mark("worker")
		})
	}()
	must(t, <-done)
	must(t, p.Recv())
	if len(f.globals) != 3 || f.trace[len(f.trace)-1] != "worker" || strings.Count(strings.Join(f.trace, " "), "loadHTMLMainThread") != 2 {
		t.Fatal(f.trace, f.globals)
	}
	must(t, v.Eval("pending", nil))
	must(t, p.Recv())
	p.Shutdown(f)
	p.Shutdown(f)
	if !errors.Is(v.Reload(), ErrGone) {
		t.Fatal("sent after shutdown")
	}
}
func TestRollbackAndReentrantRemoval(t *testing.T) {
	f, p := newFake(t)
	f.fail = "global 601"
	if p.AndroidSetup(f, 101) == nil || len(f.globals) != 0 {
		t.Fatal("partial proxy")
	}
	f.fail = ""
	f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{OnWebViewCreated: func(any) error {
		f.empty(t, p, 1)
		return nil
	}})
}
func TestQueueAndDispatch(t *testing.T) {
	f, p := newFake(t)
	for i := 0; i < 8; i++ {
		must(t, p.Dispatch(func(c Context) {
			if c.Activity != 0 || c.WebView != 0 {
				t.Fatal(c)
			}
		}))
	}
	if err := p.Dispatch(nil); !errors.Is(err, ErrQueueFull) {
		t.Fatal(err)
	}
	must(t, p.Recv())
	if len(f.wakes) != 1 {
		t.Fatal("wake count")
	}
	p.timeout = time.Millisecond
	v := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	if _, err := v.URL(); err == nil {
		t.Fatal("expected timeout")
	}
	must(t, p.Recv())
	f.empty(t, p, 1)
}

func TestQueriesAndWorkerDispatch(t *testing.T) {
	f, p := newFake(t)
	v := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	for len(f.wakes) > 0 {
		<-f.wakes
	}
	done := make(chan error, 1)
	go func() {
		version, err := p.WebViewVersion()
		if err != nil || version != "version 101" {
			done <- fmt.Errorf("version %q %v", version, err)
			return
		}
		location, err := v.URL()
		if err != nil || location != "https://example.org" {
			done <- fmt.Errorf("url %q %v", location, err)
			return
		}
		cookies, err := v.CookiesForURL(location)
		if err != nil || len(cookies) != 2 || cookies[1].Value != "d=e" {
			done <- fmt.Errorf("cookies %v %v", cookies, err)
			return
		}
		forward, err := v.CanGoForward()
		if err != nil || !forward {
			done <- fmt.Errorf("forward %v %v", forward, err)
			return
		}
		back, err := v.CanGoBack()
		if err != nil || back {
			done <- fmt.Errorf("back %v %v", back, err)
			return
		}
		done <- nil
	}()
	for {
		select {
		case <-f.wakes:
			must(t, p.Recv())
		case err := <-done:
			must(t, err)
			must(t, v.LoadURL("https://example.org"))
			must(t, v.LoadHTML("local"))
			must(t, v.GoForward())
			must(t, v.GoBack())
			must(t, v.Reload())
			must(t, v.ClearAllBrowsingData())
			must(t, p.Recv())
			want := []string{"string https://example.org", "loadUrl", "string local", "loadHTMLMainThread", "goForward", "goBack", "reload", "clearAllBrowsingData"}
			if !slices.Equal(f.trace[len(f.trace)-len(want):], want) {
				t.Fatal(f.trace)
			}
			f.empty(t, p, 1)
			return
		case <-time.After(time.Second):
			t.Fatal("worker blocked")
		}
	}
}

func TestBindingsAndRequestDuringRotation(t *testing.T) {
	f, p := newFake(t)
	a := wry.NewWebViewAttributes(false)
	domain := "example.org"
	ready := make(chan *wry.RequestAsyncResponder, 1)
	a.CustomProtocols["demo"] = func(id wry.WebViewID, req wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
		if req.URI.String() != "demo://host/page" {
			t.Errorf("request %s", req.URI.String())
		}
		ready <- responder
	}
	v := f.create(t, p, 101, a, wry.PlatformSpecificWebViewAttributes{AssetLoaderDomain: &domain})
	b, ok := p.Bindings(v.ID())
	if !ok || b.View != v || *b.AssetDomain != domain {
		t.Fatal(b)
	}
	uri, err := porthttp.ParseURI("http://demo.host/page")
	must(t, err)
	done := make(chan bool, 1)
	go func() { _, ok := v.Request(wry.Request[[]byte]{URI: uri}, true, nil); done <- ok }()
	select {
	case responder := <-ready:
		must(t, p.AndroidSetup(f, 201))
		must(t, p.Recv())
		responder.Respond(wry.Response[[]byte]{})
		if <-done {
			t.Fatal("old response accepted")
		}
	case <-time.After(time.Second):
		t.Fatal("protocol not matched")
	}
	f.empty(t, p, 1)
	if _, ok = p.Bindings(v.ID()); ok {
		t.Fatal("handler retained")
	}
}
func TestFailedEvalAndStaleHandle(t *testing.T) {
	f, p := newFake(t)
	v := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	f.fail = "evalScript"
	must(t, v.Eval("throw", nil))
	if p.Recv() == nil || len(p.evals) != 0 {
		t.Fatal("failed evaluation retained")
	}
	f.fail = ""
	f.empty(t, p, 1)
	f.create(t, p, 201, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	if err := wry.NewWebView(v).Handle().(JniHandle).Exec(func(Context) { t.Fatal("crossed into another view") }); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	must(t, p.Recv())
	f.empty(t, p, 1)
}

func TestRecycledIDBeforeDestroyRead(t *testing.T) {
	f, p := newFake(t)
	v := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	must(t, v.Eval("old", func(string) { t.Fatal("stale") }))
	must(t, p.Recv())
	must(t, p.Destroy(1, v.id, false))
	if p.CompleteEval(v.id, f.evalID, "stale") {
		t.Fatal("retiring callback")
	}
	must(t, p.AndroidSetup(f, 201))
	must(t, p.Recv())
	if len(f.globals) != 2 || p.proxies[1].view != nil {
		t.Fatal("inherited old webview")
	}
	f.empty(t, p, 1)
}

func TestWorkerInRotationGap(t *testing.T) {
	f, p := newFake(t)
	v := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	must(t, p.Destroy(1, v.id, true))
	must(t, p.Recv())
	ran := false
	worker := make(chan error, 1)
	go func() {
		worker <- v.Handle().(JniHandle).Exec(func(c Context) {
			ran = true
			if c.Activity != 201 || c.WebView != f.globals[p.proxies[1].webview] {
				t.Error("paired a replaced activity with the old view")
			}
		})
	}()
	must(t, <-worker)
	must(t, v.LoadURL("https://example.org/new"))
	must(t, p.Recv())
	if ran {
		t.Fatal("ran before setup")
	}
	must(t, p.AndroidSetup(f, 201))
	must(t, p.Recv())
	if !ran || !slices.Equal(f.trace[len(f.trace)-2:], []string{"string https://example.org/new", "loadUrl"}) || len(f.globals) != 3 || p.proxies[1].instance == nil {
		t.Fatal("no replacement")
	}
	f.empty(t, p, 1)
}
func TestDuplicateIDAndShutdown(t *testing.T) {
	f, p := newFake(t)
	v := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	must(t, p.AndroidSetup(f, 102))
	h := WindowHandle(func(Env) (Ref, error) { return 602, nil })
	if _, err := p.New(h, &wry.WebViewAttributes{ID: &v.id}, &wry.PlatformSpecificWebViewAttributes{}); err == nil {
		t.Fatal("duplicate ID")
	}
	for i := 0; i < 8; i++ {
		must(t, v.Reload())
	}
	f.ui = false
	done := make(chan error, 1)
	go func() { done <- p.Dispatch(func(Context) { t.Error("ran after shutdown") }) }()
	p.Shutdown(f)
	if !errors.Is(<-done, ErrGone) || len(p.queue) != 0 {
		t.Fatal("shutdown retained pending work")
	}
}

func TestOldReceiverCannotDestroyRotatedProxy(t *testing.T) {
	f, p := newFake(t)
	v := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	must(t, p.AndroidSetup(f, 201))
	must(t, p.Recv())
	err := p.DestroyMatched(1, v.ID(), false, func(global Ref) bool { return f.globals[global] == 101 })
	if !errors.Is(err, ErrGone) || len(f.globals) != 3 {
		t.Fatal(err, f.globals)
	}
	f.empty(t, p, 1)
}

// Unsupported Android methods still succeed or return defaults in wry.
func TestAndroidUnsupportedOperations(t *testing.T) {
	f, p := newFake(t)
	v := f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	defer f.empty(t, p, 1)
	before := len(f.trace)
	must(t, v.Print())
	v.OpenDevtools()
	if v.IsDevtoolsOpen() {
		t.Fatal("unexpected devtools")
	}
	v.CloseDevtools()
	must(t, v.Zoom(1.5))
	must(t, v.SetCookie(&wry.Cookie{Name: "a", Value: "b"}))
	must(t, v.DeleteCookie(&wry.Cookie{Name: "a"}))
	cookies, err := v.Cookies()
	must(t, err)
	if len(cookies) != 0 {
		t.Fatal(cookies)
	}
	bounds, err := v.Bounds()
	must(t, err)
	if bounds != wry.DefaultRect() {
		t.Fatal(bounds)
	}
	must(t, v.SetBounds(bounds))
	must(t, v.SetVisible(false))
	must(t, v.Focus())
	must(t, v.FocusParent())
	if len(f.trace) != before || len(p.queue) != 0 {
		t.Fatal("unsupported operation reached native code")
	}
}

func TestRegistrationDispatch(t *testing.T) {
	f, p := newFake(t)
	must(t, p.AndroidSetup(f, 102))
	must(t, p.AndroidSetup(f, 101))
	var calls []Context
	run := func(c Context) { calls = append(calls, c) }
	p.DispatchContext(run)
	if len(calls) != 1 || calls[0].Env != f || calls[0].Activity != 101 || calls[0].WebView != 0 {
		t.Fatal("registration before creation must run inline", calls)
	}
	f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
	f.ui = false
	p.DispatchContext(run)
	if len(calls) != 1 {
		t.Fatal("worker borrowed an activity")
	}
	f.ui = true
	must(t, p.Recv())
	if len(calls) != 2 || calls[1].Activity != 101 || calls[1].WebView == 0 {
		t.Fatal(calls)
	}
	must(t, p.Destroy(1, "", true))
	p.DispatchContext(run)
	if len(calls) != 3 || calls[2].Activity != 0 || calls[2].WebView != 0 {
		t.Fatal("stale during rotation", calls)
	}
	must(t, p.AndroidSetup(f, 201))
	must(t, p.Recv())
	p.DispatchContext(run)
	if len(calls) != 4 || calls[3].Activity != 201 || calls[3].WebView == 0 || calls[3].WebView == calls[1].WebView {
		t.Fatal(calls)
	}
	f.ui = false
	p.DispatchContext(func(c Context) { run(c); p.first() })
	p.Shutdown(f)
	p.DispatchContext(run)
	if len(calls) != 6 || calls[4] != (Context{}) || calls[5] != (Context{}) {
		t.Fatal("registration lost on shutdown", calls)
	}
}

func TestPluginContextAcrossRotation(t *testing.T) {
	for _, withView := range []bool{false, true} {
		f, p := newFake(t)
		if withView {
			f.create(t, p, 101, wry.WebViewAttributes{}, wry.PlatformSpecificWebViewAttributes{})
		} else {
			must(t, p.AndroidSetup(f, 101))
		}
		var calls []Context
		run := func(c Context) { calls = append(calls, c) }
		worker := func() { f.ui = false; p.DispatchContext(run); f.ui = true }
		worker()
		must(t, p.Destroy(1, "", true))
		worker()
		must(t, p.Recv())
		if len(calls) != 0 {
			t.Fatal("lost registration during rotation", calls)
		}
		must(t, p.AndroidSetup(f, 201))
		if !p.awake {
			t.Fatal("replacement did not wake waiting plugin")
		}
		p.DispatchContext(run)
		if len(calls) != 1 || calls[0].Activity != 201 || calls[0].WebView != 0 {
			t.Fatal("inline registration got old view", calls)
		}
		must(t, p.Recv())
		if len(calls) != 3 {
			t.Fatal(calls)
		}
		for _, c := range calls[1:] {
			if c.Activity != 201 || (c.WebView != 0) != withView {
				t.Fatal(calls)
			}
		}
		worker()
		must(t, p.Destroy(1, "", false))
		must(t, p.AndroidSetup(f, 301))
		must(t, p.Recv())
		if len(calls) != 4 || calls[3] != (Context{}) {
			t.Fatal("recycled activity reached an old call", calls)
		}
		p.Shutdown(f)
	}
}

func TestBusyPluginQueue(t *testing.T) {
	for _, scenario := range []string{"busy", "rotate", "reuse", "shutdown"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f, p := newFake(t)
				defer p.Shutdown(f)
				must(t, p.AndroidSetup(f, 101))
				if scenario == "rotate" {
					must(t, p.Destroy(1, "", true))
					must(t, p.Recv())
				}
				f.ui = false
				answers := make(chan Ref, 20)
				for range 20 {
					go p.DispatchContext(func(c Context) { answers <- c.Activity })
				}
				synctest.Wait()
				if len(answers) != 0 || len(p.queue) != 8 {
					t.Fatalf("answers=%d queued=%d", len(answers), len(p.queue))
				}
				f.ui = true
				want := Ref(101)
				switch scenario {
				case "rotate":
					must(t, p.AndroidSetup(f, 201))
					want = 201
				case "reuse":
					must(t, p.Destroy(1, "", false))
					must(t, p.AndroidSetup(f, 201))
					want = 0
				case "shutdown":
					p.Shutdown(f)
					want = 0
				}
				for i := 0; i < 3; i++ {
					if scenario != "shutdown" {
						must(t, p.Recv())
					}
					synctest.Wait()
				}
				if len(answers) != 20 {
					t.Fatal("unanswered plugin calls", len(answers))
				}
				for range 20 {
					if got := <-answers; got != want {
						t.Fatal(got, want)
					}
				}
			})
		})
	}
}
