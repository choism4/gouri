// SPDX-License-Identifier: Apache-2.0 OR MIT

package webkitgtk

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
)

// fake is GTK and WebKitGTK as far as the port sees them. It counts references as GObject does, and an object
// that is used after its last one is an error of the test. At the end nothing may be left.
type fake struct {
	webkit // nil: a method that is not here panics
	t      *testing.T
	thread string

	mu      sync.Mutex
	idle    []func()
	idleErr error

	last    ID
	objects map[ID]*object
	kept    []func() // what the test itself owns

	calls []string
	hook  func(op string) // runs inside of every call

	cookies     []native.Cookie
	cookieErr   error
	noManager   string // the getter that returns 0
	scale       int32
	size        [2]int32
	display     bool
	openErr     error
	noX11Window bool
	geometry    native.WindowGeometry
	x11Windows  map[uintptr]bool // that the port has made
}

type object struct {
	kind     string
	refs     int
	disposed bool
	parent   ID
	fixed    [4]int32
	children []ID
	owns     []ID // given back with the last reference
	on       map[string][]any
	weak     []func()
	props    map[string]string
	named    map[string]ID // not owned twice: in owns too
	headers  [][2]string
	body     []byte
	uris     []string
	scripts  []string
	media    [2]bool
	request  native.PermissionRequest
	answers  int
	infos    int
}

func goroutine() string {
	b := make([]byte, 64)
	return string(bytes.Fields(b[:runtime.Stack(b, false)])[1])
}

func newFake(t *testing.T) *fake {
	f := &fake{t: t, thread: goroutine(), last: 0x1000, objects: map[ID]*object{}, scale: 1, size: [2]int32{400, 300},
		display: true, geometry: native.WindowGeometry{X: 1, Y: 2, Width: 300, Height: 200, ScreenWidth: 960, ScreenMillis: 254},
		x11Windows: map[uintptr]bool{}}
	old := sys
	sys = f
	t.Cleanup(func() {
		f.hook = nil
		for _, release := range f.kept {
			release()
		}
		f.loop()
		for id, o := range f.objects {
			if o.refs != 0 {
				t.Errorf("%s %#x still has %d references", o.kind, id, o.refs)
			}
		}
		if len(pages)+len(webviewIDs)+len(schemeRequests)+len(f.x11Windows) != 0 {
			t.Errorf("left: %v %v %v %v", pages, webviewIDs, schemeRequests, f.x11Windows)
		}
		clear(pages)
		clear(webviewIDs)
		clear(schemeRequests)
		sys = old
	})
	return f
}

func (f *fake) make(kind string, owns ...ID) ID {
	f.last += 16
	f.objects[f.last] = &object{kind: kind, refs: 1, on: map[string][]any{}, props: map[string]string{}, owns: owns, named: map[string]ID{}}
	return f.last
}

// own makes something that belongs to the test until its end.
func (f *fake) own(kind string) ID {
	id := f.make(kind)
	f.kept = append(f.kept, func() {
		if !f.objects[id].disposed {
			f.dispose(id)
		}
		f.Unref(id)
	})
	return id
}

func (f *fake) get(op string, id ID) *object {
	f.t.Helper()
	if g := goroutine(); g != f.thread {
		f.t.Errorf("%s on another thread", op)
	}
	o := f.objects[id]
	if o == nil || o.refs <= 0 {
		f.t.Errorf("%s: %#x is not alive", op, id)
		return &object{on: map[string][]any{}, props: map[string]string{}, named: map[string]ID{}}
	}
	return o
}

// use is get for a call that is written down. The application can do anything inside of it.
func (f *fake) use(op string, id ID, args ...any) *object {
	f.t.Helper()
	o := f.get(op, id)
	f.calls = append(f.calls, strings.TrimSpace(op+" "+fmt.Sprintln(args...)))
	if f.hook != nil {
		f.hook(op)
	}
	return o
}

func (f *fake) count(op string) (n int) {
	for _, c := range f.calls {
		if c == op || strings.HasPrefix(c, op+" ") {
			n++
		}
	}
	return n
}

func (f *fake) child(op string, id ID, kind string) ID {
	o := f.get(op, id)
	if f.noManager == op {
		return 0
	}
	if o.named[kind] == 0 {
		o.named[kind] = f.make(kind)
		o.owns = append(o.owns, o.named[kind])
	}
	return o.named[kind]
}

func (f *fake) dispose(id ID) {
	o := f.objects[id]
	if o.disposed {
		return
	}
	o.refs++ // as g_object_run_dispose
	o.disposed = true
	for _, h := range slices.Clone(o.on["destroy"]) {
		h.(func())()
	}
	if o.parent != 0 {
		f.unparent(o.parent, id)
	}
	for _, c := range slices.Clone(o.children) {
		f.dispose(c)
	}
	clear(o.on)
	weak := o.weak
	o.weak = nil
	for _, fn := range weak {
		fn()
	}
	f.Unref(id)
}

func (f *fake) unparent(parent, id ID) {
	p, o := f.objects[parent], f.objects[id]
	i := slices.Index(p.children, id)
	if i < 0 || o.parent != parent {
		f.t.Errorf("%#x is not in %#x", id, parent)
		return
	}
	p.children = slices.Delete(p.children, i, i+1)
	o.parent = 0
	f.Unref(id)
}

func (f *fake) put(parent, id ID) {
	if o := f.objects[id]; o.parent != 0 {
		f.t.Errorf("%#x is in a container already", id)
	}
	f.objects[parent].children = append(f.objects[parent].children, id)
	f.objects[id].parent = parent
	f.Ref(id)
}

func (f *fake) loop() {
	for {
		f.mu.Lock()
		if len(f.idle) == 0 {
			f.mu.Unlock()
			return
		}
		fn := f.idle[0]
		f.idle = f.idle[1:]
		f.mu.Unlock()
		fn()
	}
}

// emit calls the handlers of a signal until one of them says it is enough. The object is alive meanwhile.
func emit[H any](f *fake, id ID, signal string, call func(H) bool) {
	o := f.get(signal, id)
	f.Ref(id)
	defer f.Unref(id)
	for _, h := range slices.Clone(o.on[signal]) {
		if o.disposed && signal != "destroy" || call(h.(H)) {
			return
		}
	}
}

func (f *fake) connect(id ID, signal string, h any) {
	o := f.get("connect "+signal, id)
	o.on[signal] = append(o.on[signal], h)
}

func (f *fake) Ref(id ID) ID {
	if id != 0 {
		f.get("ref", id).refs++
	}
	return id
}

func (f *fake) Unref(id ID) {
	if id == 0 {
		return
	}
	o := f.get("unref", id)
	if o.refs == 1 && !o.disposed {
		f.dispose(id)
	}
	if o.refs--; o.refs == 0 {
		for _, owned := range o.owns {
			f.Unref(owned)
		}
	}
}

func (f *fake) IsMainThread() bool { return goroutine() == f.thread }
func (f *fake) Idle(fn func()) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.idleErr == nil {
		f.idle = append(f.idle, fn)
	}
	return f.idleErr
}

func (f *fake) MainIteration() {
	f.mu.Lock()
	if len(f.idle) == 0 {
		f.mu.Unlock()
		panic("the loop waits for ever")
	}
	fn := f.idle[0]
	f.idle = f.idle[1:]
	f.mu.Unlock()
	fn()
	if f.hook != nil {
		f.hook("MainIteration")
	}
}

func (f *fake) OnDisposed(id ID, fn func()) {
	o := f.get("OnDisposed", id)
	o.weak = append(o.weak, fn)
}
func (f *fake) TypeName(id ID) string { return f.get("TypeName", id).kind }
func (f *fake) IsContainer(id ID) bool {
	return slices.Contains([]string{"GtkBox", "GtkFixed", "GtkWindow", "GtkApplicationWindow"}, f.get("IsContainer", id).kind)
}
func (f *fake) IsApplicationWindow(id ID) bool {
	return id != 0 && f.get("IsApplicationWindow", id).kind == "GtkApplicationWindow"
}
func (f *fake) Version() (uint32, uint32, uint32) { return 2, 44, 1 }

func (f *fake) NewWebsiteDataManager(dir string) ID {
	id := f.make("data manager")
	f.objects[id].props["directory"] = dir
	return id
}
func (f *fake) NewWebContext(manager ID) ID {
	id := f.make("context")
	if manager != 0 {
		o := f.objects[id]
		o.named["data manager"], o.owns = f.Ref(manager), append(o.owns, manager)
	}
	return id
}
func (f *fake) NewEphemeralWebContext() ID {
	id := f.make("context")
	f.objects[id].props["ephemeral"] = "true"
	return id
}
func (f *fake) ContextSwapsProcesses(c ID) bool {
	return f.get("ContextSwapsProcesses", c).props["process swap"] == "true"
}
func (f *fake) ContextSetAutomationAllowed(c ID, on bool)          { f.use("automation", c, on) }
func (f *fake) ContextSetWebExtensionsDirectory(c ID, path string) { f.use("extensions", c, path) }
func (f *fake) ContextSetSystemScrollbars(c ID, on bool)           { f.use("scrollbars", c, on) }
func (f *fake) ContextWebsiteDataManager(c ID) ID {
	return f.child("ContextWebsiteDataManager", c, "data manager")
}
func (f *fake) ContextSecurityManager(c ID) ID {
	return f.child("ContextSecurityManager", c, "security manager")
}
func (f *fake) SecurityRegisterSecure(m ID, scheme string) { f.use("secure", m, scheme) }
func (f *fake) ContextRegisterURIScheme(c ID, scheme string, fn func(ID)) {
	f.use("scheme", c, scheme)
	f.connect(c, "scheme "+scheme, fn)
}
func (f *fake) DataManagerSetProxy(m ID, uri string) { f.use("proxy", m, uri) }
func (f *fake) DataManagerClearAll(m ID)             { f.use("clear", m) }
func (f *fake) DataManagerCookieManager(m ID) ID {
	return f.child("DataManagerCookieManager", m, "cookie manager")
}
func (f *fake) CookieManagerSetTextStorage(m ID, path string) { f.use("cookie file", m, path) }

func (f *fake) NewApplicationInfo(name string, a, b, c uint64) ID {
	id := f.make(fmt.Sprint("info ", name, " ", a, ".", b, ".", c))
	return id
}
func (f *fake) ApplicationInfoUnref(id ID)            { f.Unref(id) }
func (f *fake) OnAutomationStarted(c ID, fn func(ID)) { f.connect(c, "automation-started", fn) }
func (f *fake) SessionSetApplicationInfo(session, info ID) {
	f.use("session info", session, f.get("info", info).kind)
}
func (f *fake) OnCreateWebView(session ID, fn func() ID) { f.connect(session, "create-web-view", fn) }

func (f *fake) OnDownloadStarted(c ID, fn func(ID)) { f.connect(c, "download-started", fn) }
func (f *fake) OnDecideDestination(d ID, fn func(string) bool) {
	f.connect(d, "decide-destination", fn)
}
func (f *fake) OnDownloadFailed(d ID, fn func(*native.Error)) { f.connect(d, "failed", fn) }
func (f *fake) DownloadWebView(d ID) ID                       { return f.get("DownloadWebView", d).named["view"] }
func (f *fake) OnDownloadFinished(d ID, fn func())            { f.connect(d, "finished", fn) }
func (f *fake) DownloadURI(d ID) (string, bool)               { return f.prop(d, "uri") }
func (f *fake) DownloadCancel(d ID)                           { f.use("cancel", d) }
func (f *fake) DownloadSetDestination(d ID, path string) {
	f.use("destination", d, path).props["destination"] = path
}
func (f *fake) DownloadDestination(d ID) (string, bool) { return f.prop(d, "destination") }

func (f *fake) prop(id ID, name string) (string, bool) {
	v, ok := f.get(name, id).props[name]
	return v, ok
}

func (f *fake) SchemeRequestURI(r ID) (string, bool)    { return f.prop(r, "uri") }
func (f *fake) SchemeRequestMethod(r ID) (string, bool) { return f.prop(r, "method") }
func (f *fake) SchemeRequestWebView(r ID) ID            { return f.get("SchemeRequestWebView", r).named["view"] }
func (f *fake) SchemeRequestHeaders(r ID, visit func(name, value string)) {
	for _, header := range f.get("SchemeRequestHeaders", r).headers {
		visit(header[0], header[1])
	}
}
func (f *fake) SchemeRequestBody(r ID) []byte { return f.get("SchemeRequestBody", r).body }
func (f *fake) answer(r ID, args ...any) {
	if o := f.use("answer", r, args...); o.answers > 0 {
		f.t.Error("a request was answered twice")
	} else {
		o.answers++
	}
}
func (f *fake) SchemeRequestFinishURIError(r ID, m string)  { f.answer(r, "error", m) }
func (f *fake) SchemeRequestFinishFileError(r ID, m string) { f.answer(r, "error", m) }
func (f *fake) SchemeRequestFinish(r ID, body []byte, status uint32, kind *string, headers [][2]string) {
	k := "-"
	if kind != nil {
		k = *kind
	}
	f.answer(r, status, k, headers, string(body))
}

func (f *fake) NewWebView(o native.ViewOptions) ID {
	context := o.Context
	if o.Related != 0 {
		context = f.ViewContext(o.Related)
	}
	id := f.make("WebKitWebView", f.Ref(context))
	v := f.objects[id]
	v.named["context"] = context
	if o.Related != 0 {
		settings := f.ViewSettings(o.Related)
		v.named["settings"], v.owns = f.Ref(settings), append(v.owns, settings)
	}
	f.use("new", id, o.Automation, o.AllowAutoplay, o.Related != 0)
	return id
}
func (f *fake) ViewContext(v ID) ID { return f.get("ViewContext", v).named["context"] }
func (f *fake) ViewWebsiteDataManager(v ID) ID {
	return f.ContextWebsiteDataManager(f.ViewContext(v))
}
func (f *fake) ViewDisablePreedit(v ID) { f.use("preedit", v) }
func (f *fake) ViewSetBackgroundColor(v ID, r, g, b, a float64) {
	f.use("color", v, r, g, b, a)
}
func (f *fake) ViewURI(v ID) (string, bool)    { return f.prop(v, "uri") }
func (f *fake) ViewTitle(v ID) (string, bool)  { return f.prop(v, "title") }
func (f *fake) ViewLoadURI(v ID, uri string)   { f.use("load", v, uri).props["uri"] = uri }
func (f *fake) ViewLoadHTML(v ID, html string) { f.use("html", v, html) }
func (f *fake) ViewLoadRequest(v ID, uri string, headers [][2]string) {
	f.use("load", v, uri, headers).props["uri"] = uri
}
func (f *fake) ViewReload(v ID)                  { f.use("reload", v) }
func (f *fake) ViewGoBack(v ID)                  { f.use("back", v) }
func (f *fake) ViewGoForward(v ID)               { f.use("forward", v) }
func (f *fake) ViewCanGoBack(v ID) bool          { return f.use("can back", v).props["back"] != "" }
func (f *fake) ViewCanGoForward(v ID) bool       { return f.use("can forward", v).props["forward"] != "" }
func (f *fake) ViewSetZoomLevel(v ID, z float64) { f.use("zoom", v, z).props["zoom"] = fmt.Sprint(z) }
func (f *fake) ViewZoomLevel(v ID) float64 {
	z := 1.0
	if s := f.get("ViewZoomLevel", v).props["zoom"]; s != "" {
		_, _ = fmt.Sscan(s, &z)
	}
	return z
}
func (f *fake) ViewRunJavaScript(v ID, js string, done func(string)) {
	o := f.use("run", v, js)
	o.scripts = append(o.scripts, js)
	f.Ref(v) // as the GTask
	_ = f.Idle(func() {
		defer f.Unref(v)
		if done == nil {
			return
		}
		if o.disposed {
			done("")
		} else {
			done("=" + js)
		}
	})
}
func (f *fake) ViewPrint(v ID)                                    { f.use("print", v); f.loop() }
func (f *fake) OnClose(v ID, fn func())                           { f.connect(v, "close", fn) }
func (f *fake) OnTitle(v ID, fn func())                           { f.connect(v, "title", fn) }
func (f *fake) OnLoadChanged(v ID, fn func(int))                  { f.connect(v, "load-changed", fn) }
func (f *fake) OnLoadFailed(v ID, fn func(string, *native.Error)) { f.connect(v, "load-failed", fn) }
func (f *fake) OnWebProcessTerminated(v ID, fn func(int))         { f.connect(v, "web-process-terminated", fn) }
func (f *fake) OnCreate(v ID, fn func(ID) ID)                     { f.connect(v, "create", fn) }
func (f *fake) ActionURI(a ID) (string, bool)                     { return f.prop(a, "uri") }
func (f *fake) ActionType(a ID) int {
	n, _ := strconv.Atoi(f.get("ActionType", a).props["type"])
	return n
}
func (f *fake) OnDecidePolicy(v ID, fn func(ID, int) bool) {
	f.connect(v, "decide-policy", fn)
}
func (f *fake) NavigationDecisionURI(d ID) (string, bool) { return f.prop(d, "uri") }
func (f *fake) NavigationDecisionType(d ID) int           { return f.ActionType(d) }
func (f *fake) ResponseDecisionSupported(d ID) bool {
	return f.get("ResponseDecisionSupported", d).props["supported"] != "no"
}
func (f *fake) DecisionDownload(d ID)                      { f.use("download", d) }
func (f *fake) DecisionUse(d ID)                           { f.use("use", d) }
func (f *fake) DecisionIgnore(d ID)                        { f.use("ignore", d) }
func (f *fake) OnPermissionRequest(v ID, fn func(ID) bool) { f.connect(v, "permission-request", fn) }
func (f *fake) PermissionKind(r ID) native.PermissionRequest {
	return f.get("PermissionKind", r).request
}
func (f *fake) PermissionMedia(r ID) (bool, bool) {
	m := f.get("PermissionMedia", r).media
	return m[0], m[1]
}
func (f *fake) PermissionAllow(r ID) { f.use("allow", r) }
func (f *fake) PermissionDeny(r ID)  { f.use("deny", r) }

func (f *fake) ViewUserContentManager(v ID) ID {
	return f.child("ViewUserContentManager", v, "content manager")
}
func (f *fake) ContentManagerAddScript(m ID, js string, top bool) { f.use("script", m, top, js) }
func (f *fake) OnScriptMessage(m ID, fn func(string, bool)) {
	f.connect(m, "script-message-received", fn)
}
func (f *fake) ContentManagerRegisterHandler(m ID, name string) { f.use("message handler", m, name) }

func (f *fake) ViewSettings(v ID) ID { return f.child("ViewSettings", v, "settings") }
func (f *fake) SettingsSetUserAgent(s ID, agent *string) {
	if agent == nil {
		f.use("agent", s, "-")
	} else {
		f.use("agent", s, *agent)
	}
}
func (f *fake) SettingsZoomTextOnly(s ID) bool {
	return f.get("SettingsZoomTextOnly", s).props["text only"] != ""
}
func (f *fake) SettingsSetWebGL(s ID, on bool)      { f.use("webgl", s, on) }
func (f *fake) SettingsSetWebAudio(s ID, on bool)   { f.use("webaudio", s, on) }
func (f *fake) SettingsSetGestures(s ID, on bool)   { f.use("gestures", s, on) }
func (f *fake) SettingsSetClipboard(s ID, on bool)  { f.use("clipboard", s, on) }
func (f *fake) SettingsSetPageCache(s ID, on bool)  { f.use("page cache", s, on) }
func (f *fake) SettingsSetDeveloper(s ID, on bool)  { f.use("developer", s, on) }
func (f *fake) SettingsSetJavaScript(s ID, on bool) { f.use("javascript", s, on) }

func (f *fake) ViewInspector(v ID) ID { return f.child("ViewInspector", v, "inspector") }
func (f *fake) InspectorShow(i ID)    { f.use("inspector show", i) }
func (f *fake) InspectorClose(i ID) {
	f.use("inspector close", i)
	emit(f, i, "closed", func(h func()) bool { h(); return false })
}
func (f *fake) OnInspectorBringToFront(i ID, fn func() bool) { f.connect(i, "bring-to-front", fn) }
func (f *fake) OnInspectorClosed(i ID, fn func())            { f.connect(i, "closed", fn) }

func (f *fake) CookiesForURL(m ID, uri string, done func([]native.Cookie, error)) {
	f.use("cookies for", m, uri)
	_ = f.Idle(func() { done(f.cookies, f.cookieErr) })
}
func (f *fake) AllCookies(m ID, done func([]native.Cookie, error)) {
	f.use("all cookies", m)
	_ = f.Idle(func() { done(f.cookies, f.cookieErr) })
}
func (f *fake) AddCookie(m ID, c native.Cookie, done func(error)) {
	f.use("add cookie", m, c.Name)
	_ = f.Idle(func() { f.cookies = append(f.cookies, c); done(f.cookieErr) })
}
func (f *fake) DeleteCookie(m ID, c native.Cookie, done func(error)) {
	f.use("delete cookie", m, c.Name)
	_ = f.Idle(func() {
		f.cookies = slices.DeleteFunc(f.cookies, func(x native.Cookie) bool { return x.Name == c.Name })
		done(f.cookieErr)
	})
}

func (f *fake) WidgetDestroy(w ID) {
	f.get("destroy", w)
	f.dispose(w)
	f.calls = append(f.calls, "destroy "+f.objects[w].kind)
}
func (f *fake) WidgetShowAll(w ID)           { f.use("show", w, f.get("show", w).kind) }
func (f *fake) WidgetHide(w ID)              { f.use("hide", w, f.get("hide", w).kind) }
func (f *fake) WidgetGrabFocus(w ID)         { f.use("focus", w) }
func (f *fake) WidgetScaleFactor(w ID) int32 { f.use("scale", w); return f.scale }
func (f *fake) WidgetParent(w ID) ID         { return f.get("WidgetParent", w).parent }
func (f *fake) WidgetToplevel(w ID) ID {
	f.get("WidgetToplevel", w)
	for f.objects[w].parent != 0 {
		w = f.objects[w].parent
	}
	return w
}
func (f *fake) WidgetAddEvents(w ID, mask uint32) { f.use("events", w, mask) }
func (f *fake) WidgetSetSizeRequest(w ID, width, height int32) {
	obj := f.get("size request", w)
	obj.fixed[2], obj.fixed[3] = width, height
	f.use("size request", w, width, height)
}
func (f *fake) WidgetSizeAllocate(w ID, x, y, width, height int32) {
	f.use("allocate", w, f.get("allocate", w).kind, x, y, width, height)
}
func (f *fake) WidgetAllocatedSize(w ID) (int32, int32) {
	f.use("allocated", w)
	return f.size[0], f.size[1]
}
func (f *fake) ParentWindowFocus(w ID)    { f.use("focus parent", w) }
func (f *fake) OnDestroy(w ID, fn func()) { f.connect(w, "destroy", fn) }
func (f *fake) BoxPackStart(b, c ID)      { f.put(b, c); f.use("pack", b) }
func (f *fake) FixedPut(b, c ID, x, y int32) {
	f.put(b, c)
	obj := f.get("fixed", c)
	obj.fixed[0], obj.fixed[1] = x, y
	f.use("fixed", b, x, y)
}
func (f *fake) FixedMove(b, c ID, x, y int32) {
	obj := f.get("move", c)
	obj.fixed[0], obj.fixed[1] = x, y
	f.use("move", b, x, y)
}
func (f *fake) FixedBounds(b, c ID) (int32, int32, int32, int32) {
	o := f.get("bounds", c)
	if o.parent != b {
		panic("wrong parent")
	}
	return o.fixed[0], o.fixed[1], o.fixed[2], o.fixed[3]
}
func (f *fake) ContainerAdd(b, c ID)    { f.put(b, c); f.use("add", b) }
func (f *fake) ContainerRemove(b, c ID) { f.unparent(b, c); f.use("remove", b) }
func (f *fake) NewVerticalBox() ID      { return f.make("GtkBox") }

// A toplevel has a second reference, which GTK gives back when it is destroyed.
func (f *fake) toplevel(kind string) ID {
	id := f.make(kind)
	o := f.objects[id]
	o.refs++
	o.weak = append(o.weak, func() { f.Unref(id) })
	return id
}
func (f *fake) NewApplicationWindow(app ID, title string) ID {
	id := f.toplevel("GtkApplicationWindow")
	f.objects[id].named["app"] = app
	f.use("window", id, title)
	return id
}
func (f *fake) ApplicationWindowID(w ID) uint32 {
	if f.get("ApplicationWindowID", w).kind != "GtkApplicationWindow" {
		f.t.Errorf("%#x is not a GtkApplicationWindow", w)
	}
	return uint32(w)
}
func (f *fake) WindowApplication(w ID) ID { return f.get("WindowApplication", w).named["app"] }

func (f *fake) OnButton(w ID, pressed bool, fn func(native.ButtonEvent) bool) {
	f.connect(w, fmt.Sprint("button ", pressed), fn)
}
func (f *fake) OnDragDataReceived(w ID, fn func(ID, uint32)) { f.connect(w, "drag-data", fn) }
func (f *fake) OnDragMotion(w ID, fn func(x, y int32) bool)  { f.connect(w, "drag-motion", fn) }
func (f *fake) OnDragDrop(w ID, fn func(ID, int32, int32, uint32) bool) {
	f.connect(w, "drag-drop", fn)
}
func (f *fake) OnDragLeave(w ID, fn func())           { f.connect(w, "drag-leave", fn) }
func (f *fake) DropFinish(c ID, ok bool, time uint32) { f.use("drop finish", c, ok, time) }
func (f *fake) SelectionURIs(data ID) []string        { return f.get("SelectionURIs", data).uris }

func (f *fake) X11Open() error { return f.openErr }
func (f *fake) X11Display() (ID, uintptr, bool) {
	if !f.display {
		return 0, 0, false
	}
	return 7, 8, true
}
func (f *fake) X11WindowGeometry(d, w uintptr) (native.WindowGeometry, bool) {
	return f.geometry, !f.noX11Window
}
func (f *fake) x11(op string, args ...any) {
	f.calls = append(f.calls, strings.TrimSpace(op+" "+fmt.Sprintln(args...)))
	if f.hook != nil {
		f.hook(op)
	}
}
func (f *fake) X11CreateWindow(d, parent uintptr, x, y int32, w, h uint32) uintptr {
	f.x11("x11 create", parent, x, y, w, h)
	f.x11Windows[500] = true
	return 500
}
func (f *fake) X11MapWindow(d, w uintptr)   { f.x11("x11 map", w) }
func (f *fake) X11UnmapWindow(d, w uintptr) { f.x11("x11 unmap", w) }
func (f *fake) X11DestroyWindow(d, w uintptr) {
	f.x11("x11 destroy", w)
	delete(f.x11Windows, w)
}
func (f *fake) NewX11ForeignWindow(d ID, w uintptr) ID {
	if f.noManager == "NewX11ForeignWindow" {
		return 0
	}
	return f.make("GdkWindow")
}
func (f *fake) NewToplevel() ID           { return f.toplevel("GtkWindow") }
func (f *fake) OnRealize(w ID, fn func()) { f.connect(w, "realize", fn) }
func (f *fake) WidgetSetWindow(w, window ID) {
	o := f.use("set window", w)
	o.owns = append(o.owns, window)
}
func (f *fake) WidgetSetHasWindow(w ID, on bool) { f.use("has window", w, on) }
func (f *fake) WidgetRealize(w ID) {
	emit(f, w, "realize", func(h func()) bool { h(); return false })
}
func (f *fake) WindowClose(w ID)              { f.use("window close", w); f.dispose(w) }
func (f *fake) WindowMove(w ID, x, y int32)   { f.use("move", w, x, y) }
func (f *fake) WindowResize(w ID, x, y int32) { f.use("resize", w, x, y) }

var errFake = errors.New("fake")

// The panics of the tests are logged with their stacks; nobody wants to read them.
func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.DiscardHandler))
	os.Exit(m.Run())
}
