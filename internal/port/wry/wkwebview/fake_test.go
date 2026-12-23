package wkwebview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// fake is an Objective-C runtime with the little of WebKit and AppKit that a web view sees. It is
// built like the one of the window in internal/port/tao/platform_impl/macos, which a test of another
// package cannot import. A broken rule is recorded, and fails the test at its end:
//
//   - a message to an object that has been deallocated,
//   - a release too much, or an object left over,
//   - a call, a release or a deallocation away from the main thread,
//   - something for which WebKit raises an exception: a second handler for a scheme or a message
//     name, an invalid scheme, a message to a task that has been stopped or finished or in the
//     wrong order, an observer that is not registered or outlives the web view, an unknown key,
//   - a web view attached, focused or activated after its window has been closed,
//   - a panic in a callback.
type fake struct {
	t       testing.TB
	main    uint64 // the goroutine that plays the main thread
	threads bool   // set by tests that use other goroutines; asking for the goroutine is slow

	mu      sync.Mutex
	errs    []string
	log     []string
	objects map[ID]*object
	next    ID
	pools   [][]ID // what each autorelease pool releases at its end
	loose   bool   // start gives its reference to the task back at once, so only WebKit has the task
	recycle bool   // a new object gets the address of the last one that was deallocated
	freed   []ID
	queue   []func()
	// onCall runs after each call, with its number and name; the application in tests.
	onCall func(n int, name string)
	calls  int
	// created allows to focus something in a closed window, which only a constructor can notice, and which does
	// nothing.
	created bool
	phone   bool // UIKit, see startPhone
	// changeFrame changes the frame of the next messages and tasks.
	changeFrame func(*object)

	os           [3]int
	fail         map[string]bool // calls that return 0
	defaultStore ID
	cookies      func(call func()) // when the answer of a cookie call comes; nil is from the run loop
	jar          []nativeCookie
	properties   []cookieProperty
	stores       [][16]byte
	storeInUse   bool
	noStores     bool
	bundle       error
	margins      [4]float64
	printed      int
	menuKeys     int
	loops        int
	activated    string
	json         map[ID]string
	scriptValue  ID
	noScreen     bool
	screen       NSPoint // its origin
	features     windowFeatures
	panel        fakePanel
	superDrag    uint // what WKWebView answers to a drag
	superDrop    bool
	pressed      uint
	evaluated    []func(ID)
}

type object struct {
	kind      string
	refs      int
	permanent bool
	raw       bool // a web view before init
	owns      []ID // released with it

	// configuration
	store, controller, preferences ID
	handlers                       map[string]ID
	keys                           map[string]any
	media                          uint
	noScript                       bool
	// controller
	messages map[string]ID
	scripts  []userScript
	// view, web view
	superview, window, content ID
	frame                      NSRect
	mask                       uint
	flipped, hidden            bool
	config, navigation, ui     ID
	from                       ID // the configuration that config is a copy of
	observers                  []ID
	url, html, title, agent    string
	headers                    [][2]string
	back, forward, linkPreview bool
	gestures, inspectable      bool
	zoom                       float64
	under                      [4]float64
	background                 ID // UIView
	opaque, bounces, appBound  bool
	rgba                       []float64 // of a color; nil is the one of the system
	tasks                      []ID
	// window
	closed    bool
	separator bool
	first     ID
	buttons   map[NSWindowButton]ID
	// task and request
	handler        ID
	frameInfo      ID // also of a message
	main           bool
	state          string // "", "response", "data", "finished", "stopped"
	request        ID
	method         string
	body           []byte
	hasBody        bool
	stream         ID
	status         int
	version        string
	responseFields map[string]string
	reads          []int
	open           bool
	visible        bool
	// action, response, download, block, dragging info, event
	noDownloads, download, showable bool
	delegate                        ID
	called                          []any
	paths, filenames                []string
	event                           fakeEvent
}

type fakePanel struct {
	files, directories, multiple bool
	answer                       int
	urls                         string // of the NSArray
	running                      func()
}

type fakeEvent struct {
	kind           uint
	button, clicks int
	mods           uint
	at             NSPoint
}

type userScript struct {
	source   string
	mainOnly bool
}

func newFake(t *testing.T) *fake {
	t.Helper()
	f := startFake(t)
	t.Cleanup(func() {
		for _, e := range f.end() {
			t.Error(e)
		}
	})
	return f
}

func startFake(t testing.TB) *fake {
	f := &fake{t: t, main: goroutine(), next: 0x100, objects: map[ID]*object{}, fail: map[string]bool{}, os: [3]int{15, 1, 0}, json: map[ID]string{}}
	f.defaultStore = f.object("store")
	f.objects[f.defaultStore].permanent = true
	slog.SetDefault(slog.New(logHandler{f}))
	sys, mac, ui, half = f, f, nil, macOS{}
	return f
}

func (f *fake) end() []string {
	f.onCall = nil
	f.drain()
	if len(f.pools) != 0 {
		f.errorf("%d pools left", len(f.pools))
	}
	for _, o := range f.objects {
		if o.permanent && o.refs != 1 {
			f.errorf("%s has %d references, not 1", o.kind, o.refs)
		}
		if !o.permanent && o.refs != 0 {
			f.errorf("%s leaked with %d references", o.kind, o.refs)
		}
	}
	if n := len(webviews) + len(parents) + len(messageDelegates) + len(titleObservers) + len(schemeHandlers) +
		len(navigationDelegates) + len(downloadDelegates) + len(uiDelegates) + len(windowDelegates); n != 0 {
		f.errorf("the state of %d objects is left", n)
	}
	if n := len(webviewStates) + len(controllerRefCount) + len(schemeTasks); n != 0 {
		f.errorf("%d entries are left: ids %v, controllers %v, tasks %v", n, webviewStates, controllerRefCount, schemeTasks)
	}
	slog.SetDefault(oldLog)
	sys, mac, ui, half = nativeWebKit(), nativeAppKit(), nativeUIKit(), nativeHalf()
	clear(webviews)
	clear(parents)
	clear(messageDelegates)
	clear(titleObservers)
	clear(schemeHandlers)
	clear(navigationDelegates)
	clear(downloadDelegates)
	clear(uiDelegates)
	clear(windowDelegates)
	clear(webviewStates)
	clear(controllerRefCount)
	clear(schemeTasks)
	return f.errs
}

var oldLog = slog.Default()

func (f *fake) errorf(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if !slices.Contains(f.errs, message) {
		f.errs = append(f.errs, message)
	}
}

type logHandler struct{ f *fake }

func (h logHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h logHandler) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h logHandler) WithGroup(string) slog.Handler            { return h }
func (h logHandler) Handle(_ context.Context, r slog.Record) error {
	message := r.Message
	r.Attrs(func(a slog.Attr) bool {
		if a.Key != "stack" || testing.Verbose() {
			message += fmt.Sprintf(" %v", a)
		}
		return true
	})
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	if strings.Contains(message, "panic") && !strings.Contains(message, "on purpose") {
		h.f.errorf("%s", message)
	}
	h.f.log = append(h.f.log, "log: "+message)
	return nil
}

func (f *fake) isMain() bool { return !f.threads || goroutine() == f.main }

func goroutine() uint64 {
	buf := make([]byte, 64)
	buf = bytes.TrimPrefix(buf[:runtime.Stack(buf, false)], []byte("goroutine "))
	var id uint64
	fmt.Sscan(string(buf), &id)
	return id
}

func (f *fake) object(kind string, owns ...ID) ID {
	var id ID
	if n := len(f.freed); f.recycle && n > 0 {
		id, f.freed = f.freed[n-1], f.freed[:n-1]
	} else {
		f.next += 0x10
		id = f.next
	}
	f.objects[id] = &object{kind: kind, refs: 1, owns: owns}
	return id
}

// live returns an object, also one that is being deallocated.
func (f *fake) live(id ID, by string) *object {
	o := f.objects[id]
	switch {
	case id == 0:
		return &object{}
	case o == nil:
		f.errorf("%s: %#x is no object", by, id)
		return &object{}
	case o.refs <= 0:
		f.errorf("%s: the %s is deallocated", by, o.kind)
	}
	return o
}

// on begins a call: it checks the thread and the objects and writes the call down. What it returns
// ends the call, where the application may run.
func (f *fake) on(name string, args ...any) func() {
	if !f.isMain() {
		f.mu.Lock()
		f.errorf("%s away from the main thread", name)
		f.mu.Unlock()
	}
	entry := name
	for _, arg := range args {
		if id, ok := arg.(ID); ok {
			if o := f.live(id, name); id == 0 {
				entry += " nil"
			} else {
				entry += " " + o.kind
			}
		} else {
			entry += fmt.Sprintf(" %v", arg)
		}
	}
	f.log = append(f.log, entry)
	return func() {
		if f.onCall != nil {
			f.calls++
			f.onCall(f.calls, name)
			// The native code goes on with its arguments.
			for _, arg := range args {
				if id, ok := arg.(ID); ok && id != 0 && f.objects[id].refs <= 0 {
					f.errorf("the %s is deallocated during %s", f.objects[id].kind, name)
				}
			}
		}
	}
}

func (f *fake) exception(format string, args ...any) { f.errorf("exception: "+format, args...) }

func (f *fake) drain() {
	for range 1000 {
		f.mu.Lock()
		if len(f.queue) == 0 {
			f.mu.Unlock()
			return
		}
		fn := f.queue[0]
		f.queue = f.queue[1:]
		f.mu.Unlock()
		f.AutoreleasePool(fn)
	}
	f.errorf("the queue never ends")
}

func (f *fake) keep(id ID) ID {
	if id != 0 {
		f.live(id, "retain").refs++
	}
	return id
}

func (f *fake) drop(id ID) { f.Release(id) }

func (f *fake) replace(field *ID, id ID) {
	f.keep(id)
	old := *field
	*field = id
	f.drop(old)
}

func (f *fake) Retain(id ID) ID { return f.keep(id) }

func (f *fake) Release(id ID) {
	if id == 0 {
		return
	}
	if !f.isMain() {
		f.errorf("release away from the main thread")
	}
	o := f.live(id, "release")
	o.refs--
	if o.refs == 0 {
		f.dealloc(id, o)
	}
}

func (f *fake) dealloc(id ID, o *object) {
	if o.permanent {
		f.errorf("%s released once too often", o.kind)
	}
	if o.raw {
		f.errorf("a web view is released before it is initialized, which crashes in WebKit")
	}
	if o.kind == "webview" {
		// WebKit stops the tasks of a page that goes away.
		for _, task := range slices.Clone(o.tasks) {
			f.stop(task)
		}
	}
	deallocObject(id)
	if len(o.observers) != 0 {
		f.exception("the web view is deallocated with an observer")
	}
	for _, sub := range f.objects {
		if sub.superview == id {
			sub.superview = 0
		}
		if sub.window == id {
			sub.window = 0
		}
	}
	for _, owned := range o.owns {
		f.drop(owned)
	}
	for _, owned := range []ID{o.store, o.controller, o.preferences, o.config, o.content, o.request, o.stream, o.background, o.frameInfo} {
		f.drop(owned)
	}
	for _, m := range []map[string]ID{o.handlers, o.messages} {
		for _, owned := range m {
			f.drop(owned)
		}
	}
	for _, owned := range o.buttons {
		f.drop(owned)
	}
	f.freed = append(f.freed, id)
}

func (f *fake) AutoreleasePool(fn func()) {
	f.pools = append(f.pools, nil)
	defer func() {
		last := len(f.pools) - 1
		for i := 0; i < len(f.pools[last]); i++ {
			f.drop(f.pools[last][i])
		}
		f.pools = f.pools[:last]
	}()
	fn()
}

func (f *fake) Autorelease(id ID) ID {
	if id == 0 {
		return 0
	}
	f.live(id, "autorelease")
	if n := len(f.pools); n > 0 {
		f.pools[n-1] = append(f.pools[n-1], id)
	} else {
		f.errorf("autorelease without a pool")
	}
	return id
}

func (f *fake) IsMainThread() bool { return f.isMain() }

func (f *fake) ExecAsync(fn func()) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail["ExecAsync"] {
		return errors.New("the loop has ended")
	}
	f.queue = append(f.queue, fn)
	return nil
}

func (f *fake) RunLoopAcceptInput(seconds float64) {
	f.loops++
	defer f.on("RunLoopAcceptInput", seconds)()
	f.drain()
}

func (f *fake) OperatingSystemVersion() (int, int, int) { return f.os[0], f.os[1], f.os[2] }

// The classes.

func (f *fake) alloc(kind string) ID {
	defer f.on("Alloc " + kind)()
	if f.fail["Alloc "+kind] {
		return 0
	}
	return f.object(kind)
}

func (f *fake) AllocWryWebView() ID {
	id := f.alloc("webview")
	if id != 0 {
		f.objects[id].raw = true
	}
	return id
}
func (f *fake) AllocWryWebViewParent() ID             { return f.alloc("parent") }
func (f *fake) AllocWryWebViewDelegate() ID           { return f.alloc("message delegate") }
func (f *fake) AllocDocumentTitleChangedObserver() ID { return f.alloc("title observer") }
func (f *fake) AllocURLSchemeHandler() ID             { return f.alloc("scheme handler") }
func (f *fake) AllocWryNavigationDelegate() ID        { return f.alloc("navigation delegate") }
func (f *fake) AllocWryDownloadDelegate() ID          { return f.alloc("download delegate") }
func (f *fake) AllocWryWebViewUIDelegate() ID         { return f.alloc("ui delegate") }
func (f *fake) AllocWryNSWindowDelegate() ID          { return f.alloc("window delegate") }

func (f *fake) InitObject(id ID) ID {
	name := "Init " + f.objects[id].kind
	defer f.on(name)()
	if f.fail[name] {
		f.drop(id)
		return 0
	}
	return id
}

// InitWryWebView copies the configuration. What the original has not made yet, the copy makes for itself.
func (f *fake) InitWryWebView(id ID, frame NSRect, config ID) ID {
	defer f.on("InitWryWebView", id, config)()
	if !f.live(id, "init").raw {
		f.errorf("a web view is initialized twice")
	}
	f.objects[id].raw = false
	if f.fail["InitWryWebView"] {
		f.drop(id)
		return 0
	}
	f.copyConfiguration(id, frame, config)
	return id
}

func (f *fake) copyConfiguration(id ID, frame NSRect, config ID) {
	from := f.live(config, "copy")
	cp := f.object("configuration copy")
	to := f.objects[cp]
	to.store, to.media, to.noScript = f.keep(from.store), from.media, from.noScript
	to.controller, to.preferences = f.keep(from.controller), f.keep(from.preferences)
	to.handlers = map[string]ID{}
	for scheme, handler := range from.handlers {
		to.handlers[scheme] = f.keep(handler)
	}
	if to.controller == 0 {
		to.controller = f.object("other controller")
	}
	if to.preferences == 0 {
		to.preferences = f.object("other preferences")
	}
	w := f.objects[id]
	w.from = config
	w.config, w.frame, w.zoom, w.keys = cp, frame, 1, map[string]any{}
}

func (f *fake) made(name, kind string) ID {
	defer f.on(name)()
	if f.fail[name] {
		return 0
	}
	return f.object(kind)
}

func (f *fake) NewConfiguration() ID {
	id := f.made("NewConfiguration", "configuration")
	if id != 0 {
		o := f.objects[id]
		o.store, o.handlers, o.media, o.keys = f.keep(f.defaultStore), map[string]ID{}, 7, map[string]any{}
	}
	return id
}

func (f *fake) getter(name string, of ID, field func(*object) ID) ID {
	defer f.on(name, of)()
	if f.fail[name] {
		return 0
	}
	return f.keep(field(f.live(of, name)))
}

func (f *fake) ConfigurationWebsiteDataStore(c ID) ID {
	return f.getter("ConfigurationWebsiteDataStore", c, func(o *object) ID { return o.store })
}

func (f *fake) ConfigurationSetWebsiteDataStore(c, store ID) {
	defer f.on("ConfigurationSetWebsiteDataStore", c, store)()
	f.replace(&f.live(c, "store").store, store)
}

func (f *fake) ConfigurationURLSchemeHandler(c ID, scheme string) ID {
	return f.getter("ConfigurationURLSchemeHandler", c, func(o *object) ID { return o.handlers[strings.ToLower(scheme)] })
}

var ownSchemes = []string{"http", "https", "file", "about", "data", "blob"}

func (f *fake) ConfigurationSetURLSchemeHandler(c, handler ID, scheme string) bool {
	defer f.on("ConfigurationSetURLSchemeHandler", c, handler, scheme)()
	o := f.live(c, "scheme")
	name := strings.ToLower(scheme)
	if slices.Contains(ownSchemes, name) || scheme == "" || strings.ContainsAny(scheme, " _é") || scheme[0] < 'A' || o.handlers[name] != 0 {
		return false // an exception
	}
	o.handlers[name] = f.keep(handler)
	return true
}

func (f *fake) ConfigurationUserContentController(c ID) ID {
	return f.getter("ConfigurationUserContentController", c, func(o *object) ID {
		if o.controller == 0 {
			o.controller = f.object("controller")
			f.objects[o.controller].messages = map[string]ID{}
		}
		return o.controller
	})
}

func (f *fake) ConfigurationPreferences(c ID) ID {
	return f.getter("ConfigurationPreferences", c, func(o *object) ID {
		if o.preferences == 0 {
			o.preferences = f.object("preferences")
			f.objects[o.preferences].keys = map[string]any{}
		}
		return o.preferences
	})
}

func (f *fake) ConfigurationDisallowContentJavaScript(c ID) {
	defer f.on("ConfigurationDisallowContentJavaScript", c)()
	f.live(c, "").noScript = true
}

func (f *fake) ConfigurationSetMediaTypesRequiringUserActionForPlayback(c ID, types uint) {
	defer f.on("ConfigurationSetMediaTypes", c, types)()
	f.live(c, "").media = types
}

func (f *fake) PreferencesSetElementFullscreenEnabled(p ID, on bool) {
	defer f.on("PreferencesSetElementFullscreenEnabled", p, on)()
	f.live(p, "").keys["elementFullscreenEnabled"] = on
}

var knownKeys = map[string][]string{
	"preferences": {"allowsPictureInPictureMediaPlayback", "fullScreenEnabled", "tabFocusesLinks", "developerExtrasEnabled",
		"inactiveSchedulingPolicy"},
	"configuration": {"drawsBackground", "allowsInlineMediaPlayback"},
	"webview":       {"drawsBackground"},
}

func (f *fake) setKey(id ID, key string, value any) {
	defer f.on("setValue:forKey:", id, key, value)()
	o := f.live(id, key)
	if !slices.Contains(knownKeys[o.kind], key) || key == "allowsInlineMediaPlayback" && !f.phone || key == "tabFocusesLinks" && f.phone {
		f.exception("a %s has no key %q", o.kind, key)
		return
	}
	o.keys[key] = value
}
func (f *fake) SetBoolForKey(id ID, key string, on bool) { f.setKey(id, key, on) }
func (f *fake) SetIntForKey(id ID, key string, v int32)  { f.setKey(id, key, v) }
func (f *fake) DefaultDataStore() ID {
	defer f.on("DefaultDataStore")()
	if f.fail["DefaultDataStore"] {
		return 0
	}
	return f.keep(f.defaultStore)
}
func (f *fake) NonPersistentDataStore() ID { return f.made("NonPersistentDataStore", "private store") }
func (f *fake) DataStoreForIdentifier(uuid [16]byte) ID {
	return f.made("DataStoreForIdentifier", fmt.Sprintf("store %d", uuid[0]))
}
func (f *fake) DataStoreRemoveAllData(store ID)   { defer f.on("DataStoreRemoveAllData", store)() }
func (f *fake) DataStoreManagesIdentifiers() bool { return !f.noStores }
func (f *fake) FetchAllDataStoreIdentifiers(done func([][16]byte)) {
	f.enqueue(func() { done(f.stores); done(f.stores) })
}
func (f *fake) RemoveDataStoreForIdentifier(_ [16]byte, done func(bool)) {
	f.enqueue(func() { done(f.storeInUse); done(f.storeInUse) })
}

func (f *fake) NewNetworkEndpoint(host, port string) ID {
	return f.made("NewNetworkEndpoint", "endpoint "+host+" "+port)
}
func (f *fake) NewProxyConfig(endpoint ID, socks5 bool) ID {
	defer f.on("NewProxyConfig", endpoint, socks5)()
	if f.fail["NewProxyConfig"] {
		return 0
	}
	return f.object("proxy")
}
func (f *fake) DataStoreSetProxyConfiguration(store, proxy ID) {
	defer f.on("DataStoreSetProxyConfiguration", store, proxy)()
}

func (f *fake) enqueue(fn func()) {
	if f.cookies != nil {
		f.cookies(fn)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queue = append(f.queue, fn)
}

func (f *fake) StoreGetAllCookies(store ID, done func([]nativeCookie)) {
	defer f.on("StoreGetAllCookies", store)()
	f.enqueue(func() { done(f.jar) })
}
func (f *fake) StoreSetCookie(store, cookie ID, done func()) {
	defer f.on("StoreSetCookie", store, cookie)()
	f.enqueue(done)
}
func (f *fake) StoreDeleteCookie(store, cookie ID, done func()) {
	defer f.on("StoreDeleteCookie", store, cookie)()
	f.enqueue(done)
}
func (f *fake) CookieWithProperties(p []cookieProperty) ID {
	f.properties = p
	return f.made("CookieWithProperties", "cookie")
}

func (f *fake) ControllerAddUserScriptAtDocumentStart(c ID, source string, mainOnly bool) {
	defer f.on("AddUserScript", c)()
	o := f.live(c, "")
	o.scripts = append(o.scripts, userScript{source, mainOnly})
}

func (f *fake) ControllerAddScriptMessageHandler(c, handler ID, name string) bool {
	defer f.on("AddScriptMessageHandler", c, handler, name)()
	o := f.live(c, "")
	if o.messages[name] != 0 {
		return false // an exception
	}
	o.messages[name] = f.keep(handler)
	return true
}

func (f *fake) ControllerRemoveScriptMessageHandler(c ID, name string) {
	defer f.on("RemoveScriptMessageHandler", c, name)()
	o := f.live(c, "")
	handler := o.messages[name]
	delete(o.messages, name)
	f.drop(handler)
}

// The web view.

func (f *fake) set(name string, id ID, fn func(*object), args ...any) {
	defer f.on(name, append([]any{id}, args...)...)()
	fn(f.live(id, name))
}

func (f *fake) WebViewSetHidden(w ID, on bool) {
	f.set("WebViewSetHidden", w, func(o *object) { o.hidden = on }, on)
}
func (f *fake) WebViewRespondsToSetInspectable(ID) bool { return f.os[0] >= 13 }
func (f *fake) WebViewSetInspectable(w ID, on bool) {
	f.set("WebViewSetInspectable", w, func(o *object) { o.inspectable = on }, on)
}
func (f *fake) WebViewSetNavigationDelegate(w, d ID) {
	f.set("WebViewSetNavigationDelegate", w, func(o *object) { o.navigation = d }, d)
}
func (f *fake) WebViewSetUIDelegate(w, d ID) {
	f.set("WebViewSetUIDelegate", w, func(o *object) { o.ui = d }, d)
}
func (f *fake) WebViewSetAllowsLinkPreview(w ID, on bool) {
	f.set("WebViewSetAllowsLinkPreview", w, func(o *object) { o.linkPreview = on }, on)
}
func (f *fake) WebViewSetCustomUserAgent(w ID, agent string) {
	f.set("WebViewSetCustomUserAgent", w, func(o *object) { o.agent = agent }, agent)
}
func (f *fake) WebViewSetPageZoom(w ID, factor float64) {
	f.set("WebViewSetPageZoom", w, func(o *object) { o.zoom = factor }, factor)
}
func (f *fake) WebViewConfiguration(w ID) ID {
	return f.getter("WebViewConfiguration", w, func(o *object) ID { return o.config })
}
func (f *fake) WebViewEvaluateJavaScript(w ID, js string, done func(ID)) {
	f.set("WebViewEvaluateJavaScript", w, func(*object) { f.evaluated = append(f.evaluated, done) }, js)
}
func (f *fake) WebViewLoadRequest(w, request ID) {
	f.set("WebViewLoadRequest", w, func(o *object) {
		r := f.live(request, "load")
		o.url, o.headers = r.url, r.headers
	}, request)
}
func (f *fake) WebViewLoadHTMLString(w ID, html string) {
	f.set("WebViewLoadHTMLString", w, func(o *object) { o.html = html })
}
func (f *fake) WebViewReload(w ID) { f.set("WebViewReload", w, func(*object) {}) }
func (f *fake) WebViewGoBack(w ID) { f.set("WebViewGoBack", w, func(o *object) { o.back = false }) }
func (f *fake) WebViewGoForward(w ID) {
	f.set("WebViewGoForward", w, func(o *object) { o.forward = false })
}
func (f *fake) WebViewCanGoBack(w ID) bool    { return f.live(w, "CanGoBack").back }
func (f *fake) WebViewCanGoForward(w ID) bool { return f.live(w, "CanGoForward").forward }
func (f *fake) WebViewURL(w ID) ID {
	defer f.on("WebViewURL", w)()
	return f.newURL(f.live(w, "").url)
}
func (f *fake) WebViewTitle(w ID) string { return f.live(w, "title").title }
func (f *fake) WebViewObserveTitle(w, observer ID) {
	f.set("WebViewObserveTitle", w, func(o *object) { o.observers = append(o.observers, observer) }, observer)
}
func (f *fake) WebViewRemoveTitleObserver(w, observer ID) {
	o := f.live(w, "WebViewRemoveTitleObserver")
	i := slices.Index(o.observers, observer)
	if i < 0 {
		f.exception("the observer is not registered")
		return
	}
	o.observers = slices.Delete(o.observers, i, i+1)
}

// setTitle is a page that changes its title.
func (f *fake) setTitle(w ID, title string) {
	f.objects[w].title = title
	for _, observer := range slices.Clone(f.objects[w].observers) {
		titleObserveValue(observer, "title", w)
	}
}

func (f *fake) windowOf(view ID) ID {
	for view != 0 {
		o := f.objects[view]
		if o.window != 0 {
			return o.window
		}
		view = o.superview
	}
	return 0
}

func (f *fake) checkOpen(name string, view ID) {
	if w := f.windowOf(view); w != 0 && f.objects[w].closed {
		f.errorf("%s in a closed window", name)
	}
}

func (f *fake) ViewAddSubview(view, sub ID) {
	f.set("ViewAddSubview", view, func(o *object) {
		f.checkOpen("ViewAddSubview", view)
		f.keep(sub)
		f.removeFromSuperview(sub)
		o.owns = append(o.owns, sub)
		f.objects[sub].superview = view
	}, sub)
}

func (f *fake) removeFromSuperview(view ID) {
	o := f.objects[view]
	if o.window != 0 && f.objects[o.window].content == view {
		window := f.objects[o.window]
		o.window, window.content = 0, 0
		f.drop(view)
		return
	}
	if o.superview == 0 {
		return
	}
	parent := f.objects[o.superview]
	o.superview = 0
	i := slices.Index(parent.owns, view)
	parent.owns = slices.Delete(parent.owns, i, i+1)
	f.drop(view)
}

func (f *fake) ViewRemoveFromSuperview(view ID) {
	f.set("ViewRemoveFromSuperview", view, func(*object) { f.removeFromSuperview(view) })
}
func (f *fake) ViewSuperview(view ID) ID {
	return f.getter("ViewSuperview", view, func(o *object) ID { return o.superview })
}
func (f *fake) ViewWindow(view ID) ID {
	return f.getter("ViewWindow", view, func(*object) ID { return f.windowOf(view) })
}
func (f *fake) ViewFrame(view ID) NSRect { return f.live(view, "ViewFrame").frame }
func (f *fake) ViewSetAutoresizingMask(view ID, mask uint) {
	f.set("ViewSetAutoresizingMask", view, func(o *object) { o.mask = mask }, mask)
}

// URLs, requests, tasks.

func (f *fake) newURL(s string) ID {
	if s == "" || strings.Contains(s, " ") {
		return 0
	}
	id := f.object("url")
	f.objects[id].url = s
	return id
}
func (f *fake) URLWithString(s string) ID { return f.newURL(s) }
func (f *fake) URLAbsoluteString(url ID) (string, bool) {
	return f.live(url, "absoluteString").url, !f.fail["URLAbsoluteString"]
}
func (f *fake) RequestWithURL(url ID) ID {
	id := f.object("request")
	f.objects[id].url = f.live(url, "request").url
	return id
}
func (f *fake) RequestAddHeader(r ID, name, value string) {
	o := f.live(r, "header")
	o.headers = append(o.headers, [2]string{name, value})
}
func (f *fake) RequestURL(r ID) ID                    { return f.newURL(f.live(r, "RequestURL").url) }
func (f *fake) RequestHTTPMethod(r ID) (string, bool) { return f.live(r, "method").method, true }
func (f *fake) RequestHeaders(r ID) [][2]string       { return f.live(r, "headers").headers }
func (f *fake) RequestHTTPBody(r ID) ([]byte, bool) {
	o := f.live(r, "body")
	return o.body, o.hasBody
}
func (f *fake) RequestHTTPBodyStream(r ID) ID {
	return f.getter("RequestHTTPBodyStream", r, func(o *object) ID { return o.stream })
}
func (f *fake) StreamOpen(s ID) { f.set("StreamOpen", s, func(o *object) { o.open = true }) }
func (f *fake) StreamHasBytesAvailable(s ID) bool {
	o := f.live(s, "stream")
	return o.open && len(o.reads) > 0
}
func (f *fake) StreamRead(s ID, buf []byte) int {
	defer f.on("StreamRead", s)()
	o := f.live(s, "stream")
	n := o.reads[0]
	o.reads = o.reads[1:]
	for i := range max(n, 0) {
		buf[i] = 'x'
	}
	return n
}
func (f *fake) StreamClose(s ID) { f.set("StreamClose", s, func(o *object) { o.open = false }) }

func (f *fake) TaskRequest(task ID) ID {
	return f.getter("TaskRequest", task, func(o *object) ID { return o.request })
}

func (f *fake) message(name string, task ID, from []string, to string, fn func(*object), args ...any) bool {
	defer f.on(name, append([]any{task}, args...)...)()
	o := f.live(task, name)
	if f.fail[name] {
		return false // an exception for a reason that the fake does not know
	}
	if !slices.Contains(from, o.state) {
		// It would be caught, but the state is asked before, so this is a mistake.
		f.exception("%s to a task in state %q", name, o.state)
		return false
	}
	o.state = to
	fn(o)
	return true
}
func (f *fake) TaskDidReceiveResponse(task, response ID) bool {
	return f.message("TaskDidReceiveResponse", task, []string{""}, "response", func(o *object) {
		r := f.live(response, "response")
		o.status, o.version, o.responseFields = r.status, r.version, r.responseFields
	}, response)
}
func (f *fake) TaskDidReceiveData(task ID, data []byte) bool {
	return f.message("TaskDidReceiveData", task, []string{"response", "data"}, "data", func(o *object) { o.body = append(o.body, data...) })
}
func (f *fake) TaskDidFinish(task ID) bool {
	return f.message("TaskDidFinish", task, []string{"response", "data"}, "finished", func(*object) { f.endTask(task) })
}
func (f *fake) NewHTTPURLResponse(url ID, status int, version string, headers map[string]string) ID {
	f.live(url, "response")
	id := f.made("NewHTTPURLResponse", "response")
	if id != 0 {
		o := f.objects[id]
		o.status, o.version, o.responseFields = status, version, headers
	}
	return id
}

func (f *fake) endTask(task ID) {
	for _, o := range f.objects {
		if i := slices.Index(o.tasks, task); i >= 0 {
			o.tasks = slices.Delete(o.tasks, i, i+1)
			f.drop(task)
		}
	}
}

// start is a page that asks for a URL. The task belongs to WebKit; the test has a reference of its own.
func (f *fake) start(webview ID, url string, change ...func(*object)) ID {
	config := f.objects[webview].config
	scheme, _, _ := strings.Cut(url, ":")
	handler := f.objects[config].handlers[scheme]
	if handler == 0 {
		f.t.Fatalf("no handler for %s", url)
	}
	request, task := f.object("request"), f.object("task")
	f.objects[request].url, f.objects[request].method = url, "GET"
	for _, fn := range change {
		fn(f.objects[request])
	}
	o := f.objects[task]
	o.request, o.handler, o.frameInfo = request, handler, f.sender(webview, "tauri://localhost/page")
	f.objects[webview].tasks = append(f.objects[webview].tasks, f.keep(task))
	if f.loose {
		f.drop(task)
	}
	f.AutoreleasePool(func() { startTask(handler, webview, task) })
	return task
}

// stop is a page that has lost interest.
func (f *fake) stop(task ID) {
	o := f.objects[task]
	if o.state == "finished" || o.state == "stopped" {
		return
	}
	o.state = "stopped"
	stopTask(o.handler, task)
	f.endTask(task)
}

func (f *fake) MessageBody(m ID) (string, bool) {
	o := f.live(m, "body")
	return string(o.body), o.hasBody
}
func (f *fake) MessageFrame(m ID) ID {
	return f.getter("MessageFrame", m, func(o *object) ID { return o.frameInfo })
}
func (f *fake) TaskFrame(task ID) ID {
	return f.getter("TaskFrame", task, func(o *object) ID { return o.frameInfo })
}
func (f *fake) FrameURL(frame ID) (string, bool) {
	o := f.live(frame, "FrameURL")
	return o.url, o.url != ""
}
func (f *fake) FrameIsMain(frame ID) bool { return f.live(frame, "FrameIsMain").main }
func (f *fake) FrameWebView(frame ID) ID {
	return f.getter("FrameWebView", frame, func(o *object) ID {
		if o.from != 0 && f.objects[o.from].refs <= 0 {
			return 0 // it is weak
		}
		return o.from
	})
}

// sender makes the WKFrameInfo of a page.
func (f *fake) sender(webview ID, url string) ID {
	id := f.object("frame")
	o := f.objects[id]
	o.url, o.from, o.main = url, webview, true
	if f.changeFrame != nil {
		f.changeFrame(o)
	}
	return id
}

// post is a page that calls window.ipc.postMessage. It reports whether somebody listens.
func (f *fake) post(webview ID, body, url string, text bool) bool {
	controller := f.objects[f.objects[webview].config].controller
	handler := f.objects[controller].messages["ipc"]
	if handler == 0 {
		return false
	}
	m := f.object("message")
	o := f.objects[m]
	o.body, o.frameInfo, o.hasBody = []byte(body), f.sender(webview, url), text
	messageDidReceive(handler, m)
	f.drop(m)
	return true
}

func (f *fake) JSON(value ID) (string, bool) { s, ok := f.json[value]; return s, ok }
func (f *fake) BundleVersion(identifier string) (string, error) {
	return "1." + identifier, f.bundle
}

// AppKit.

func (f *fake) WindowBackingScaleFactor(w ID) float64 { f.live(w, "scale"); return 2 }
func (f *fake) WindowRespondsToSetTitlebarSeparatorStyle(ID) bool {
	return f.os[0] >= 11
}
func (f *fake) WindowSetTitlebarSeparatorStyleNone(w ID) {
	f.set("WindowSetTitlebarSeparatorStyleNone", w, func(o *object) { o.separator = false })
}
func (f *fake) WindowSetContentView(w, view ID) {
	f.set("WindowSetContentView", w, func(o *object) {
		if o.closed {
			f.errorf("WindowSetContentView on a closed window")
		}
		if o.content != 0 {
			f.objects[o.content].window = 0
		}
		f.objects[view].window, f.objects[view].frame = w, o.frame
		f.replace(&o.content, view)
	}, view)
}
func (f *fake) WindowContentView(w ID) ID {
	return f.getter("WindowContentView", w, func(o *object) ID { return o.content })
}
func (f *fake) WindowMakeFirstResponder(w, view ID) {
	f.set("WindowMakeFirstResponder", w, func(o *object) {
		if o.closed && !f.created {
			f.errorf("WindowMakeFirstResponder on a closed window")
		}
		if f.windowOf(view) == w { // AppKit refuses a view of another window
			o.first = view
		}
	}, view)
}
func (f *fake) WindowStandardWindowButton(w ID, b NSWindowButton) ID {
	return f.getter("WindowStandardWindowButton", w, func(o *object) ID { return o.buttons[b] })
}
func (f *fake) WindowFrame(w ID) NSRect    { return f.live(w, "frame").frame }
func (f *fake) ViewIsFlipped(view ID) bool { return f.live(view, "flipped").flipped }
func (f *fake) ViewSetFrame(view ID, frame NSRect) {
	f.set("ViewSetFrame", view, func(o *object) { o.frame = frame }, frame)
}
func (f *fake) ViewSetFrameOrigin(view ID, origin NSPoint) {
	f.set("ViewSetFrameOrigin", view, func(o *object) { o.frame.Origin = origin }, origin)
}
func (f *fake) WebViewSetAllowsBackForwardNavigationGestures(w ID, on bool) {
	f.set("WebViewSetAllowsBackForwardNavigationGestures", w, func(o *object) { o.gestures = on }, on)
}
func (f *fake) WebViewSetUnderPageBackgroundColor(w ID, r, g, b, a float64) {
	f.set("WebViewSetUnderPageBackgroundColor", w, func(o *object) { o.under = [4]float64{r, g, b, a} })
}
func (f *fake) WebViewSuperPerformKeyEquivalent(w, event ID) bool {
	defer f.on("WebViewSuperPerformKeyEquivalent", w, event)()
	return true
}
func (f *fake) WebViewRespondsToPrintOperation(ID) bool { return f.os[0] >= 11 }
func (f *fake) SharedPrintInfoSetMargins(top, right, bottom, left float64) {
	f.margins = [4]float64{top, right, bottom, left}
}
func (f *fake) WebViewRunPrintOperation(w, window ID) {
	defer f.on("WebViewRunPrintOperation", w, window)()
	f.printed++
}
func (f *fake) WebViewInspector(w ID) ID {
	defer f.on("WebViewInspector", w)()
	id := f.object("inspector", f.keep(w))
	f.objects[id].visible = f.objects[w].visible
	return id
}
func (f *fake) inspect(i ID, on bool) { f.objects[f.live(i, "inspector").owns[0]].visible = on }
func (f *fake) InspectorShow(i ID)    { f.inspect(i, true) }
func (f *fake) InspectorClose(i ID)   { f.inspect(i, false) }
func (f *fake) InspectorIsVisible(i ID) bool {
	return f.live(i, "inspector").visible
}
func (f *fake) AppActivate() { defer f.on("AppActivate")(); f.activated = "activate" }
func (f *fake) AppActivateIgnoringOtherApps() {
	defer f.on("AppActivateIgnoringOtherApps")()
	f.activated = "ignoring other apps"
}
func (f *fake) MainMenuPerformKeyEquivalent(event ID) {
	defer f.on("MainMenuPerformKeyEquivalent", event)()
	f.menuKeys++
}

// window is the window of an application, as tao makes it: it owns a view, and gives the handle out until it
// is closed.
type window struct {
	f        *fake
	id, view ID
	closed   bool
}

func (f *fake) window() *window {
	w := &window{f: f, id: f.object("window"), view: f.object("view")}
	o := f.objects[w.id]
	o.frame = NSRect{Size: NSSize{Width: 800, Height: 600}}
	o.separator, o.content = true, f.keep(w.view)
	f.objects[w.view].window, f.objects[w.view].frame = w.id, o.frame
	bar, container := f.object("title bar"), f.object("title bar container")
	f.objects[bar].superview = container
	o.buttons = map[NSWindowButton]ID{100: bar, 101: container}
	for i, b := range []NSWindowButton{nsWindowCloseButton, nsWindowMiniaturizeButton, nsWindowZoomButton} {
		button := f.object("button")
		f.objects[button].superview = bar
		f.objects[button].frame = NSRect{Origin: NSPoint{X: 7 + 20*float64(i), Y: 6}, Size: NSSize{Width: 14, Height: 16}}
		o.buttons[b] = button
	}
	return w
}

func (w *window) WindowHandle() (any, error) {
	if w.closed {
		return nil, errors.New("the window is closed")
	}
	if w.f.phone {
		return UIKitWindowHandle{UIView: w.view}, nil
	}
	return AppKitWindowHandle{NSView: w.view}, nil
}

// close is what tao does in Drop: close the window and give both references back.
func (w *window) close() {
	if w.closed {
		return
	}
	w.closed = true
	w.f.objects[w.id].closed = true
	w.f.drop(w.id)
	w.f.drop(w.view)
}

func (w *window) o() *object { return w.f.objects[w.id] }
