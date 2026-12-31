// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

func ptr[T any](v T) *T { return &v }

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %#v\nwant %#v", what, got, want)
	}
}

// view makes a web view in a new container of this kind, and closes it at the end of the test.
func (f *fake) view(kind string, change func(*wry.WebViewAttributes)) *InnerWebView {
	f.t.Helper()
	attributes := wry.DefaultWebViewAttributes()
	attributes.ID = ptr("main")
	if change != nil {
		change(&attributes)
	}
	platform := wry.DefaultPlatformSpecificWebViewAttributes()
	w, err := NewGTK(f.own(kind), &attributes, &platform)
	ok(f.t, err)
	f.kept = append([]func(){func() { ok(f.t, w.Close()) }}, f.kept...)
	return w
}

// context makes a web context that is closed at the end of the test.
func (f *fake) context() *wry.WebContext {
	c := wry.NewWebContextWithFactory(nil, Factory{})
	f.kept = append(f.kept, func() { ok(f.t, c.OS().(*WebContextImpl).Close()) })
	return c
}

func (f *fake) load(v ID, events ...int) {
	for _, event := range events {
		emit(f, v, "load-changed", func(h func(int)) bool { h(event); return false })
	}
}

func handled(result *bool, answer bool) bool { *result = *result || answer; return answer }

func (f *fake) navigate(v ID, uri string, kind int) (answered bool) {
	d := f.make("decision")
	f.objects[d].props["uri"] = uri
	emit(f, v, "decide-policy", func(h func(ID, int) bool) bool { return handled(&answered, h(d, kind)) })
	f.Unref(d)
	return answered
}

func (f *fake) permit(v ID, kind native.PermissionRequest, media [2]bool) (answered bool) {
	r := f.make("request")
	f.objects[r].request, f.objects[r].media = kind, media
	emit(f, v, "permission-request", func(h func(ID) bool) bool { return handled(&answered, h(r)) })
	f.Unref(r)
	return answered
}

// open is window.open. It returns the reference that WebKit gets.
func (f *fake) open(v ID, uri string) (created ID) {
	a := f.make("action")
	f.objects[a].props["uri"] = uri
	emit(f, v, "create", func(h func(ID) ID) bool { created = h(a); return created != 0 })
	f.Unref(a)
	return created
}

func (f *fake) message(v ID, text string) {
	emit(f, f.ViewUserContentManager(v), "script-message-received", func(h func(string, bool)) bool { h(text, true); return false })
}

// request is a request of a page. The caller gives the reference back, as WebKit does once it has the answer.
func (f *fake) request(v ID, scheme, uri string, change func(*object)) ID {
	r := f.make("scheme request")
	o := f.objects[r]
	o.props["uri"], o.props["method"], o.named["view"] = uri, "GET", v
	if change != nil {
		change(o)
	}
	emit(f, f.ViewContext(v), "scheme "+scheme, func(h func(ID)) bool { h(r); return false })
	return r
}

func TestNewGTK(t *testing.T) {
	for _, c := range []struct {
		container, put string
		change         func(*wry.WebViewAttributes)
		want           []string
	}{
		{"GtkBox", "pack", nil, []string{
			"automation false", "new false true false", "preedit", "scrollbars false", "webgl true", "webaudio true",
			"gestures false", "page cache true", "agent -", "events 288", "pack", "show WebKitWebView", "focus",
		}},
		{"GtkWindow", "add", func(a *wry.WebViewAttributes) {
			a.Autoplay, a.Clipboard, a.Devtools, a.JavaScriptDisabled = false, true, true, true
			a.BackForwardNavigationGesture, a.Visible, a.Focused, a.Incognito = true, false, false, true
			a.UserAgent, a.BackgroundColor = ptr("agent/1"), &wry.RGBA{R: 255, G: 0, B: 51, A: 255}
			a.ProxyConfig = wry.ProxyConfigSocks5{Endpoint: wry.ProxyEndpoint{Host: "h", Port: "1"}}
			a.InitializationScripts = []wry.InitializationScript{{Script: "a", ForMainFrameOnly: true}, {Script: "b"}}
			a.IPCHandler = func(wry.Request[string]) {}
			a.Extension.WebKitGlobals = "globals"
			a.HTML = ptr("<p>")
		}, []string{
			"automation false", "proxy socks5://h:1", "new false false false", "color 1 0 0.2 1", "preedit",
			"scrollbars false", "webgl true", "webaudio true", "gestures true", "clipboard true", "page cache true",
			"agent agent/1", "developer true", "javascript false", "events 288", "message handler ipc", "add",
			"script true globals", "script true " + ipcScript, "script true a", "script false b", "html <p>",
		}},
		{"GtkFixed", "fixed", func(a *wry.WebViewAttributes) {
			a.Transparent, a.BackgroundColor = true, &wry.RGBA{R: 9}
			a.Bounds = &wry.Rect{Position: tao.PhysicalPosition{X: 10, Y: 21}, Size: wry.LogicalSize{Width: 30.5, Height: 40}}
			a.ProxyConfig = wry.ProxyConfigHTTP{Endpoint: wry.ProxyEndpoint{Host: "h", Port: "1"}}
			a.Headers, a.URL = wry.NewHeaderMap(), ptr("https://example.com/")
			a.Headers.Insert(wry.MustParseHeaderName("x-a"), wry.MustHeaderValue("1"))
		}, []string{
			"automation false", "proxy http://h:1", "new false true false", "color 0 0 0 0", "preedit",
			"scrollbars false", "webgl true", "webaudio true", "gestures false", "page cache true", "agent -",
			"events 288", "scale", "size request 31 40", "fixed 5 11", "load https://example.com/ [[x-a 1]]",
			"show WebKitWebView", "focus",
		}},
	} {
		t.Run(c.container, func(t *testing.T) {
			f := newFake(t)
			f.scale = 2
			f.view(c.container, c.change)
			eq(t, "calls", f.calls, c.want)
		})
	}
}

func TestNewGTKErrors(t *testing.T) {
	f := newFake(t)
	attributes, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
	try := func(container any) error {
		w, err := Backend{}.NewGTK(container, &attributes, &platform)
		if err != nil && w != nil {
			t.Error("a web view and an error")
		}
		if err == nil {
			ok(t, w.(*InnerWebView).Close())
		}
		return err
	}
	for _, container := range []any{nil, "x", ID(0), f.own("GtkLabel"), Owned{}} {
		if err := try(container); err != ErrNotAContainer {
			t.Errorf("%v: %v", container, err)
		}
	}
	box := f.own("GtkBox")
	attributes.IPCHandler = func(wry.Request[string]) {}
	f.noManager = "ViewUserContentManager"
	eq(t, "no content manager", try(box), ErrNoContentManager)
	attributes.IPCHandler = nil
	attributes.InitializationScripts = []wry.InitializationScript{{Script: "a"}}
	eq(t, "no content manager for a script", try(box), wry.InitScriptError{})
	attributes.InitializationScripts = nil
	attributes.CustomProtocols = map[string]wry.CustomProtocolHandler{"app": nil}
	f.noManager = "ContextSecurityManager"
	eq(t, "no security manager", try(box), wry.MissingManagerError{})
	f.noManager = ""
	f.scale = 0
	attributes.Bounds = &wry.Rect{Position: tao.PhysicalPosition{}, Size: wry.PhysicalSize{}}
	if try(f.own("GtkFixed")) == nil {
		t.Error("a scale factor of 0 is allowed")
	}
	f.scale, attributes.Bounds, attributes.CustomProtocols = 1, nil, nil
	for _, getter := range []string{"ViewSettings", "ViewInspector", "ContextWebsiteDataManager"} {
		f.noManager = getter
		ok(t, try(box))
	}

	attributes.Context = f.context()
	ok(t, attributes.Context.OS().(*WebContextImpl).Close())
	eq(t, "closed context", try(box), ErrContextClosed)
}

func TestThreadAndLoad(t *testing.T) {
	f := newFake(t)
	w := f.view("GtkBox", nil)
	elsewhere := make(chan error)
	go func() {
		_, err := NewGTK(nil, nil, nil)
		elsewhere <- err
		elsewhere <- w.Reload()
		elsewhere <- w.Close()
		elsewhere <- Factory{}.NewEphemeral().(*WebContextImpl).err
		elsewhere <- Factory{}.New(nil).(*WebContextImpl).err
		elsewhere <- w.RawWebView().(Owned).notNil()
	}()
	for range 5 {
		eq(t, "error on another thread", <-elsewhere, error(wry.NotMainThreadError{}))
	}
	ok(t, <-elsewhere)
	if w.ID() != "main" {
		t.Error(w.ID())
	}
	sys = nil
	_, err := NewGTK(nil, nil, nil)
	_, versionErr := Backend{}.WebViewVersion()
	_, x11Err := Backend{}.New(nil, nil, nil)
	sys = f
	eq(t, "not loaded", []error{err, versionErr, x11Err}, []error{ErrNotLoaded, ErrNotLoaded, ErrNotLoaded})
	version, err := Backend{}.WebViewVersion()
	ok(t, err)
	eq(t, "version", version, "2.44.1")
}

func (o Owned) notNil() error {
	if o.Get() != 0 {
		return errFake
	}
	return nil
}

func TestEvalWaitsForThePage(t *testing.T) {
	f := newFake(t)
	w := f.view("GtkBox", nil)
	v := w.webview
	var results []string
	add := func(s string) { results = append(results, s) }
	ok(t, w.Eval("early", add))
	f.load(v, native.LoadStarted, native.LoadRedirected)
	ok(t, w.Eval("early 2", nil))
	eq(t, "before the page", f.objects[v].scripts, []string(nil))
	f.load(v, native.LoadCommitted, native.LoadFinished, native.LoadCommitted)
	f.loop()
	eq(t, "scripts of the page", f.objects[v].scripts, []string{"early", "early 2"})
	eq(t, "upstream quirk: no result for them", results, []string(nil))
	ok(t, w.Eval("late", add))
	ok(t, w.Eval("no callback", nil))
	f.loop()
	eq(t, "results", results, []string{"=late"})
	ok(t, w.Eval("closed", add))
	ok(t, w.Close())
	f.loop()
	eq(t, "the web view has gone", results, []string{"=late", ""})
	ok(t, w.Close())
	eq(t, "after close", w.Eval("x", add), ErrWebViewClosed)
}

// operations are all methods that run something in the web view.
var operations = map[string]func(*InnerWebView) error{
	"Print":     (*InnerWebView).Print,
	"URL":       func(w *InnerWebView) error { _, err := w.URL(); return err },
	"Eval":      func(w *InnerWebView) error { return w.Eval("1", nil) },
	"Zoom":      func(w *InnerWebView) error { return w.Zoom(2) },
	"Color":     func(w *InnerWebView) error { return w.SetBackgroundColor(wry.RGBA{}) },
	"LoadURL":   func(w *InnerWebView) error { return w.LoadURL("a") },
	"Headers":   func(w *InnerWebView) error { return w.LoadURLWithHeaders("a", wry.NewHeaderMap()) },
	"HTML":      func(w *InnerWebView) error { return w.LoadHTML("a") },
	"Reload":    (*InnerWebView).Reload,
	"Forward":   (*InnerWebView).GoForward,
	"Back":      (*InnerWebView).GoBack,
	"CanGoF":    func(w *InnerWebView) error { _, err := w.CanGoForward(); return err },
	"CanGoB":    func(w *InnerWebView) error { _, err := w.CanGoBack(); return err },
	"Clear":     (*InnerWebView).ClearAllBrowsingData,
	"Bounds":    func(w *InnerWebView) error { _, err := w.Bounds(); return err },
	"SetBounds": func(w *InnerWebView) error { return w.SetBounds(wry.DefaultRect()) },
	"Show":      func(w *InnerWebView) error { return w.SetVisible(true) },
	"Hide":      func(w *InnerWebView) error { return w.SetVisible(false) },
	"Focus":     (*InnerWebView).Focus,
	"FocusP":    (*InnerWebView).FocusParent,
	"Cookies":   func(w *InnerWebView) error { _, err := w.Cookies(); return err },
	"CookiesU":  func(w *InnerWebView) error { _, err := w.CookiesForURL("a"); return err },
	"SetCookie": func(w *InnerWebView) error { return w.SetCookie(&wry.Cookie{}) },
	"Delete":    func(w *InnerWebView) error { return w.DeleteCookie(&wry.Cookie{}) },
	"Devtools":  func(w *InnerWebView) error { return nilUnlessClosed(w, w.OpenDevtools) },
	"DevtoolsC": func(w *InnerWebView) error { return nilUnlessClosed(w, w.CloseDevtools) },
}

func nilUnlessClosed(w *InnerWebView, fn func()) error {
	closed := w.closed
	fn()
	if closed {
		return ErrWebViewClosed
	}
	return nil
}

// Every method lives through a close from inside of every call it makes, and says after it that it is closed.
func TestCloseInsideOfEveryOperation(t *testing.T) {
	run := func(t *testing.T, make func(*fake) *InnerWebView) {
		for name, operation := range operations {
			t.Run(name, func(t *testing.T) {
				// How many calls there are.
				calls := 0
				t.Run("plain", func(t *testing.T) {
					f := newFake(t)
					w := make(f)
					f.load(w.webview, native.LoadCommitted)
					f.hook = func(string) { calls++ }
					ok(t, operation(w))
				})
				for at := range calls {
					f := newFake(t)
					w := make(f)
					f.load(w.webview, native.LoadCommitted)
					n := 0
					f.hook = func(string) {
						if n++; n == at+1 {
							ok(t, w.Close())
						}
					}
					ok(t, operation(w))
					f.hook = nil
					if !w.closed {
						t.Errorf("call %d did not come", at)
					}
					eq(t, "after close", operation(w), ErrWebViewClosed)
				}
			})
		}
	}
	t.Run("GTK", func(t *testing.T) {
		run(t, func(f *fake) *InnerWebView { return f.view("GtkFixed", nil) })
	})
	t.Run("X11", func(t *testing.T) { run(t, func(f *fake) *InnerWebView { return f.child11(nil) }) })
}

func TestReparent(t *testing.T) {
	f := newFake(t)
	w := f.view("GtkBox", nil)
	view := wry.NewWebView(w)
	refs := f.objects[w.webview].refs
	clone := view.RawWebView().(Owned)
	eq(t, "cloned web view", clone.Get(), w.webview)
	eq(t, "owned reference", f.objects[w.webview].refs, refs+1)
	clone.Release()
	eq(t, "released reference", f.objects[w.webview].refs, refs)
	for _, c := range [][2]string{{"GtkFixed", "fixed 0 0"}, {"GtkWindow", "add"}, {"GtkBox", "pack"}} {
		f.calls = nil
		target := f.own(c[0])
		ok(t, view.ReparentWidget(target))
		eq(t, "calls", f.calls, []string{"remove", c[1]})
		eq(t, "parent", f.objects[w.webview].parent, target)
	}
	f.calls = nil
	ok(t, w.SetBounds(wry.DefaultRect()))
	eq(t, "upstream quirk: bounds only if it began in a GtkFixed", f.calls, []string{"scale"})
	eq(t, "no container", w.ReparentWidget(f.own("GtkLabel")), ErrNotAContainer)
	eq(t, "nothing", w.ReparentWidget(nil), ErrNotAContainer)

	target := f.own("GtkBox")
	f.hook = func(op string) {
		if op == "remove" {
			ok(t, w.Close())
		}
	}
	eq(t, "closed as it was taken out", view.ReparentWidget(target), ErrWebViewClosed)
	eq(t, "closed reference", view.RawWebView().(Owned).Get(), ID(0))
	eq(t, "children", len(f.objects[target].children), 0)

	// The application gives up the new container as the web view leaves the old one.
	moved, last := f.view("GtkBox", nil), f.make("GtkBox")
	f.hook = func(op string) {
		if op == "remove" {
			f.Unref(last)
		}
	}
	ok(t, moved.ReparentWidget(last))

	lonely := f.view("GtkBox", nil)
	f.hook = nil
	f.unparent(f.objects[lonely.webview].parent, lonely.webview)
	f.calls = nil
	ok(t, lonely.ReparentWidget(target))
	eq(t, "without a parent nothing happens", f.calls, []string(nil))
}

func TestFixedContainerBounds(t *testing.T) {
	f := newFake(t)
	a := wry.DefaultWebViewAttributes()
	a.ID = ptr("child")
	platform := wry.DefaultPlatformSpecificWebViewAttributes()
	initial := wry.Rect{Position: tao.LogicalPosition{X: 30, Y: 40}, Size: wry.LogicalSize{Width: 180, Height: 150}}
	a.Bounds = &initial
	w, err := NewGTK(FixedContainer(f.own("GtkFixed")), &a, &platform)
	ok(t, err)
	defer func() { ok(t, w.Close()) }()
	check := func(want wry.Rect) {
		t.Helper()
		got, err := w.Bounds()
		ok(t, err)
		eq(t, "requested geometry before allocation", got, want)
	}
	check(initial)
	next := wry.Rect{Position: tao.LogicalPosition{X: -10, Y: 20}, Size: wry.LogicalSize{Width: 300, Height: 200}}
	ok(t, w.SetBounds(next))
	check(next)
	ok(t, w.ReparentWidget(FixedContainer(f.own("GtkFixed"))))
	check(next)
	ok(t, w.ReparentWidget(f.own("GtkBox")))
	eq(t, "clear minimum size outside fixed parent", f.objects[w.webview].fixed[2:], []int32{-1, -1})
	f.calls = nil
	ok(t, w.SetBounds(initial))
	eq(t, "box layout", f.calls, []string{"scale"})
	ok(t, w.ReparentWidget(FixedContainer(f.own("GtkFixed"))))
	ok(t, w.SetBounds(initial))
	check(initial)
}

func TestBounds(t *testing.T) {
	f := newFake(t)
	w := f.view("GtkFixed", nil)
	b, err := w.Bounds()
	ok(t, err)
	eq(t, "bounds", b, wry.Rect{Position: tao.LogicalPosition{}, Size: wry.LogicalSize{Width: 400, Height: 300}})
	f.calls = nil
	ok(t, w.SetBounds(wry.Rect{Position: tao.LogicalPosition{X: 1.5, Y: -2.5}, Size: wry.LogicalSize{Width: 3, Height: 4}}))
	eq(t, "calls", f.calls, []string{"scale", "allocate WebKitWebView 2 -3 3 4"})
	if w.SetBounds(wry.Rect{}) == nil {
		t.Error("a rectangle without parts is allowed")
	}
}

func TestDevtools(t *testing.T) {
	f := newFake(t)
	w := f.view("GtkBox", nil)
	inspector := f.ViewInspector(w.webview)
	w.OpenDevtools()
	eq(t, "opened", w.IsDevtoolsOpen(), true)
	w.CloseDevtools()
	eq(t, "closed", w.IsDevtoolsOpen(), false)
	emit(f, inspector, "bring-to-front", func(h func() bool) bool {
		if h() {
			t.Error("the inspector does not open")
		}
		return false
	})
	eq(t, "opened by the user", w.IsDevtoolsOpen(), true)
}

// The handlers of a web view may close it. Nothing is used after that, and WebKit gets an answer.
func TestCloseInHandlers(t *testing.T) {
	for name, emitSignal := range map[string]func(f *fake, v ID){
		"started":    func(f *fake, v ID) { f.load(v, native.LoadCommitted) },
		"finished":   func(f *fake, v ID) { f.load(v, native.LoadFinished) },
		"title":      func(f *fake, v ID) { emit(f, v, "title", func(h func()) bool { h(); return false }) },
		"navigation": func(f *fake, v ID) { eq(f.t, "answered", f.navigate(v, "a", 0), true) },
		"permission": func(f *fake, v ID) { eq(f.t, "answered", f.permit(v, native.RequestOther, [2]bool{}), true) },
		"window":     func(f *fake, v ID) { eq(f.t, "created", f.open(v, "a"), ID(0)) },
		"ipc": func(f *fake, v ID) {
			manager := f.Ref(f.ViewUserContentManager(v))
			defer f.Unref(manager)
			f.message(v, "a")
			// One more that was on its way.
			emit(f, manager, "script-message-received", func(h func(string, bool)) bool { h("b", true); return false })
		},
		"scheme": func(f *fake, v ID) { f.Unref(f.request(v, "app", "app://localhost/", nil)) },
		"drop": func(f *fake, v ID) {
			f.dragIn(v, "file:///a")
		},
	} {
		for _, panics := range []bool{false, true} {
			t.Run(fmt.Sprint(name, " ", panics), func(t *testing.T) {
				f := newFake(t)
				var w *InnerWebView
				runs := 0
				in := func() {
					runs++
					ok(t, w.Close())
					if panics {
						panic("handler")
					}
				}
				w = f.view("GtkApplicationWindow", func(a *wry.WebViewAttributes) {
					a.URL = ptr("app://localhost/")
					a.Context = f.context()
					a.IPCHandler = func(wry.Request[string]) { in() }
					a.DocumentTitleChangedHandler = func(string) { in() }
					a.OnPageLoadHandler = func(wry.PageLoadEvent, string) { in() }
					a.NavigationHandler = func(string) bool { in(); return true }
					a.PermissionHandler = func(wry.PermissionKind) wry.PermissionResponse { in(); return wry.PermissionResponseAllow }
					a.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse { in(); return wry.NewWindowResponseAllow{} }
					a.DragDropHandler = func(wry.DragDropEvent) bool { in(); return true }
					a.CustomProtocols = map[string]wry.CustomProtocolHandler{"app": func(_ string, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
						in()
						r.Respond(wry.DefaultResponse([]byte("late")))
					}}
				})
				emitSignal(f, w.webview)
				f.loop()
				eq(t, "runs", runs, 1)
			})
		}
	}
}

func TestHandlerAnswers(t *testing.T) {
	f := newFake(t)
	var seen []string
	log := func(format string, args ...any) { seen = append(seen, fmt.Sprintf(format, args...)) }
	w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
		a.DocumentTitleChangedHandler = func(s string) { log("title %q", s) }
		a.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) { log("load %d %q", e, url) }
		a.NavigationHandler = func(s string) bool { log("to %s", s); return s == "yes" }
	})
	v := w.webview
	emit(f, v, "title", func(h func()) bool { h(); return false })
	f.objects[v].props["title"] = "T"
	emit(f, v, "title", func(h func()) bool { h(); return false })
	f.load(v, native.LoadStarted, native.LoadCommitted) // without an address, where upstream panics
	f.objects[v].props["uri"] = "u"
	f.load(v, native.LoadRedirected, native.LoadFinished)
	f.calls = nil
	eq(t, "answers", []bool{f.navigate(v, "yes", 0), f.navigate(v, "no", 0), f.navigate(v, "other", 1)}, []bool{true, true, false})
	eq(t, "calls", f.calls, []string{"use", "ignore"})
	eq(t, "seen", seen, []string{`title ""`, `title "T"`, `load 0 ""`, `load 1 "u"`, "to yes", "to no"})

	// window.close()
	emit(f, v, "close", func(h func()) bool { h(); return false })
	eq(t, "destroyed", f.objects[v].disposed, true)
	ok(t, w.Reload()) // the port has its reference still
}

// A handler that panics has not agreed to anything.
func TestPanicIsARefusal(t *testing.T) {
	f := newFake(t)
	w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
		a.NavigationHandler = func(string) bool { panic("handler") }
		a.PermissionHandler = func(wry.PermissionKind) wry.PermissionResponse { panic("handler") }
		a.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse { panic("handler") }
	})
	f.calls = nil
	eq(t, "answered", []bool{f.navigate(w.webview, "a", 0), f.permit(w.webview, native.RequestGeolocation, [2]bool{})}, []bool{true, true})
	eq(t, "calls", f.calls, []string{"ignore", "deny"})
	eq(t, "no window", f.open(w.webview, "a"), ID(0))
}

func TestIPC(t *testing.T) {
	f := newFake(t)
	var got []string
	w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
		a.IPCHandler = func(r wry.Request[string]) { got = append(got, r.URI.String()+" "+r.Body) }
		a.URL = ptr("https://example.com/a?b")
	})
	f.message(w.webview, "one")
	emit(f, f.ViewUserContentManager(w.webview), "script-message-received", func(h func(string, bool)) bool { h("", false); return false })
	f.objects[w.webview].props["uri"] = "" // before the first page: upstream drops the message
	f.message(w.webview, "two")
	f.objects[w.webview].props["uri"] = "https://other.example/"
	f.message(w.webview, "three")
	eq(t, "messages", got, []string{"https://example.com/a?b one", "https://other.example/ three"})
}

func TestPermissions(t *testing.T) {
	const allow, deny, prompt = wry.PermissionResponseAllow, wry.PermissionResponseDeny, wry.PermissionResponseDefault
	mic, camera := wry.PermissionKindMicrophone, wry.PermissionKindCamera
	for _, c := range []struct {
		kind    native.PermissionRequest
		media   [2]bool
		answers map[wry.PermissionKind]wry.PermissionResponse
		asked   []wry.PermissionKind
		want    string
	}{
		{native.RequestGeolocation, [2]bool{}, nil, []wry.PermissionKind{wry.PermissionKindGeolocation}, "prompt"},
		{native.RequestNotification, [2]bool{}, nil, []wry.PermissionKind{wry.PermissionKindNotifications}, "prompt"},
		{native.RequestPointerLock, [2]bool{}, nil, []wry.PermissionKind{wry.PermissionKindPointerLock}, "prompt"},
		{native.RequestOther, [2]bool{}, map[wry.PermissionKind]wry.PermissionResponse{wry.PermissionKindOther: allow}, []wry.PermissionKind{wry.PermissionKindOther}, "allow"},
		{native.RequestUserMedia, [2]bool{}, nil, []wry.PermissionKind{wry.PermissionKindDisplayCapture}, "prompt"},
		{native.RequestUserMedia, [2]bool{true, false}, map[wry.PermissionKind]wry.PermissionResponse{mic: allow}, []wry.PermissionKind{mic}, "allow"},
		{native.RequestUserMedia, [2]bool{false, true}, map[wry.PermissionKind]wry.PermissionResponse{camera: deny}, []wry.PermissionKind{camera}, "deny"},
		{native.RequestUserMedia, [2]bool{true, true}, map[wry.PermissionKind]wry.PermissionResponse{mic: deny, camera: allow}, []wry.PermissionKind{mic}, "deny"},
		{native.RequestUserMedia, [2]bool{true, true}, map[wry.PermissionKind]wry.PermissionResponse{mic: allow, camera: deny}, []wry.PermissionKind{mic, camera}, "deny"},
		// Upstream quirk: the camera decides.
		{native.RequestUserMedia, [2]bool{true, true}, map[wry.PermissionKind]wry.PermissionResponse{mic: prompt, camera: allow}, []wry.PermissionKind{mic, camera}, "allow"},
		{native.RequestUserMedia, [2]bool{true, true}, map[wry.PermissionKind]wry.PermissionResponse{mic: allow, camera: prompt}, []wry.PermissionKind{mic, camera}, "prompt"},
	} {
		f := newFake(t)
		var asked []wry.PermissionKind
		w := f.view("GtkBox", func(a *wry.WebViewAttributes) {
			a.PermissionHandler = func(k wry.PermissionKind) wry.PermissionResponse {
				asked = append(asked, k)
				if answer, ok := c.answers[k]; ok {
					return answer
				}
				return prompt
			}
		})
		f.calls = nil
		got := "prompt"
		if f.permit(w.webview, c.kind, c.media) {
			got = f.calls[0]
		}
		eq(t, fmt.Sprint(c.kind, c.media), []any{got, asked}, []any{c.want, c.asked})
	}
}

func TestNewWindowWry058(t *testing.T) {
	for _, firstClosed := range []int{0, 1} {
		t.Run(fmt.Sprint("close-", firstClosed), func(t *testing.T) {
			f := newFake(t)
			window := f.own("GtkApplicationWindow")
			f.objects[window].named["app"] = f.own("app")
			a, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
			a.Extension.Wry058 = true
			a.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse {
				return wry.NewWindowResponseAllow{}
			}
			w, err := NewGTK(window, &a, &platform)
			ok(t, err)
			popups := []ID{f.open(w.webview, "first"), f.open(w.webview, "second")}
			for _, v := range popups {
				eq(t, "both popups live", f.objects[v].disposed, false)
			}
			closed, open := popups[firstClosed], popups[1-firstClosed]
			f.dispose(f.WidgetToplevel(closed))
			eq(t, "closed", f.objects[closed].disposed, true)
			eq(t, "other popup live", f.objects[open].disposed, false)
			ok(t, w.Close())
			eq(t, "survives opener", f.objects[open].disposed, false)
			f.dispose(f.WidgetToplevel(open))
			eq(t, "last closed", f.objects[open].disposed, true)
			f.Unref(open)
			f.Unref(closed)
		})
	}
}

func TestNewWindow(t *testing.T) {
	f := newFake(t)
	app := f.own("app")
	var answer func(wry.NewWindowFeatures) wry.NewWindowResponse
	attributes, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
	attributes.NewWindowReqHandler = func(_ string, features wry.NewWindowFeatures) wry.NewWindowResponse { return answer(features) }
	window := f.own("GtkApplicationWindow")
	w, err := NewGTK(window, &attributes, &platform)
	ok(t, err)
	v := w.webview
	eq(t, "id", w.ID(), fmt.Sprint(v))
	allow := func(wry.NewWindowFeatures) wry.NewWindowResponse { return wry.NewWindowResponseAllow{} }

	answer = func(wry.NewWindowFeatures) wry.NewWindowResponse { return wry.NewWindowResponseDeny{} }
	eq(t, "deny", f.open(v, "a"), ID(0))
	answer = allow
	eq(t, "no application", f.open(v, "a"), ID(0))
	plain := f.view("GtkWindow", func(a *wry.WebViewAttributes) { a.NewWindowReqHandler = attributes.NewWindowReqHandler })
	eq(t, "no GtkApplicationWindow", f.open(plain.webview, "a"), ID(0))
	f.objects[window].named["app"] = app

	first := f.open(v, "first")
	firstWindow := f.WidgetToplevel(first)
	eq(t, "window", []any{f.count("window first"), f.count("new false true true")}, []any{1, 1})
	// Upstream quirk: a second one takes the place of the first, whose window stays.
	second := f.open(v, "second")
	secondWindow := f.WidgetToplevel(second)
	eq(t, "first is gone, second is there", []bool{f.objects[first].disposed, f.objects[firstWindow].disposed, f.objects[second].disposed}, []bool{true, false, false})
	f.dispose(firstWindow)
	eq(t, "closing the first window drops the second web view", f.objects[second].disposed, true)
	f.dispose(secondWindow)
	f.Unref(first)
	f.Unref(second)

	// Create hands a web view over.
	platform.RelatedView = NewOwned(v)
	popup, err := NewGTK(f.own("GtkBox"), ptr(wry.DefaultWebViewAttributes()), &platform)
	ok(t, err)
	var given Owned
	answer = func(features wry.NewWindowFeatures) wry.NewWindowResponse {
		opener := features.Opener.WebView.(Owned)
		eq(t, "opener", opener.Get(), v)
		given = popup.RawWebView().(Owned)
		return wry.NewWindowResponseCreate{WebView: given}
	}
	created := f.open(v, "third")
	eq(t, "created", created, popup.webview)
	given.Release() // it is WebKit's now
	f.Unref(created)
	ok(t, popup.Close())
	answer = func(wry.NewWindowFeatures) wry.NewWindowResponse { return wry.NewWindowResponseCreate{} }
	eq(t, "nothing created", f.open(v, "fourth"), ID(0))

	// A window that is still open when the opener closes keeps its web view.
	answer = allow
	last := f.open(v, "last")
	ok(t, w.Close())
	eq(t, "still there", f.objects[last].disposed, false)
	f.dispose(f.WidgetToplevel(last))
	f.Unref(last)
}

func TestNewWindowOpenerReleasedDuringConstruction(t *testing.T) {
	f := newFake(t)
	window := f.toplevel("GtkApplicationWindow")
	f.objects[window].named["app"] = f.own("app")
	a, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
	a.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse {
		return wry.NewWindowResponseAllow{}
	}
	opener, err := NewGTK(window, &a, &platform)
	ok(t, err)
	f.hook = func(op string) {
		if op == "window" {
			f.hook = nil
			f.dispose(window)
			f.Unref(window)
		}
	}
	popup := f.open(opener.webview, "popup")
	eq(t, "opener window released", f.objects[window].refs, 0)
	ok(t, opener.Close())
	if popup == 0 {
		t.Fatal("missing popup")
	}
	f.dispose(f.WidgetToplevel(popup))
	f.Unref(popup)
}

// The application destroys the new window while openWindow is still at work. Nothing of the popup may stay; the fake
// counts the references, and looks for entries that are left.
func TestNewWindowDestroyedMeanwhile(t *testing.T) {
	for _, c := range []struct {
		op    string // the call inside of which it happens
		views int    // web views that were made for it
		old   bool   // there is an earlier popup, and it happens as that is closed
	}{
		{op: "add"}, {op: "show"}, {op: "new", views: 1}, {op: "pack", views: 1}, {op: "webgl", views: 1}, {op: "focus", views: 1},
		{op: "close", views: 1, old: true},
	} {
		t.Run(c.op, func(t *testing.T) {
			f := newFake(t)
			attributes, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
			attributes.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse { return wry.NewWindowResponseAllow{} }
			window := f.own("GtkApplicationWindow")
			f.objects[window].named["app"] = f.own("app")
			opener, err := NewGTK(window, &attributes, &platform)
			ok(t, err)
			var old, oldWindow ID
			if c.old {
				old = f.open(opener.webview, "old")
				oldWindow = f.WidgetToplevel(old)
			}

			before, destroyed := f.last, 0
			destroy := func() {
				for id, o := range f.objects {
					if id > before && o.kind == "GtkApplicationWindow" && !o.disposed {
						destroyed++
						f.dispose(id)
					}
				}
			}
			f.calls = nil
			if c.old {
				f.OnDisposed(old, destroy)
			} else {
				f.hook = func(op string) {
					if op == c.op {
						destroy()
					}
				}
			}
			eq(t, "the new web view", f.open(opener.webview, "new"), ID(0))
			f.hook = nil
			eq(t, "destroyed, made", []int{destroyed, f.count("new")}, []int{1, c.views})
			views := 0
			for id, o := range f.objects {
				if id > before && o.refs != 0 {
					t.Errorf("%s is still there", o.kind)
				}
				if o.kind == "WebKitWebView" && !o.disposed {
					views++
				}
			}
			eq(t, "web views, pages, names", []int{views, len(pages), len(webviewIDs)}, []int{1, 1, 1})

			// The opener can still open another one.
			next := f.open(opener.webview, "next")
			eq(t, "next", f.objects[next].disposed, false)
			f.dispose(f.WidgetToplevel(next))
			f.Unref(next)
			if c.old {
				f.dispose(oldWindow)
				f.Unref(old)
			}
			ok(t, opener.Close())
		})
	}
}

type handle struct {
	handle any
	err    error
}

func (h handle) WindowHandle() (any, error) { return h.handle, h.err }

func (f *fake) child11(change func(*wry.WebViewAttributes)) *InnerWebView {
	f.t.Helper()
	attributes, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
	if change != nil {
		change(&attributes)
	}
	w, err := NewAsChild(handle{handle: XlibWindowHandle{9}}, &attributes, &platform)
	ok(f.t, err)
	f.kept = append(f.kept, func() { ok(f.t, w.Close()) })
	return w
}

func TestX11(t *testing.T) {
	f := newFake(t)
	w := f.child11(func(a *wry.WebViewAttributes) {
		a.Bounds = &wry.Rect{Position: tao.LogicalPosition{X: 10, Y: 20}, Size: wry.LogicalSize{Width: 30, Height: 0}}
	})
	f.geometry.ScreenWidth = 1920 // twice 96 dots an inch
	eq(t, "made", []int{f.count("x11 create 9 10 20 30 1"), f.count("x11 map 500"), f.count("set window")}, []int{1, 1, 1})
	b, err := w.Bounds()
	ok(t, err)
	eq(t, "upstream quirk: physical pixels called logical", b, wry.Rect{Position: tao.LogicalPosition{X: 1, Y: 2}, Size: wry.LogicalSize{Width: 300, Height: 200}})
	f.calls = nil
	ok(t, w.SetBounds(wry.Rect{Position: tao.PhysicalPosition{X: 1, Y: 2}, Size: wry.PhysicalSize{Width: 3, Height: 4}}))
	ok(t, w.SetVisible(false))
	ok(t, w.SetVisible(true))
	ok(t, w.Close())
	eq(t, "calls", f.calls, []string{"scale", "move 1 2", "resize 3 4", "allocate GtkWindow 0 0 3 4",
		"x11 unmap 500", "hide WebKitWebView", "hide GtkWindow", "x11 map 500", "show WebKitWebView", "show GtkWindow",
		"destroy WebKitWebView", "x11 destroy 500", "window close"})

	// A child on a screen with twice the dots.
	f.calls = nil
	hidden := f.child11(func(a *wry.WebViewAttributes) {
		a.Visible = false
		a.Bounds = &wry.Rect{Position: tao.LogicalPosition{X: 10, Y: 20}, Size: wry.LogicalSize{Width: 30, Height: 40}}
	})
	eq(t, "scaled", []int{f.count("x11 create 9 20 40 60 80"), f.count("x11 map"), f.count("hide WebKitWebView")}, []int{1, 0, 1})
	ok(t, hidden.Close())

	// Upstream quirk: a web view that is not a child destroys the window of the application.
	f.calls = nil
	attributes, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
	full, err := Backend{}.New(handle{handle: XlibWindowHandle{9}}, &attributes, &platform)
	ok(t, err)
	ok(t, full.(*InnerWebView).SetVisible(false))
	ok(t, full.(*InnerWebView).Close())
	eq(t, "windows", []int{f.count("x11 create"), f.count("x11 unmap"), f.count("x11 destroy 9")}, []int{0, 0, 1})
}

func TestX11OwnershipWry058(t *testing.T) {
	f := newFake(t)
	a, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
	a.Extension.Wry058 = true
	parent, err := New(handle{handle: XlibWindowHandle{9}}, &a, &platform)
	ok(t, err)
	child := f.child11(func(a *wry.WebViewAttributes) { a.Extension.Wry058 = true })
	ok(t, child.Close())
	ok(t, parent.Close())
	eq(t, "child only", []int{f.count("x11 destroy 500"), f.count("x11 destroy 9"), f.count("window close")}, []int{1, 0, 2})
}

func TestX11Errors(t *testing.T) {
	attributes, platform := wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes()
	attributes.Bounds = &wry.Rect{Position: tao.LogicalPosition{X: 10}, Size: wry.LogicalSize{Width: 30}}
	good := handle{handle: XlibWindowHandle{9}}
	for name, c := range map[string]struct {
		window wry.HasWindowHandle
		change func(*fake)
		want   error
	}{
		"nil":        {nil, func(*fake) {}, wry.UnsupportedWindowHandleError{}},
		"handle":     {handle{err: errFake}, func(*fake) {}, wry.WindowHandleError{Err: errFake}},
		"other":      {handle{handle: 1}, func(*fake) {}, wry.UnsupportedWindowHandleError{}},
		"libX11":     {good, func(f *fake) { f.openErr = errFake }, wry.XlibError{Err: errFake}},
		"wayland":    {good, func(f *fake) { f.display = false }, wry.X11DisplayNotFoundError{}},
		"no window":  {good, func(f *fake) { f.noX11Window = true }, ErrNoWindow},
		"no foreign": {good, func(f *fake) { f.noManager = "NewX11ForeignWindow" }, ErrNoWindow},
		"no scale":   {good, func(f *fake) { f.geometry.ScreenWidth, f.geometry.ScreenMillis = 0, 0 }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			c.change(f)
			w, err := Backend{}.NewAsChild(c.window, &attributes, &platform)
			if w != nil || err == nil || c.want != nil && !reflect.DeepEqual(err, c.want) {
				t.Errorf("%v, %v; want %v", w, err, c.want)
			}
		})
	}
	// What was made before the error is destroyed.
	f := newFake(t)
	f.noManager = "ViewUserContentManager"
	attributes.IPCHandler = func(wry.Request[string]) {}
	_, err := NewAsChild(good, &attributes, &platform)
	eq(t, "error", err, ErrNoContentManager)
	eq(t, "destroyed", []int{f.count("destroy GtkWindow"), f.count("x11 destroy 500")}, []int{1, 1})
}

func TestCookies(t *testing.T) {
	f := newFake(t)
	w := f.view("GtkBox", nil)
	date := time.Unix(4102444800, 5).UTC()
	ok(t, w.SetCookie(&wry.Cookie{Name: "a", Value: "1", Domain: ptr(".example.com"), Path: ptr("/"), Secure: ptr(true),
		HTTPOnly: ptr(false), SameSite: ptr(wry.SameSiteStrict), Expires: &date}))
	eq(t, "made", f.cookies[0], native.Cookie{Name: "a", Value: "1", Domain: ptr("example.com"), Path: ptr("/"), Secure: ptr(true),
		HTTPOnly: ptr(false), SameSite: ptr(native.SameSiteStrict), Expires: ptr(int64(4102444800)), MaxAge: -1})
	ok(t, w.SetCookie(&wry.Cookie{Name: "b", MaxAge: &wry.CookieDuration{Seconds: 60}, SameSite: ptr(wry.SameSiteLax)}))
	eq(t, "made", f.cookies[1], native.Cookie{Name: "b", MaxAge: 60, SameSite: ptr(native.SameSiteLax)})
	all, err := w.Cookies()
	ok(t, err)
	seconds := time.Unix(4102444800, 0).UTC()
	eq(t, "read", all[0], wry.Cookie{Name: "a", Value: "1", Domain: ptr("example.com"), Path: ptr("/"), Secure: ptr(true),
		HTTPOnly: ptr(false), SameSite: ptr(wry.SameSiteStrict), Expires: &seconds})
	ok(t, w.DeleteCookie(&all[0]))
	some, err := w.CookiesForURL("https://example.com/")
	ok(t, err)
	eq(t, "left", len(some), 1)

	for _, year := range []int{0, 10000} {
		d := time.Date(year, 6, 1, 0, 0, 0, 0, time.UTC)
		eq(t, "date", []error{w.SetCookie(&wry.Cookie{Expires: &d}), w.DeleteCookie(&wry.Cookie{Expires: &d})}, []error{ErrCookieDateNotValid, ErrCookieDateNotValid})
	}
	f.cookieErr = errFake
	_, err = w.Cookies()
	eq(t, "error", err, error(wry.GlibError{Err: errFake}))
	f.noManager = "DataManagerCookieManager"
	eq(t, "no manager", w.SetCookie(&wry.Cookie{}), ErrNoCookieManager)
}

func TestOwned(t *testing.T) {
	f := newFake(t)
	a := NewOwned(f.make("thing"))
	b := a.Clone()
	copied := a
	a.Release()
	copied.Release()
	eq(t, "the clone is there", []ID{a.Get(), copied.Get(), a.Clone().Get()}, []ID{0, 0, 0})
	eq(t, "references", f.objects[b.Get()].refs, 1)
	b.Release()

	var closed InnerWebView
	ok(t, closed.Close())
	eq(t, "zero value", []any{closed.ID(), closed.Reload(), closed.IsDevtoolsOpen()}, []any{"", ErrWebViewClosed, false})
}
