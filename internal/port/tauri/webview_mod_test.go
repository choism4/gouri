package tauri

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/path"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

type viewDispatch struct {
	rt.WebviewDispatch
	calls    []string
	fail     error
	parent   rt.WindowID
	url      string
	callback func(string)
}

func (d *viewDispatch) Close() error                  { d.calls = append(d.calls, "close"); return d.fail }
func (d *viewDispatch) Reparent(id rt.WindowID) error { d.parent = id; return d.fail }
func (d *viewDispatch) URL() (string, error)          { return d.url, nil }
func (d *viewDispatch) EvalScript(s string) error     { d.calls = append(d.calls, s); return d.fail }
func (d *viewDispatch) EvalScriptWithCallback(s string, cb func(string)) error {
	d.callback = cb
	return d.EvalScript(s)
}
func (d *viewDispatch) SetBackgroundColor(*tauriutils.Color) error { return d.EvalScript("view color") }
func (d *viewDispatch) Cookies() ([]rt.Cookie, error)              { return []rt.Cookie{{}}, d.fail }

type viewWindowDispatch struct {
	rt.WindowDispatch
	trace *viewDispatch
	fail  error
}

func (d *viewWindowDispatch) Close() error {
	d.trace.calls = append(d.trace.calls, "window close")
	return d.fail
}
func (d *viewWindowDispatch) SetBackgroundColor(*tauriutils.Color) error {
	d.trace.calls = append(d.trace.calls, "window color")
	return d.fail
}
func testView(t *testing.T) (*Webview, *viewDispatch) {
	t.Helper()
	a, e := ipc.NewRuntimeAuthority(nil, &acl.Resolved{}, acl.TargetLinux)
	if e != nil {
		t.Fatal(e)
	}
	m := &AppManager{state: NewStateManager(), key: "test", context: &Context{Authority: a}, webviews: map[string]*Webview{}, listeners: event.NewListeners(), channels: ipc.NewChannelDataIpcQueue(), protocols: map[string]rt.UriSchemeProtocolHandler{"notes": nil}}
	h := &AppHandle{core: m}
	h.managerRef.app = h
	d := &viewDispatch{}
	win := &Window{managerRef: managerRef{app: h}, detached: rt.DetachedWindow{Label: "main", ID: 1, Dispatcher: &viewWindowDispatch{trace: d}}}
	v, e := newWebview(win, rt.DetachedWebview{Label: "main", Dispatcher: d}, false)
	if e != nil {
		t.Fatal(e)
	}
	m.windows = map[string]*Window{win.Label(): win}
	m.webviews[v.Label()] = v
	return v, d
}
func viewURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, e := url.Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	return u
}
func TestWebviewOrigins(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, _ := testView(t)
	dev := "https://example.org:8443/a"
	v.manager().context.Dev = true
	v.Config().Build.DevURL = &dev
	for _, c := range []struct {
		u             string
		unix, windows bool
	}{
		{"tauri://localhost:9000/a", true, false}, {"https://tauri.localhost:42/", false, true}, {"http://notes.localhost/", false, true}, {"notes://other/", true, false}, {"https://example.org:8443/b", true, true}, {"https://example.org/", false, false}, {"https://notes.localhost.example.org", false, false}, {"http://example.org:8443/", false, false}, {"https://example.org@other.org:8443/", false, false}, {"data:text/plain,abc", false, false},
	} {
		u := viewURL(t, c.u)
		if v.localURL(u, false) != c.unix || v.localURL(u, true) != c.windows {
			t.Error(c.u)
		}
	}
	// WebView2 knows this protocol as a scheme.
	v.manager().context.Schemes = []string{"notes"}
	for address, want := range map[string]bool{"notes://localhost/": true, "http://notes.localhost/": true, "tauri://localhost/": false, "other://localhost/": false} {
		if v.localURL(viewURL(t, address), true) != want {
			t.Error(address)
		}
	}
}

type countedViewRef struct{ released int }

func (r *countedViewRef) Release() { r.released++ }
func TestWebviewOwnership(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, _ := testView(t)
	first, last := new(countedViewRef), new(countedViewRef)
	b := NewWebviewBuilder("main", tauriutils.DefaultWebviewUrl()).WithEnvironment(rt.NewNativeRef(first, nil, first.Release))
	copy := *b
	next := b.WithEnvironment(rt.NewNativeRef(last, nil, last.Release))
	copy.Close()
	if copy.AutoResize() != nil || first.released != 1 || last.released != 0 {
		t.Fatal(first, last)
	}
	p, e := next.pending(v)
	if e != nil {
		t.Fatal(e)
	}
	if p.PermissionRequestHandler != nil {
		t.Fatal("default permission handler changed")
	}
	owned, e := p.Take()
	if e != nil {
		t.Fatal(e)
	}
	p.Close()
	next.Close()
	if last.released != 0 {
		t.Fatal("premature release")
	}
	owned.Close()
	owned.Close()
	if last.released != 1 {
		t.Fatal(last)
	}
	bad := new(countedViewRef)
	_, e = NewWebviewBuilder("bad label", tauriutils.DefaultWebviewUrl()).WithRelatedView(rt.NewNativeRef(bad, nil, bad.Release)).pending(v)
	if e == nil || bad.released != 1 {
		t.Fatal(e, bad)
	}
	b = NewWebviewBuilder("test", tauriutils.DefaultWebviewUrl())
	var wg sync.WaitGroup
	winners := make(chan *WebviewBuilder, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if c := b.Focused(false); c != nil {
				winners <- c
			}
		}()
	}
	wg.Wait()
	close(winners)
	if len(winners) != 1 {
		t.Fatal(len(winners))
	}
	(<-winners).Close()
}
func TestWebviewCallbacks(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, d := testView(t)
	u := viewURL(t, "https://example.org")
	var got []string
	b := NewWebviewBuilder("main", tauriutils.DefaultWebviewUrl()).OnNavigation(func(p *url.URL) bool { got = append(got, "nav"); return p == u }).OnNewWindow(func(*url.URL, rt.NewWindowFeatures) NewWindowResponse {
		return NewWindowCreate{pairWindowView(v.Window(), v)}
	}).OnPageLoad(func(w *Webview, p PageLoadPayload) {
		if w != v || p.URL != u || p.Event != rt.PageLoadEventFinished {
			t.Error(p)
		}
		got = append(got, "page")
	}).OnDownload(func(w *Webview, e rt.DownloadEvent) bool {
		got = append(got, "download")
		*e.(rt.DownloadEventRequested).Destination = "chosen"
		return w == v
	}).OnDocumentTitleChanged(func(w *Webview, s string) { got = append(got, s) }).OnPermissionRequest(func(*Webview, rt.PermissionKind) rt.PermissionResponse {
		got = append(got, "permission")
		return rt.PermissionResponseDefault
	})
	p, e := b.pending(v)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	if !p.NavigationHandler(u) {
		t.Fatal("navigation")
	}
	if runtime.GOOS != "android" && runtime.GOOS != "ios" && p.NewWindowHandler(u, rt.NewWindowFeatures{}) != (rt.NewWindowResponseCreate{WindowID: 1}) {
		t.Fatal("wrong window")
	}
	p.OnPageLoadHandler(u, rt.PageLoadEventFinished)
	p.DocumentTitleChangedHandler("title")
	dest := ""
	if !p.DownloadHandler(rt.DownloadEventRequested{Destination: &dest}) || dest != "chosen" {
		t.Fatal(dest)
	}
	p.PermissionRequestHandler(rt.PermissionKindCamera)
	if e := v.Close(); e != nil {
		t.Fatal(e)
	}
	p.OnPageLoadHandler(u, rt.PageLoadEventFinished)
	p.DocumentTitleChangedHandler("late")
	if p.DownloadHandler(rt.DownloadEventFinished{}) || p.PermissionRequestHandler(rt.PermissionKindCamera) != rt.PermissionResponseDefault {
		t.Fatal("closed callback")
	}
	if strings.Join(got, ",") != "nav,page,title,download,permission" || len(d.calls) != 1 {
		t.Fatal(got, d.calls)
	}
}
func TestWebviewInvokeLifetime(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, d := testView(t)
	var resolver ipc.InvokeResolver
	calls, replies := 0, 0
	v.manager().invoke = func(i ipc.Invoke) bool { calls++; resolver = i.Resolver; return true }
	reply := func(_ ipc.Webview, cmd string, r ipc.InvokeResponse, success, failure ipc.CallbackFn) {
		replies++
		if cmd != "hello" || success != 5 || failure != 6 {
			t.Error(cmd, success, failure)
		}
		if r.IsErr != (replies == 1) {
			t.Error(r)
		}
	}
	req := ipc.InvokeRequest{URL: viewURL(t, "https://example.org"), Command: "hello", Callback: 5, Error: 6}
	d.url = req.URL.String()
	v.OnMessage(req, reply)
	if calls != 0 || replies != 0 {
		t.Fatal("wrong key")
	}
	req.InvokeKey = "test"
	req.Sender = ipc.CommittedSender{Label: v.Label(), URL: req.URL.String(), MainFrame: true}
	v.OnMessage(req, reply)
	if calls != 0 || replies != 1 {
		t.Fatal("remote")
	}
	req.URL, _ = v.manager().AppURL(false)
	req.Sender.URL = req.URL.String()
	d.url = req.URL.String()
	v.OnMessage(req, reply)
	if calls != 1 || replies != 1 {
		t.Fatal(calls, replies)
	}
	if e := v.Close(); e != nil {
		t.Fatal(e)
	}
	newer, _ := newWebview(v.Window(), v.detached, false)
	v.manager().webviews["main"] = newer
	if !v.Equal(newer) || v.IsRegistered() || !newer.IsRegistered() {
		t.Fatal("label reuse")
	}
	if e := resolver.ResolveAny("ok"); e != nil || replies != 2 {
		t.Fatal(e, replies)
	}
	if !errors.Is(resolver.Reject("again"), ipc.ErrResolverConsumed) {
		t.Fatal("second reply")
	}
}
func TestWebviewWindowDelegation(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, d := testView(t)
	w := pairWindowView(v.Window(), v)
	other := &Window{managerRef: v.Window().managerRef, detached: rt.DetachedWindow{ID: 7, Label: "other"}}
	d.fail = errors.New("runtime")
	if v.Reparent(other) == nil || v.Window() != other || d.parent != 7 || w.Window == other || w.Label() != "main" || w.ResourcesTable() != v.ResourcesTable() {
		t.Fatal("reparent")
	}
	if v.Close() == nil || v.IsRegistered() {
		t.Fatal("failed close")
	}
	d.fail = nil
	d.calls = nil
	if e := w.SetBackgroundColor(nil); e != nil {
		t.Fatal(e)
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(d.calls, []string{"window color", "view color", "window close"}) {
		t.Fatal(d.calls)
	}
	cookie, e := w.Cookies()
	if e != nil || len(cookie) != 1 {
		t.Fatal(e)
	}
	got := ""
	if e := w.EvalWithCallback("1", func(s string) { got = s }); e != nil {
		t.Fatal(e)
	}
	d.callback("result")
	if got != "result" {
		t.Fatal(got)
	}
}
func TestWebviewRecording(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	data, e := os.ReadFile("testdata/webview/record.json")
	if e != nil {
		t.Fatal(e)
	}
	var recorded struct {
		Label, Src              string
		Scripts                 [][]any
		Order                   []string
		Focus, Auto, Permission bool
	}
	if e = json.Unmarshal(data, &recorded); e != nil {
		t.Fatal(e)
	}
	h, b, r := recordingApp(t)
	var order []string
	h.core.plugins.replace("trace", &Plugin{Name: "trace", WindowCreated: func(*Window) { order = append(order, "window") }, WebviewCreated: func(*Webview) { order = append(order, "webview") }})
	pair, e := NewWebviewWindowBuilder(h, "main", tauriutils.DefaultWebviewUrl()).DataDirectory(t.TempDir()).InitializationScript("one").InitializationScriptForAllFrames("two").InitializationScript("three").Focused(false).AutoResize().OnNavigation(func(*url.URL) bool { order = append(order, "navigation"); return true }).OnPageLoad(func(*WebviewWindow, PageLoadPayload) { order = append(order, "page") }).Build()
	if e != nil {
		t.Fatal(e)
	}
	v := pair.Webview
	a := r.attrs
	if len(a.InitializationScripts) != 7 || b.focus != recorded.Focus || r.permission != recorded.Permission {
		t.Fatal(len(a.InitializationScripts), b.focus, r.permission)
	}
	for i, script := range a.InitializationScripts {
		if script.InvokeKeyScript != (i == 1) || script.InvokeKeyScript && !script.ForMainFrameOnly {
			t.Fatal("wrong key script marker", i)
		}
	}
	a.InitializationScripts = a.InitializationScripts[4:]
	var scripts [][]any
	for _, s := range a.InitializationScripts {
		scripts = append(scripts, []any{s.Script, s.ForMainFrameOnly})
	}
	if !reflect.DeepEqual(scripts, recorded.Scripts) || a.Focus != recorded.Focus || a.AutoResize != recorded.Auto || v.Label() != recorded.Label {
		t.Fatal(scripts, recorded)
	}
	src, e := v.ConvertFileSrc("a b/c", nil)
	if runtime.GOOS == "windows" || runtime.GOOS == "android" {
		recorded.Src = strings.Replace(recorded.Src, "asset://localhost", "http://asset.localhost", 1)
	}
	if e != nil || src != recorded.Src {
		t.Fatal(src, e, recorded.Src)
	}
	if _, e = v.ConvertFileSrc(string([]byte{255}), nil); e == nil {
		t.Fatal("invalid UTF-8")
	}
	if !reflect.DeepEqual(recorded.Order, order) {
		t.Fatal(recorded.Order)
	}
}

type recordingFactory struct {
	rt.RuntimeType
	b *recordingBuilder
}
type recordingBuilder struct {
	rt.WindowBuilder
	focus     bool
	closed    int
	parent    uintptr
	owner     uintptr
	transient any
	cfg       *tauriutils.WindowConfig
}

func (f recordingFactory) NewWindowBuilder() rt.WindowBuilder { return f.b }
func (f recordingFactory) NewWindowBuilderWithConfig(c *tauriutils.WindowConfig) rt.WindowBuilder {
	cp := *c
	f.b.cfg = &cp
	f.b.focus = c.Focus
	return f.b
}
func (b *recordingBuilder) GetTheme() *tauriutils.Theme     { return nil }
func (b *recordingBuilder) Focused(v bool) rt.WindowBuilder { b.focus = v; return b }
func (b *recordingBuilder) Parent(p uintptr) rt.WindowBuilder {
	b.parent = p
	return b
}
func (b *recordingBuilder) Owner(o uintptr) rt.WindowBuilder {
	b.owner = o
	return b
}
func (b *recordingBuilder) TransientFor(p any) rt.WindowBuilder {
	b.transient = p
	return b
}
func (b *recordingBuilder) Close() { b.closed++ }

// The shared fake supplies the window and view dispatchers. The recording
// handle intercepts the pending value to check its ownership and attributes.
func fakeDispatchers(t *testing.T) (rt.WindowDispatch, rt.WebviewDispatch) {
	t.Helper()
	a, err := fakeBuilder().Build(&Context{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	w, v, err := fakePair(a, "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	return w.Dispatcher(), v.Dispatcher()
}

type recordingHandle struct {
	win  rt.WindowDispatch
	view rt.WebviewDispatch
	rt.RuntimeHandle
	attrs      rt.WebviewAttributes
	fail       error
	permission bool
	hold       bool
	owned      *rt.PendingWindow
}

func (h *recordingHandle) CreateWindow(p *rt.PendingWindow, after func(rt.RawWindow)) (rt.DetachedWindow, error) {
	if h.hold {
		var err error
		h.owned, err = p.Take()
		if err != nil {
			return rt.DetachedWindow{}, err
		}
		p = h.owned
	} else {
		defer p.Close()
	}
	h.attrs = p.Webview.WebviewAttributes
	h.permission = p.Webview.PermissionRequestHandler != nil
	if h.fail != nil {
		return rt.DetachedWindow{}, h.fail
	}
	return rt.DetachedWindow{Label: p.Label, ID: 1, Dispatcher: h.win, Webview: &rt.DetachedWindowWebview{Webview: rt.DetachedWebview{Label: p.Webview.Label, Dispatcher: h.view}, UseHTTPSScheme: h.attrs.UseHTTPSScheme}}, nil
}
func recordingApp(t *testing.T) (*AppHandle, *recordingBuilder, *recordingHandle) {
	v, _ := testView(t)
	h := v.AppHandle()
	m := h.core
	m.webviews = map[string]*Webview{}
	m.windows = map[string]*Window{}
	b := &recordingBuilder{focus: true}
	m.factory = recordingFactory{b: b}
	win, view := fakeDispatchers(t)
	handle := &recordingHandle{win: win, view: view}
	h.handle = handle
	return h, b, handle
}
func TestWebviewWindowBuildFailure(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	h, b, r := recordingApp(t)
	r.fail = errors.New("creation failed")
	releases := 0
	builder := NewWebviewWindowBuilder(h, "main", tauriutils.DefaultWebviewUrl()).DataDirectory(t.TempDir()).WithEnvironment(rt.NewNativeRef("object", nil, func() { releases++ }))
	copy := *builder
	if _, e := builder.Build(); !errors.Is(e, r.fail) {
		t.Fatal(e)
	}
	copy.Close()
	if b.closed != 1 || releases != 1 || len(h.Webviews()) != 0 {
		t.Fatal(b.closed, releases)
	}
}
func TestConfiguredDataDirectoryByVersion(t *testing.T) {
	guitest.Headless(t, "Only constructs pending webviews with an in-memory dispatcher.")
	h, _, _ := recordingApp(t)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	base, err := path.NewPathResolver("", "").LocalDataDir()
	if err != nil {
		t.Fatal(err)
	}
	cfg := tauriutils.DefaultWindowConfig()
	cfg.Label = "documents"
	rel := "profiles/reader"
	cfg.DataDirectory = &rel
	explicit := t.TempDir()
	resolved := filepath.Join(base, cfg.Label, rel)
	for _, tc := range []struct {
		version  string
		override bool
		want     string
	}{
		{"2.12.7", false, ""},
		{"2.13.0", false, resolved},
		{"2.13.1", false, resolved},
		{"", false, resolved},
		{"2.12.7", true, explicit},
		{"2.13.1", true, explicit},
	} {
		h.manager().context.TauriCrateVersion = tc.version
		b, err := WebviewBuilderFromConfig(&cfg)
		if err != nil {
			t.Fatal(err)
		}
		if tc.override {
			b = b.DataDirectory(explicit)
		}
		p, err := b.pending(h)
		if err != nil {
			t.Fatal(err)
		}
		got := p.WebviewAttributes.DataDirectory
		if tc.want == "" && got != nil {
			t.Errorf("%s should reuse the default app data directory, got %q", tc.version, *got)
		}
		if tc.want != "" && (got == nil || *got != tc.want) {
			t.Errorf("%s override=%v got %v, want %q", tc.version, tc.override, got, tc.want)
		}
		p.Close()
	}
	if *cfg.DataDirectory != "profiles/reader" {
		t.Error("changed source config")
	}
}

func TestWebviewConfiguredWindow(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	h, b, r := recordingApp(t)
	cfg := tauriutils.DefaultWindowConfig()
	dir := t.TempDir()
	cfg.DataDirectory = &dir
	h.Config().App.AppDirectoriesOverride = &tauriutils.AppDirectoriesOverride{Root: dir}
	t.Setenv("XDG_DATA_HOME", dir)
	cfg.DataStoreIdentifier = &[16]byte{1, 2, 3}
	cfg.Focus = false
	cfg.Label = "configured"
	w, e := buildConfiguredWindow(&App{managerRef: h.managerRef, appLoop: &appLoop{}}, &cfg)
	if e != nil {
		t.Fatal(e)
	}
	if w.Label() != cfg.Label || w.Webview.Window() != w.Window || b.focus || r.attrs.Focus || r.attrs.DataStoreIdentifier == nil || *r.attrs.DataStoreIdentifier != *cfg.DataStoreIdentifier {
		t.Fatal(w.Label(), r.attrs)
	}
	// An absolute dataDirectory from config must be ignored (never passed through).
	if wb, e := WebviewBuilderFromConfig(&cfg); e != nil {
		t.Fatal(e)
	} else {
		defer wb.Close()
		o := wb.state.Load()
		if o.attrs.DataDirectory != nil {
			t.Fatalf("absolute config dataDirectory = %q, want nil", *o.attrs.DataDirectory)
		}
	}
	// A traversal path from config must also be ignored.
	bad := "../escape"
	cfg.DataDirectory = &bad
	if wb, e := WebviewBuilderFromConfig(&cfg); e != nil {
		t.Fatal(e)
	} else {
		defer wb.Close()
		if got := wb.state.Load().attrs.DataDirectory; got != nil {
			t.Fatalf("traversal config dataDirectory = %q, want nil", *got)
		}
	}
	// A relative safe path resolves under LocalDataDir/<label>/<dir>.
	rel := "profile"
	cfg.DataDirectory = &rel
	if base, e := path.NewPathResolver("", "").LocalDataDir(); e == nil {
		if wb, e := WebviewBuilderFromConfig(&cfg); e != nil {
			t.Fatal(e)
		} else {
			defer wb.Close()
			want := filepath.Join(base, cfg.Label, rel)
			if got := wb.state.Load().attrs.DataDirectory; got == nil || *got != want {
				t.Fatalf("relative config dataDirectory = %v, want %q", got, want)
			}
		}
	}
	// A path set explicitly in code with the builder stays untouched.
	wb := NewWebviewBuilder("code", tauriutils.DefaultWebviewUrl()).DataDirectory(dir)
	defer wb.Close()
	if got := wb.state.Load().attrs.DataDirectory; got == nil || *got != dir {
		t.Fatalf("builder DataDirectory = %v, want %q", got, dir)
	}
}

func (d *viewDispatch) IsDevtoolsOpen() (bool, error) { return true, d.fail }

func TestWebviewListeners(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, d := testView(t)
	name, e := event.NewEventName("updated")
	if e != nil {
		t.Fatal(e)
	}
	target := event.TargetOfWebview(v.Label())
	has := func() bool {
		return v.manager().listeners.HasJSListener(name, func(got event.EventTarget) bool { return got == target })
	}
	d.fail = errors.New("eval")
	if _, e = v.ListenJS(name, target, 5); e == nil || has() || v.IsDevtoolsOpen() {
		t.Fatal("runtime failure ignored")
	}
	d.fail = nil
	id, e := v.ListenJS(name, target, 5)
	if e != nil || !has() || !v.IsDevtoolsOpen() {
		t.Fatal(e)
	}
	if e = v.EmitJS(event.NewEmitArgsStr(name, "null"), []event.EventId{id}); e != nil || !strings.Contains(d.calls[len(d.calls)-1], "updated") {
		t.Fatal(e, d.calls)
	}
	if e = v.UnlistenJS(name, id); e != nil || has() {
		t.Fatal(e)
	}
}
func TestWebviewWindowPendingHooks(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, _ := testView(t)
	var order []string
	add := func(s string) { order = append(order, s) }
	m := v.manager()
	m.hooks.page = func(*Webview, PageLoadPayload) { add("app") }
	m.plugins.replace("trace", &Plugin{Name: "trace", OnPageLoad: func(*Webview, PageLoadPayload) { add("plugin") }, OnNavigation: func(*Webview, *url.URL) bool { add("plugin navigation"); return true }})
	b := NewWebviewWindowBuilder(v, "main", tauriutils.DefaultWebviewUrl()).OnPageLoad(func(w *WebviewWindow, p PageLoadPayload) {
		if w.Window != v.Window() {
			t.Fatal("old window")
		}
		add("page")
	}).OnDocumentTitleChanged(func(w *WebviewWindow, s string) {
		if w.Window != v.Window() {
			t.Fatal("old title window")
		}
		add(s)
	}).OnNavigation(func(*url.URL) bool { add("navigation"); return true }).OnWebResourceRequest(func(req http.Request[[]byte], resp *http.Response[[]byte]) {
		resp.Body = append(resp.Body, req.Body...)
	})
	state := b.take()
	defer state.win.Close()
	p, e := state.view.pending(v)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	m.prepareHooks(p)
	newParent := &Window{managerRef: v.Window().managerRef, detached: rt.DetachedWindow{ID: 8, Label: "moved"}}
	if e = v.Reparent(newParent); e != nil {
		t.Fatal(e)
	}
	u := viewURL(t, "https://example.org")
	if !p.NavigationHandler(u) {
		t.Fatal("navigation rejected")
	}
	p.OnPageLoadHandler(u, rt.PageLoadEventStarted)
	p.DocumentTitleChangedHandler("title")
	resp := http.NewResponse([]byte("a"))
	p.WebResourceRequestHandler(http.NewRequest([]byte("b")), &resp)
	if string(resp.Body) != "ab" || strings.Join(order, ",") != "navigation,plugin navigation,app,plugin,page,title" {
		t.Fatal(order, resp.Body)
	}
}
func TestWebviewPluginDispatch(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, _ := testView(t)
	v.manager().plugins.replace("sample", &Plugin{Name: "sample", ExtendAPI: func(i ipc.Invoke) bool {
		if i.Message.Command() != "run" || !i.HasACL || !reflect.DeepEqual(i.Message.Payload().Raw, []byte{1, 2}) {
			t.Error(i.Message.Command(), i.HasACL)
		}
		if e := i.Resolver.ResolveAny("reply"); e != nil {
			t.Error(e)
		}
		return true
	}})
	req := ipc.InvokeRequest{Command: "plugin:sample|run|ignored", Body: ipc.ProtocolBody{Raw: true, Data: []byte{1, 2}}}
	var reply ipc.ProtocolReply
	v.invoke(req, []acl.ResolvedCommand{{}}, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
		reply = ipc.ProtocolReply{IsErr: r.IsErr, Body: ipc.ProtocolBody{Data: []byte(r.Ok.JSON)}}
	})
	if reply.IsErr || string(reply.Body.Data) != "\"reply\"" {
		t.Fatal(reply)
	}
}

func TestWebviewWindowRetainedPending(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	h, _, r := recordingApp(t)
	r.hold = true
	released := 0
	b := NewWebviewWindowBuilder(h, "main", tauriutils.DefaultWebviewUrl()).DataDirectory(t.TempDir()).WithWebviewConfiguration(rt.NewNativeRef("config", nil, func() { released++ }))
	if _, e := b.Build(); e != nil {
		t.Fatal(e)
	}
	if released != 0 || r.owned == nil || r.owned.Webview.WebviewAttributes.WebviewConfiguration.Get() != "config" {
		t.Fatal("early release", released)
	}
	r.owned.Close()
	r.owned.Close()
	if released != 1 {
		t.Fatal(released)
	}
}

type viewParentDispatch struct {
	view rt.WebviewDispatch
	rt.WindowDispatch
	attrs rt.WebviewAttributes
}

func (d *viewParentDispatch) CreateWebview(p *rt.PendingWebview) (rt.DetachedWebview, error) {
	defer p.Close()
	d.attrs = p.WebviewAttributes
	return rt.DetachedWebview{Label: p.Label, Dispatcher: d.view}, nil
}
func TestWebviewChild(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, _ := testView(t)
	win := v.Window()
	_, view := fakeDispatchers(t)
	d := &viewParentDispatch{view: view}
	win.detached.Dispatcher = d
	pos := dpi.LogicalPosition{X: 12, Y: 14}
	size := dpi.LogicalSize{Width: 70, Height: 80}
	b := NewWebviewBuilder("child", tauriutils.DefaultWebviewUrl()).DataDirectory(t.TempDir()).AutoResize().UseHTTPSScheme(true).AdditionalBrowserArgs("--example").DataStoreIdentifier([16]byte{5})
	child, e := b.Build(win, pos, size)
	if e != nil {
		t.Fatal(e)
	}
	a := d.attrs
	if !child.IsRegistered() || !child.UseHTTPSScheme() || child.Window() != win || a.Bounds == nil || a.Bounds.Position != pos || a.Bounds.Size != size || !a.AutoResize || a.AdditionalBrowserArgs == nil || *a.AdditionalBrowserArgs != "--example" || a.DataStoreIdentifier == nil || a.DataStoreIdentifier[0] != 5 {
		t.Fatal(a)
	}
	if _, e = b.Build(win, pos, size); e == nil {
		t.Fatal("builder reused")
	}
}

func TestWebviewHandlerPanic(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	for _, answered := range []bool{false, true} {
		v, d := testView(t)
		u, err := v.manager().AppURL(false)
		if err != nil {
			t.Fatal(err)
		}
		d.url = u.String()
		v.manager().invoke = func(i ipc.Invoke) bool {
			if answered {
				_ = i.Resolver.ResolveAny("first")
			}
			panic("handler internals")
		}
		calls := 0
		req := ipc.InvokeRequest{Command: "go", InvokeKey: "test", URL: u, Sender: ipc.CommittedSender{Label: v.Label(), URL: u.String(), MainFrame: true}}
		v.OnMessage(req, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
			calls++
			if answered {
				if r.IsErr || r.Ok.JSON != `"first"` {
					t.Error(r)
				}
			} else if !r.IsErr || string(r.Err.Value) != `"Command handler panicked"` {
				t.Error(r)
			}
		})
		if calls != 1 {
			t.Fatal(calls)
		}
	}
}
func TestWebviewCommittedDelivery(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, d := testView(t)
	u, err := v.manager().AppURL(false)
	if err != nil {
		t.Fatal(err)
	}
	d.url = u.String()
	m := v.manager()
	m.context.Dev = true
	calls := 0
	m.invoke = func(i ipc.Invoke) bool { calls++; _ = i.Resolver.ResolveAny(true); return true }
	req := ipc.InvokeRequest{Command: "go", InvokeKey: "test", URL: u}
	var result ipc.InvokeResponse
	reply := func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) { result = r }
	for _, sender := range []ipc.CommittedSender{{}, {Label: v.Label(), URL: u.String()}, {Label: v.Label(), URL: "https://example.org", MainFrame: true}} {
		if sender.URL != "" {
			d.url = sender.URL
		} else {
			d.url = u.String()
		}
		result = ipc.InvokeResponse{}
		req.Sender = sender
		v.OnMessage(req, reply)
		if calls != 0 || !result.IsErr {
			t.Fatal(calls, result)
		}
	}
	d.url = u.String()
	req.Sender = ipc.CommittedSender{Label: v.Label(), URL: u.String(), MainFrame: true}
	v.OnMessage(req, reply)
	if calls != 1 || result.IsErr {
		t.Fatal(calls, result)
	}
	req.Command = "plugin:example|unknown"
	v.OnMessage(req, reply)
	msg := m.context.Authority.ResolveAccessMessage("example", "unknown", v.WindowLabel(), v.Label(), ipc.LocalOrigin())
	var denial string
	if !result.IsErr || json.Unmarshal(result.Err.Value, &denial) != nil || denial != msg {
		t.Fatal(result, denial, msg)
	}
	if v.Dispatch(ipc.AuthorizedInvoke{}, func(ipc.ProtocolReply) { t.Error("zero authorization dispatched") }) {
		t.Error("nobody hears that nothing ran")
	}
}

type argumentView struct {
	*viewDispatch
	removed rt.Cookie
	zoom    float64
	resize  bool
}

func (d *argumentView) DeleteCookie(c rt.Cookie) error { d.removed = c; return d.fail }
func (d *argumentView) SetCookie(rt.Cookie) error      { panic("unexpected SetCookie") }
func (d *argumentView) SetZoom(f float64) error        { d.zoom = f; return d.fail }
func (d *argumentView) SetAutoResize(v bool) error     { d.resize = v; return d.fail }
func TestWebviewDispatcherArguments(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, d := testView(t)
	a := &argumentView{viewDispatch: d}
	v.detached.Dispatcher = a
	pair := pairWindowView(v.Window(), v)
	for _, fail := range []bool{false, true} {
		if fail {
			d.fail = errors.New("dispatcher")
		}
		cookie := rt.Cookie{Name: "name", Value: "value"}
		a.removed = rt.Cookie{}
		if err := pair.DeleteCookie(cookie); (err != nil) != fail || !reflect.DeepEqual(cookie, a.removed) {
			t.Fatal(a.removed, err)
		}
		for _, f := range []float64{0.75, 1.25} {
			if err := pair.SetZoom(f); (err != nil) != fail || a.zoom != f {
				t.Fatal(a.zoom, err)
			}
		}
		for _, resize := range []bool{true, false} {
			if err := v.SetAutoResize(resize); (err != nil) != fail || a.resize != resize {
				t.Fatal(a.resize, err)
			}
		}
	}
}

type openerRef struct{ retains, releases int }

func (o *openerRef) Retain()  { o.retains++ }
func (o *openerRef) Release() { o.releases++ }
func TestWebviewOpenerRelease(t *testing.T) {
	o := new(openerRef)
	owner := make(chan func(), 1)
	ref := retainOpener(o, func(f func()) error { owner <- f; return nil })
	done := make(chan struct{})
	go func() { defer close(done); ref.Release(); ref.Release() }()
	<-done
	if o.retains != 1 || o.releases != 0 || len(owner) != 1 {
		t.Fatal(o)
	}
	(<-owner)()
	if o.releases != 1 {
		t.Fatal(o)
	}
}

func TestWebviewSimpleFullscreen(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	saveWindowGOOS(t, "darwin")
	_, win, d, _, _ := newTestWindowEnv(t, "main")
	v, err := newWebview(win, rt.DetachedWebview{Label: "main", Dispatcher: &viewDispatch{}}, false)
	if err != nil {
		t.Fatal(err)
	}
	pair := pairWindowView(win, v)
	if err := pair.SetSimpleFullscreen(true); err != nil || d.calls[len(d.calls)-1] != "SetSimpleFullscreen(true)" {
		t.Fatal(err, d.calls)
	}
}

func TestWebviewReadyHookRetiresOwner(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	for _, stage := range []string{"window", "webview"} {
		t.Run(stage, func(t *testing.T) {
			h, _, _ := recordingApp(t)
			m := h.core
			views := 0
			m.plugins.replace("close", &Plugin{Name: "close", WindowCreated: func(w *Window) {
				if stage == "window" {
					m.OnWindowClose(w.Label())
				}
			}, WebviewCreated: func(v *Webview) {
				views++
				if stage == "webview" {
					m.OnWindowClose(v.WindowLabel())
				}
			}})
			result, err := NewWebviewWindowBuilder(h, "main", tauriutils.DefaultWebviewUrl()).DataDirectory(t.TempDir()).Build()
			if err == nil || result != nil || len(h.Windows()) != 0 || len(h.Webviews()) != 0 || len(m.preparing) != 0 {
				t.Fatal(result, err, h.Windows(), h.Webviews())
			}
			if (views == 1) != (stage == "webview") {
				t.Fatal(views)
			}
		})
	}
}

type viewResource struct{ closed int }

func (*viewResource) ResourceName() string { return "test" }
func (r *viewResource) Close()             { r.closed++ }
func TestWebviewTerminalMove(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, d := testView(t)
	r := new(viewResource)
	v.ResourcesTable().Add(r)
	q := v.ChannelQueue()
	q.Insert(v.Label(), ipc.NewInvokeResponseBodyJSON("null"))
	name, _ := event.NewEventName("message")
	target := event.TargetOfWebview(v.Label())
	if _, err := v.ListenJS(name, target, 5); err != nil {
		t.Fatal(err)
	}
	old := pairWindowView(v.Window(), v)
	d.fail = errors.New("destination closed")
	if err := v.Reparent(&Window{detached: rt.DetachedWindow{Label: "gone", ID: 9}}); err == nil {
		t.Fatal("move succeeded")
	}
	if v.IsRegistered() || old.Window == v.Window() || r.closed != 1 || q.Len(v.Label()) != 0 || v.manager().listeners.HasJSListener(name, func(t event.EventTarget) bool { return t == target }) {
		t.Fatal("terminal move left registered state")
	}
}

func TestWebviewLateGeneration(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, _ := testView(t)
	m := v.manager()
	var callbacks int
	late := func(w *Webview) { callbacks++; _ = w.Close() }
	p, err := NewWebviewBuilder(v.Label(), tauriutils.DefaultWebviewUrl()).OnDocumentTitleChanged(func(w *Webview, _ string) { late(w) }).OnPageLoad(func(w *Webview, _ PageLoadPayload) { late(w) }).OnDownload(func(w *Webview, _ rt.DownloadEvent) bool { late(w); return true }).OnPermissionRequest(func(w *Webview, _ rt.PermissionKind) rt.PermissionResponse {
		late(w)
		return rt.PermissionResponseDefault
	}).pending(v)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	m.hooks.page = func(w *Webview, _ PageLoadPayload) { late(w) }
	m.prepareHooks(p)
	if err = v.Close(); err != nil {
		t.Fatal(err)
	}
	replacement, err := newWebview(v.Window(), rt.DetachedWebview{Label: v.Label(), Dispatcher: &viewDispatch{}}, false)
	if err != nil {
		t.Fatal(err)
	}
	m.webviews[v.Label()] = replacement
	r := new(viewResource)
	replacement.ResourcesTable().Add(r)
	p.DocumentTitleChangedHandler("stale")
	p.OnPageLoadHandler(viewURL(t, "https://example.org"), rt.PageLoadEventFinished)
	p.DownloadHandler(rt.DownloadEventFinished{})
	p.PermissionRequestHandler(rt.PermissionKindCamera)
	if err = v.Close(); err != nil || callbacks != 0 || r.closed != 0 || !replacement.IsRegistered() {
		t.Fatal(err, callbacks, r.closed)
	}
}

func TestInstalledWebviewSender(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	v, d := testView(t)
	m := v.manager()
	local, err := m.AppURL(false)
	if err != nil {
		t.Fatal(err)
	}
	remote := viewURL(t, "https://example.org/committed")
	allowNavigation := false
	p, err := NewWebviewBuilder(v.Label(), tauriutils.DefaultWebviewUrl()).OnNavigation(func(*url.URL) bool { return allowNavigation }).pending(v)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := m.prepareBoundProtocols(p, local, v.identity); err != nil {
		t.Fatal(err)
	}
	v.identity.documents = ipc.NewDocuments(v.Label())
	m.prepareHooks(p)
	calls := 0
	m.invoke = func(i ipc.Invoke) bool { calls++; _ = i.Resolver.ResolveAny(true); return true }
	serial := 0
	send := func(committed *url.URL, main bool, wantCalls int) {
		t.Helper()
		serial++
		document := fmt.Sprintf("%032x", serial)
		if committed != nil {
			announcement := v.identity.documents.Prefix() + document + ":" + committed.String()
			message, e := http.BuildRequest(http.NewRequestBuilder().URI(committed.String()).Extension(ipc.CommittedSender{Label: v.Label(), URL: committed.String(), MainFrame: main}), announcement)
			if e != nil {
				t.Fatal(e)
			}
			p.IpcHandler(rt.DetachedWebview{Label: v.Label()}, message)
		}
		if committed == nil || !main { // the system never named such a document, so do not wait for it
			document = ""
		}
		builder := http.NewRequestBuilder().Header(ipc.DocumentHeader, document).URI("ipc://localhost/read").Method("POST").Header("Origin", local.String()).Header("Tauri-Invoke-Key", m.InvokeKey()).Header("Tauri-Callback", "1").Header("Tauri-Error", "2")
		r, e := http.BuildRequest(builder, []byte{})
		if e != nil {
			t.Fatal(e)
		}
		replies := 0
		p.UriSchemeProtocols["ipc"](v.Label(), r, func(http.Response[[]byte]) { replies++ })
		if replies != 1 || calls != wantCalls {
			t.Fatal(replies, calls, wantCalls)
		}
	}
	send(nil, true, 0)
	send(remote, true, 0)
	if got := strings.Join(d.calls, ";"); strings.Contains(got, "console.error") {
		t.Fatal("an announcement is taken for a command: ", got)
	}
	if p.NavigationHandler(local) {
		t.Fatal("navigation should be cancelled")
	}
	send(remote, true, 0)
	allowNavigation = true
	if !p.NavigationHandler(local) {
		t.Fatal("navigation should start")
	}
	p.OnPageLoadHandler(local, rt.PageLoadEventStarted)
	send(remote, true, 0)
	send(local, false, 0)
	send(local, true, 1)
	if err := v.Close(); err != nil {
		t.Fatal(err)
	}
	replacement, err := newWebview(v.Window(), v.detached, false)
	if err != nil {
		t.Fatal(err)
	}
	m.webviews[v.Label()] = replacement
	send(local, true, 1)
}

func TestLocalParts(t *testing.T) {
	v, _ := testView(t)
	dev := "https://example.org:8443/a"
	v.manager().context.Dev = true
	v.Config().Build.DevURL = &dev
	for _, s := range []string{"https://localhost/", "ftp://tauri.localhost/", "ftp://notes.localhost/", "https://example.org:9443/"} {
		if u := viewURL(t, s); v.localURL(u, false) || v.localURL(u, true) {
			t.Error(s)
		}
	}
}

type countingWindow struct {
	rt.WindowDispatch
	destroyed int
	fail      error
	listeners []func(rt.WindowEvent)
}

func (w *countingWindow) OnWindowEvent(f func(rt.WindowEvent)) rt.WindowEventID {
	w.listeners = append(w.listeners, f)
	return w.WindowDispatch.OnWindowEvent(f)
}

func (w *countingWindow) Destroy() error {
	w.destroyed++
	if w.fail != nil {
		return w.fail
	}
	return w.WindowDispatch.Destroy()
}

func TestWebviewBuildClosesUnpairedWindow(t *testing.T) {
	guitest.Headless(t, "The shared fake runtime owns both dispatchers.")
	for _, stage := range []string{"tauri://webview-created", "tauri://window-created"} {
		for _, refused := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/refused=%t", stage, refused), func(t *testing.T) {
				h, _, r := recordingApp(t)
				window := &countingWindow{WindowDispatch: r.win}
				if refused {
					window.fail = errors.New("destroy rejected")
				}
				r.win = window
				resource := new(viewResource)
				hit := false
				_, err := h.OnceAny(stage, func(event.Event) {
					hit = true
					h.GetWindow("main").ResourcesTable().Add(resource)
					h.core.OnWebviewClose("main")
				})
				if err != nil {
					t.Fatal(err)
				}
				build := func() (*WebviewWindow, error) {
					return NewWebviewWindowBuilder(h, "main", tauriutils.DefaultWebviewUrl()).DataDirectory(t.TempDir()).Build()
				}
				pair, err := build()
				if !hit || err == nil || pair != nil || len(h.Webviews()) != 0 || window.destroyed != 1 {
					t.Fatal(hit, err, pair, len(h.Webviews()), window.destroyed)
				}
				if refused {
					if !errors.Is(err, window.fail) {
						t.Fatal(err)
					}
				} else {
					old := h.GetWindow("main")
					if old == nil || resource.closed != 0 {
						t.Fatal("released before Destroyed")
					}
					if next, err := build(); err == nil || next != nil || h.GetWindow("main") != old {
						t.Fatal("label reused before Destroyed")
					}
					app := &App{managerRef: h.managerRef}
					app.dispatch(rt.RunEventWindowEvent{Label: "main", Event: rt.WindowEventDestroyed{}}, nil)
					for _, f := range window.listeners {
						f(rt.WindowEventDestroyed{})
					}
				}
				if len(h.Windows()) != 0 || resource.closed != 1 {
					t.Fatal(len(h.Windows()), resource.closed)
				}
				r.win, r.view = fakeDispatchers(t)
				next, err := build()
				if err != nil || next == nil || h.GetWindow("main") != next.Window || next.Window.isClosed() || len(h.Webviews()) != 1 {
					t.Fatal("label unavailable after cleanup", err)
				}
			})
		}
	}
}

type routedView struct{ *viewDispatch }

func (d *routedView) Print() error                  { return d.EvalScript("print") }
func (d *routedView) Reload() error                 { return d.EvalScript("reload") }
func (d *routedView) Show() error                   { return d.EvalScript("show") }
func (d *routedView) Hide() error                   { return d.EvalScript("hide") }
func (d *routedView) ClearAllBrowsingData() error   { return d.EvalScript("clear") }
func (d *routedView) OpenDevtools()                 { _ = d.EvalScript("open tools") }
func (d *routedView) CloseDevtools()                { _ = d.EvalScript("close tools") }
func (d *routedView) IsDevtoolsOpen() (bool, error) { return true, d.EvalScript("tools open") }
func (d *routedView) CookiesForURL(u *url.URL) ([]rt.Cookie, error) {
	return []rt.Cookie{{Name: "session"}}, d.EvalScript(u.String())
}

func TestWebviewPairRoutes(t *testing.T) {
	guitest.Headless(t, "Both dispatchers record calls without a native window.")
	app, w, wd, factory, _ := newTestWindowEnv(t, "main")
	b := NewWebviewWindowBuilder(app, "next", tauriutils.DefaultWebviewUrl())
	before := len(factory.lastBuilder.calls)
	b = b.InnerSize(101, 207).MinInnerSize(3, 5).MaxInnerSize(808, 909).AlwaysOnBottom(true).AlwaysOnTop(false).Minimizable(false).OwnerRaw(41).ParentRaw(43).Incognito(true).Devtools(false)
	want := []string{"InnerSize(101,207)", "MinInnerSize(3,5)", "MaxInnerSize(808,909)", "AlwaysOnBottom(true)", "AlwaysOnTop(false)", "Minimizable(false)", "Owner(41)", "Parent(43)"}
	if got := factory.lastBuilder.calls[before:]; !reflect.DeepEqual(want, got) {
		t.Fatal(got)
	}
	opts := b.take()
	defer opts.win.Close()
	p, err := opts.view.pending(app)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if a := p.WebviewAttributes; !a.Incognito || a.Devtools == nil || *a.Devtools {
		t.Fatal("incorrect browsing configuration")
	}
	d := &routedView{&viewDispatch{}}
	v, err := newWebview(w, rt.DetachedWebview{Label: "main", Dispatcher: d}, false)
	if err != nil {
		t.Fatal(err)
	}
	pair := pairWindowView(w, v)
	for _, fail := range []bool{false, true} {
		if fail {
			d.fail = errors.New("failed")
			wd.err = d.fail
		}
		for _, tc := range []struct {
			want  string
			calls *[]string
			run   func() error
		}{
			{"Show", &wd.calls, pair.Show}, {"Hide", &wd.calls, pair.Hide},
			{"SetMinimizable(false)", &wd.calls, func() error { return pair.SetMinimizable(false) }},
			{"SetAlwaysOnTop(true)", &wd.calls, func() error { return pair.SetAlwaysOnTop(true) }},
			{"SetAlwaysOnBottom(false)", &wd.calls, func() error { return pair.SetAlwaysOnBottom(false) }},
			{"show", &d.calls, v.Show}, {"hide", &d.calls, v.Hide}, {"print", &d.calls, pair.Print},
			{"reload", &d.calls, pair.Reload}, {"clear", &d.calls, pair.ClearAllBrowsingData},
		} {
			start := len(*tc.calls)
			if e := tc.run(); (e != nil) != fail || !reflect.DeepEqual((*tc.calls)[start:], []string{tc.want}) {
				t.Fatal(tc.want, e, *tc.calls)
			}
		}
		d.calls = nil
		pair.OpenDevtools()
		if pair.IsDevtoolsOpen() == fail {
			t.Fatal("devtools result")
		}
		pair.CloseDevtools()
		u := viewURL(t, "https://example.org/path")
		cookies, e := pair.CookiesForURL(u)
		if (e != nil) != fail || !fail && (len(cookies) != 1 || cookies[0].Name != "session") || !reflect.DeepEqual(d.calls, []string{"open tools", "tools open", "close tools", u.String()}) {
			t.Fatal(d.calls, cookies, e)
		}
	}
}

func TestWebviewReplyGeneration(t *testing.T) {
	guitest.Headless(t, "A retained fake resolver is completed after a document change.")
	v, d := testView(t)
	m := v.manager()
	u, err := m.AppURL(false)
	if err != nil {
		t.Fatal(err)
	}
	current := true
	req := ipc.InvokeRequest{Command: "go", InvokeKey: "test", URL: u, Sender: ipc.CommittedSender{Label: v.Label(), URL: u.String(), MainFrame: true, IsCurrent: func() bool { return current }}}
	var held ipc.InvokeResolver
	m.invoke = func(i ipc.Invoke) bool { held = i.Resolver; return true }
	v.OnMessage(req, func(ipc.Webview, string, ipc.InvokeResponse, ipc.CallbackFn, ipc.CallbackFn) {
		t.Error("late delivery")
	})
	current = false
	if err := held.ResolveAny(true); err != nil {
		t.Fatal(err)
	}
	d.fail = errors.New("close refused")
	if v.Close() == nil || !v.IsRegistered() {
		t.Fatal("failed close retired the view")
	}
}

func TestWebviewChildLosesOwnerInReadyHook(t *testing.T) {
	guitest.Headless(t, "An in-memory child dispatcher records attachment cleanup.")
	for _, removed := range []string{"owner", "child"} {
		t.Run(removed, func(t *testing.T) {
			v, _ := testView(t)
			win, m := v.Window(), v.manager()
			_, base := fakeDispatchers(t)
			child := &viewDispatch{WebviewDispatch: base}
			win.detached.Dispatcher = &viewParentDispatch{view: child}
			resource := new(viewResource)
			m.plugins.replace("retire", &Plugin{Name: "retire", WebviewCreated: func(view *Webview) {
				view.ResourcesTable().Add(resource)
				// Simulate removal from the registry before the close event.
				m.mu.Lock()
				if removed == "owner" {
					delete(m.windows, win.Label())
				} else {
					delete(m.webviews, view.Label())
				}
				m.mu.Unlock()
			}})
			b := NewWebviewBuilder("child", tauriutils.DefaultWebviewUrl()).DataDirectory(t.TempDir())
			got, err := b.Build(win, dpi.LogicalPosition{}, dpi.LogicalSize{})
			if err == nil || got != nil || m.GetWebview("child") != nil || len(m.preparing) != 0 ||
				resource.closed != 1 || !reflect.DeepEqual(child.calls, []string{"close"}) {
				t.Fatal(err, got, resource.closed, child.calls)
			}
		})
	}
}

func TestCreateWebviewWindowFromConfigAndPlugin(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	h, b, r := recordingApp(t)
	dir := t.TempDir()
	h.Config().App.AppDirectoriesOverride = &tauriutils.AppDirectoriesOverride{Root: dir}
	t.Setenv("XDG_DATA_HOME", dir)

	// Valid creation via AppHandle.CreateWebviewWindowFromConfig passes config through.
	cfg := tauriutils.DefaultWindowConfig()
	cfg.Label = "first"
	cfg.Title = "First"
	cfg.Width = 500
	cfg.Height = 350
	cfg.DataDirectory = &dir
	cfg.Focus = false
	if err := h.CreateWebviewWindowFromConfig(cfg); err != nil {
		t.Fatalf("CreateWebviewWindowFromConfig(first): %v", err)
	}
	if h.GetWindow("first") == nil || h.GetWebview("first") == nil {
		t.Fatalf("expected window and webview 'first' to be registered")
	}
	if b.cfg == nil || b.cfg.Title != "First" || b.cfg.Width != 500 || b.cfg.Height != 350 || b.focus || r.attrs.Focus {
		t.Fatalf("config not passed through: cfg=%+v focus=%v attrsFocus=%v", b.cfg, b.focus, r.attrs.Focus)
	}

	// Missing parent fails with ErrKindWindowNotFound on desktop.
	if isDesktopOS(windowGOOS) {
		missingParent := "nope"
		pcfg := tauriutils.DefaultWindowConfig()
		pcfg.Label = "child-missing"
		pcfg.Parent = &missingParent
		pcfg.DataDirectory = &dir
		err := h.CreateWebviewWindowFromConfig(pcfg)
		var te *Error
		if !errors.As(err, &te) || te.Kind != ErrKindWindowNotFound {
			t.Fatalf("missing parent err = %v, want ErrKindWindowNotFound", err)
		}

		// Existing parent succeeds and attaches parent handle.
		if win := h.GetWindow("first"); win != nil {
			win.detached.Dispatcher = parentRawDispatch{WindowDispatch: win.detached.Dispatcher, raw: 0x1234}
		}
		existingParent := "first"
		pcfg.Label = "child-ok"
		pcfg.Parent = &existingParent
		if err := h.CreateWebviewWindowFromConfig(pcfg); err != nil {
			t.Fatalf("existing parent err = %v", err)
		}
		if h.GetWindow("child-ok") == nil || h.GetWebview("child-ok") == nil || (b.parent == 0 && b.owner == 0 && b.transient == nil) {
			t.Fatalf("expected child-ok registered with parent, got win=%v wv=%v parent=%#x owner=%#x transient=%v", h.GetWindow("child-ok"), h.GetWebview("child-ok"), b.parent, b.owner, b.transient)
		}
	}

	// Through plugin:webview|create_webview_window with real *AppHandle.
	wp, err := webviewPlugin()
	if err != nil {
		t.Fatal(err)
	}
	caller := h.GetWebview("first")

	// Rejects unknown fields from page JSON.
	_, resp, got := dispatchPlugin(t, wp, caller, "plugin:webview|create_webview_window", []byte(`{"options":{"label":"bad","disableIpc":true}}`))
	if !got || !resp.IsErr || !strings.Contains(resp.Err.Error(), "unknown field `disableIpc`") {
		t.Fatalf("unknown field resp = (%v, %+v)", got, resp)
	}

	// Rejects duplicate webview label.
	_, resp, got = dispatchPlugin(t, wp, caller, "plugin:webview|create_webview_window", []byte(`{"options":{"label":"first"}}`))
	if !got || !resp.IsErr || resp.Err.Error() != "a webview with label `first` already exists" {
		t.Fatalf("dup webview resp = (%v, %+v)", got, resp)
	}

	// Rejects duplicate window label (window without matching webview).
	winOnly := &Window{managerRef: h.managerRef, detached: rt.DetachedWindow{Label: "winonly"}}
	h.core.mu.Lock()
	h.core.windows["winonly"] = winOnly
	h.core.mu.Unlock()
	_, resp, got = dispatchPlugin(t, wp, caller, "plugin:webview|create_webview_window", []byte(`{"options":{"label":"winonly"}}`))
	if !got || !resp.IsErr || resp.Err.Error() != "a window with label `winonly` already exists" {
		t.Fatalf("dup window resp = (%v, %+v)", got, resp)
	}

	// Creates second window/webview with page options via plugin command.
	body := fmt.Sprintf(`{"options":{"label":"second","title":"Second","width":420,"height":320,"x":30,"y":60,"resizable":false,"dataDirectory":%q}}`, dir)
	_, resp, got = dispatchPlugin(t, wp, caller, "plugin:webview|create_webview_window", []byte(body))
	if !got || resp.IsErr {
		t.Fatalf("create second resp = (%v, %+v)", got, resp)
	}
	if h.GetWindow("second") == nil || h.GetWebview("second") == nil {
		t.Fatalf("expected 'second' window and webview registered")
	}
	if b.cfg == nil || b.cfg.Label != "second" || b.cfg.Title != "Second" || b.cfg.Width != 420 || b.cfg.Height != 320 || b.cfg.Resizable {
		t.Fatalf("second config mismatch: %+v", b.cfg)
	}
}

type parentRawDispatch struct {
	rt.WindowDispatch
	raw uintptr
}

type parentRawHandle uintptr

func (h parentRawHandle) HWND() uintptr     { return uintptr(h) }
func (h parentRawHandle) NSWindow() uintptr { return uintptr(h) }

func (d parentRawDispatch) WindowHandle() (any, error) {
	return parentRawHandle(d.raw), nil
}

func (d parentRawDispatch) GTKWindow() (any, error) {
	return d.raw, nil
}

type applicationCommandHost struct {
	DesktopIPC
	handle func(ipc.InvokeRequest, ipc.InvokeResolver) bool
}

func (h applicationCommandHost) Invoke(_ *Webview, r ipc.InvokeRequest, resolver ipc.InvokeResolver, next func([]byte, ipc.InvokeResolver) bool) bool {
	if next != nil {
		panic("application command received a plugin")
	}
	return h.handle(r, resolver)
}

func TestApplicationCommandHostFallback(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	for _, handled := range []bool{true, false} {
		v, _ := testView(t)
		hostCalls, fallbackCalls := 0, 0
		v.manager().context.DesktopIPC = applicationCommandHost{handle: func(r ipc.InvokeRequest, resolver ipc.InvokeResolver) bool {
			hostCalls++
			if r.Command != "send" || string(r.Body.Data) != `{"a":2}` {
				t.Fatal(r.Command, string(r.Body.Data))
			}
			if handled {
				_ = resolver.ResolveAny("host")
			}
			return handled
		}}
		v.manager().invoke = func(i ipc.Invoke) bool {
			fallbackCalls++
			if i.Message.Command() != "send" || string(i.Message.Payload().JSON) != `{"a":2}` {
				t.Fatal("fallback lost the request")
			}
			_ = i.Resolver.ResolveAny("fallback")
			return true
		}
		req := ipc.InvokeRequest{Command: "send", Body: ipc.ProtocolBody{Data: []byte(`{"a":2}`)}}
		var replies []string
		v.invoke(req, nil, func(_ ipc.Webview, _ string, r ipc.InvokeResponse, _, _ ipc.CallbackFn) {
			replies = append(replies, r.Ok.JSON)
		})
		want, calls := `"host"`, 0
		if !handled {
			want, calls = `"fallback"`, 1
		}
		if hostCalls != 1 || fallbackCalls != calls || len(replies) != 1 || replies[0] != want {
			t.Fatalf("handled=%t host=%d fallback=%d replies=%v", handled, hostCalls, fallbackCalls, replies)
		}
	}
}

func TestWebviewWindowProfileOptions(t *testing.T) {
	guitest.Headless(t, "The webview and window dispatchers are in-memory fakes.")
	h, _, r := recordingApp(t)
	data := [16]byte{0: 34, 15: 255}
	profile := [16]byte{1: 18, 14: 203}
	w, err := NewWebviewWindowBuilder(h, "reader", tauriutils.DefaultWebviewUrl()).
		DataDirectory(t.TempDir()).
		DataStoreIdentifier(data).
		BrowserAcceleratorKeys(false).
		ProfileIdentifier(profile).Build()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Destroy()
	if r.attrs.DataStoreIdentifier == nil || *r.attrs.DataStoreIdentifier != data ||
		r.attrs.ProfileIdentifier == nil || *r.attrs.ProfileIdentifier != profile || r.attrs.BrowserAcceleratorKeys {
		t.Fatalf("data store %v, profile %v, accelerators %v", r.attrs.DataStoreIdentifier, r.attrs.ProfileIdentifier, r.attrs.BrowserAcceleratorKeys)
	}
}
