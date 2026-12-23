// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from wry 0.57.4, src/android/main_pipe.rs.
// Tracing spans omitted. The mobile host supplies JNI and the UI pipe.
package android

import (
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/wry"
)

type ActivityID int32
type Ref uintptr

// Host is implemented in the generated mobile main package. Each WithEnv
// creates one local JNI frame and expires every borrowed reference on return.
type Host interface {
	WithEnv(func(Env) error) error
	Wake() error
	OnUI() bool
}
type Env interface {
	Global(Ref) (Ref, error)
	Local(Ref) (Ref, error)
	DeleteGlobal(Ref)
	AppClass(Ref, string) (Ref, error)
	String(string) (Ref, error)
	Strings([]string) (Ref, error)
	Headers(map[string]string) (Ref, error)
	New(class Ref, signature string, args ...Ref) (Ref, error)
	Call(Ref, string, string, ...Arg) (Value, error)
	Debugging(class Ref, enabled bool) error
}
type Arg struct {
	Object Ref
	Int    int32
}

func obj(r Ref) Arg { return Arg{Object: r} }
func flag(b bool) Arg {
	if b {
		return Arg{Int: 1}
	}
	return Arg{}
}

type Value struct {
	Object Ref
	Int    int32
	Text   string
}

type binding struct {
	key  string
	view *InnerWebView
	done chan struct{}
}

// A logical activity survives configuration changes, never a final destroy.
type activityLifetime struct{ queued int }
type proxy struct {
	lifetime                   *activityLifetime
	rotating, rebuilding       bool
	pending                    *InnerWebView
	installed                  string
	retiring                   bool
	activity, manager, webview Ref
	view                       *InnerWebView
	instance                   *binding
}
type pendingEval struct {
	view     *InnerWebView
	instance *binding
	callback func(string)
}
type MainPipe struct {
	host        Host
	packageName string
	devtools    bool
	queue       []message
	normal      int
	space       chan struct{}
	awake       bool
	drains      int
	generation  uint64
	done        chan struct{}
	mu          sync.Mutex
	closed      bool

	proxies      map[ActivityID]*proxy
	evals        map[int32]pendingEval
	ids, evalIDs *wry.Counter
	timeout      time.Duration
}

func NewMainPipe(host Host, pkg string, devtools bool) *MainPipe {
	p := &MainPipe{host: host, packageName: strings.ReplaceAll(pkg, ".", "/"), devtools: devtools, done: make(chan struct{}), proxies: make(map[ActivityID]*proxy), evals: make(map[int32]pendingEval), ids: wry.NewCounter(), evalIDs: wry.NewCounter(), timeout: 10 * time.Second}
	p.space = make(chan struct{})
	return p
}

var ErrGone = errors.New("webview no longer exists")
var ErrQueueFull = errors.New("Android WebView queue is full")

func (p *MainPipe) register(e Env, id ActivityID, a, m Ref) (*proxy, error) {
	activity, err := e.Global(a)
	if err != nil {
		return nil, err
	}
	manager, err := e.Global(m)
	if err != nil {
		e.DeleteGlobal(activity)
		return nil, err
	}
	next := &proxy{lifetime: new(activityLifetime), activity: activity, manager: manager}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		e.DeleteGlobal(activity)
		e.DeleteGlobal(manager)
		return nil, ErrGone
	}
	old := p.proxies[id]
	if old != nil {
		if !old.retiring {
			next.lifetime = old.lifetime
			next.webview, next.view, next.pending = old.webview, old.view, old.pending
			// Rebuild joins the FIFO. Only this view waits for it.
			if next.view != nil || next.pending != nil || next.lifetime.queued > 0 {
				var err error
				if next.view != nil && !next.view.closed {
					next.rebuilding = true
					err = p.enqueueLocked(message{kind: create, id: id, owner: next, view: next.view})
				} else {
					err = p.wakeLocked()
				}
				if err != nil {
					p.mu.Unlock()
					e.DeleteGlobal(activity)
					e.DeleteGlobal(manager)
					return nil, err
				}
			}
		}
		p.cancelLocked(old)
	}
	p.proxies[id] = next
	p.parkLocked(id, next)
	p.mu.Unlock()
	if old != nil {
		if old.retiring && old.webview != 0 {
			e.DeleteGlobal(old.webview)
		}
		e.DeleteGlobal(old.activity)
		e.DeleteGlobal(old.manager)
	}
	return next, nil
}
func (p *MainPipe) cancelLocked(r *proxy) {
	if r.instance != nil {
		close(r.instance.done)
		r.instance = nil
	}
	if r.view == nil {
		return
	}
	for id, result := range p.evals {
		if result.view.activity == r.view.activity {
			delete(p.evals, id)
		}
	}
}
func (p *MainPipe) activityForManager(e Env, m Ref) (ActivityID, *proxy, error) {
	p.mu.Lock()
	ids := make([]ActivityID, 0, len(p.proxies))
	for id := range p.proxies {
		ids = append(ids, id)
	}
	p.mu.Unlock()
	slices.Sort(ids)
	for _, id := range ids {
		p.mu.Lock()
		r := p.proxies[id]
		if r == nil {
			p.mu.Unlock()
			continue
		}
		manager, err := e.Local(r.manager)
		p.mu.Unlock()
		if err != nil {
			return 0, nil, err
		}
		same, err := e.Call(manager, "equals", "(Ljava/lang/Object;)Z", obj(m))
		if err == nil && same.Int != 0 {
			return id, r, nil
		}
	}
	return 0, nil, wry.ActivityNotFoundError{}
}
func (p *MainPipe) first() (ActivityID, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.firstLocked()
}
func (p *MainPipe) firstLocked() (ActivityID, bool) {
	var first ActivityID
	ok := false
	for id := range p.proxies {
		if !ok || id < first {
			first, ok = id, true
		}
	}
	return first, ok
}

func (m message) lifecycle() bool {
	return m.kind == destroy || m.kind == remove || m.kind == create
}

// The looper consumes one byte before Recv. Keep the wake outstanding
// throughout the drain, including calls back into Go from the UI thread.
func (p *MainPipe) wakeLocked() error {
	if p.closed {
		return ErrGone
	}
	if !p.awake {
		if err := p.host.Wake(); err != nil {
			return err
		}
		p.awake = true
	}
	return nil
}
func (p *MainPipe) notifyLocked() {
	close(p.space)
	p.space = make(chan struct{})
}
func (p *MainPipe) enqueueLocked(m message) error {
	if err := p.wakeLocked(); err != nil {
		return err
	}
	p.queue = append(p.queue, m)
	if m.plugin != nil {
		m.plugin.queued++
	}
	if m.charged() {
		m.view.unfinished++
	}
	if !m.lifecycle() && !m.parked {
		p.normal++
	}
	return nil
}

// Once charged to a view, a parked command keeps its slot through dispatch.
// It never consumes ordinary capacity during a second rapid rotation.
func (p *MainPipe) parkLocked(id ActivityID, r *proxy) {
	if !r.rotating && !r.rebuilding {
		return
	}
	for i := range p.queue {
		m := &p.queue[i]
		if m.id == id && !m.lifecycle() && !m.parked && m.waits(r) {
			m.parked = true
			p.normal--
		}
	}
	p.notifyLocked()
}
func (m message) charged() bool { return m.view != nil && !m.lifecycle() }

func (m message) waits(r *proxy) bool {
	if r == nil || r.retiring || (!r.rotating && !r.rebuilding) || m.kind == destroy || m.kind == remove {
		return false
	}
	if m.plugin != nil {
		return m.plugin == r.lifetime
	}
	// General dispatch has no view. Rebuild and receiver-specific
	// callbacks already identify a physical activity.
	if m.owner != nil || m.view == nil {
		return false
	}
	return !m.view.closed && (m.view == r.view || m.view == r.pending)
}

func (p *MainPipe) send(m message) error { return p.admit(m, nil) }
func (p *MainPipe) admit(m message, timeout <-chan time.Time) error {
	ui := p.host.OnUI()
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		if p.closed {
			return ErrGone
		}
		r := p.proxies[m.id]
		if m.owner != nil && (r != m.owner || r.rotating || r.retiring) {
			return ErrGone
		}
		if m.plugin != nil {
			if r == nil || r.lifetime != m.plugin || r.retiring {
				return ErrGone
			}
		}
		if m.kind == remove {
			if m.view.closed || r == nil || (r.view != m.view && r.pending != m.view) {
				return nil
			}
			if err := p.enqueueLocked(m); err != nil {
				return err
			}
			m.view.closed = true
			p.notifyLocked()
			return nil
		}
		if m.view != nil && (m.view.closed || r == nil || r.retiring || (r.view != m.view && r.pending != m.view) || (r.pending != nil && r.pending != m.view)) {
			return ErrGone
		}
		if m.charged() && m.view.unfinished >= 8 {
			return ErrQueueFull
		}
		// A worker waiting for a plugin slot must retry on the same
		// logical activity, including when all eight calls are parked.
		if m.plugin == nil || m.plugin.queued < 8 {
			if m.waits(r) {
				m.parked = true
				return p.enqueueLocked(m)
			}
			if p.normal < 8 {
				return p.enqueueLocked(m)
			}
		}
		if ui {
			return ErrQueueFull
		}
		space := p.space
		p.mu.Unlock()
		select {
		case <-space:
			p.mu.Lock()
		case <-timeout:
			p.mu.Lock()
			return queryTimeout()
		}
	}
}

// Take the first eligible command. A rebuild stays behind earlier work
// for other activities, then unblocks its own view's original FIFO entries.
func (p *MainPipe) take() (message, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, m := range p.queue {
		r := p.proxies[m.id]
		if m.waits(r) {
			continue
		}
		p.queue = slices.Delete(p.queue, i, i+1)
		if m.plugin != nil {
			m.plugin.queued--
			if m.parked {
				p.notifyLocked()
			}
		}
		if !m.lifecycle() && !m.parked {
			p.normal--
			p.notifyLocked()
		}
		return m, true
	}
	p.drains--
	if p.drains == 0 {
		p.awake = false
	}
	return message{}, false
}
func (p *MainPipe) Recv() error {
	if !p.host.OnUI() {
		return errors.New("main pipe requires UI thread")
	}
	p.mu.Lock()
	p.drains++
	p.mu.Unlock()
	for {
		m, ok := p.take()
		if !ok {
			return nil
		}
		var reply Value
		err := p.host.WithEnv(func(e Env) error {
			var err error
			reply, err = p.handle(e, m)
			return err
		})
		if m.charged() {
			p.mu.Lock()
			m.view.unfinished--
			p.mu.Unlock()
		}
		if err != nil && m.failed != nil {
			m.failed()
		}
		if m.reply != nil {
			m.reply <- result{reply, err}
		}
		if err != nil && !errors.Is(err, ErrGone) && m.kind != version {
			return err
		}
	}
}

func (p *MainPipe) handle(e Env, m message) (Value, error) {
	p.mu.Lock()
	r := p.proxies[m.id]
	if (m.owner != nil && r != m.owner) || (m.view != nil && (r == nil || (r.view != m.view && r.pending != m.view) || (r.retiring && m.kind != remove))) {
		p.mu.Unlock()
		return Value{}, ErrGone
	}
	if m.kind == create && m.view.closed {
		if r.view == m.view {
			r.rebuilding = false
		}
		p.mu.Unlock()
		return Value{}, ErrGone
	}
	if m.kind == remove && r != nil && r.pending == m.view && r.view != m.view {
		r.pending = nil
		p.mu.Unlock()
		return Value{}, nil
	}
	if m.kind == destroy || m.kind == remove {
		if r != nil && m.changing {
			p.cancelLocked(r)
			r.instance = nil
		}
		if r == nil || m.changing {
			p.mu.Unlock()
			return Value{}, nil
		}
		p.cancelLocked(r)
		view := r.webview
		r.view = nil
		r.installed = ""
		r.webview = 0
		r.instance = nil
		if m.kind == destroy {
			delete(p.proxies, m.id)
		}
		p.mu.Unlock()
		if view != 0 {
			e.DeleteGlobal(view)
		}
		if m.kind == destroy {
			e.DeleteGlobal(r.activity)
			e.DeleteGlobal(r.manager)
			if m.after != nil {
				m.after()
			}
		}
		return Value{}, nil
	}
	// Inline UI registration cannot wait for rebuild. The incoming
	// activity is usable before its new view, but the outgoing one is not.
	if m.plugin != nil {
		if r == nil || r.lifetime != m.plugin || r.rotating || r.retiring {
			p.mu.Unlock()
			return Value{}, ErrGone
		}
		if r.rebuilding || r.instance == nil {
			a, err := e.Local(r.activity)
			p.mu.Unlock()
			if err == nil {
				m.run(Context{Env: e, Activity: a})
			}
			return Value{}, err
		}
	}
	// General dispatch is process work. Keep it eligible without
	// exposing a stale context during a gap or a terminal teardown.
	if m.kind == jni && m.view == nil && m.owner == nil && r != nil && (r.rotating || r.rebuilding || r.retiring) {
		r = nil
	}
	// A worker may have queued a call just before setup enqueued the
	// replacement. Never pair the incoming activity with the outgoing view.
	if r != nil && r.webview != 0 && r.instance == nil && m.kind != create && m.kind != version {
		p.mu.Unlock()
		return Value{}, ErrGone
	}
	var a, w Ref
	var err error
	if r != nil {
		if m.kind == create || m.kind == version || m.kind == jni {
			a, err = e.Local(r.activity)
		}
		if err == nil && r.webview != 0 && m.kind != create && m.kind != version {
			w, err = e.Local(r.webview)
		}
	}
	p.mu.Unlock()
	if err != nil {
		return Value{}, err
	}
	if m.kind == jni {
		m.run(Context{e, a, w})
		return Value{}, nil
	}
	if m.kind == version {
		if a == 0 {
			return Value{}, wry.ActivityNotFoundError{}
		}
		return e.Call(a, "getVersion", "()Ljava/lang/String;")
	}
	if m.kind == create {
		return Value{}, p.create(e, a, r, m.view)
	}
	if w == 0 {
		return Value{}, ErrGone
	}
	switch m.kind {
	case eval:
		id := int32(p.evalIDs.Next())
		p.mu.Lock()
		p.evals[id] = pendingEval{m.view, r.instance, m.callback}
		p.mu.Unlock()
		js, err := e.String(m.text)
		if err == nil {
			_, err = e.Call(w, "evalScript", "(ILjava/lang/String;)V", Arg{Int: id}, obj(js))
		}
		if err != nil {
			p.mu.Lock()
			delete(p.evals, id)
			p.mu.Unlock()
		}
		return Value{}, err
	case color:
		return Value{}, setBackgroundColor(e, w, m.color)
	case getURL:
		v, _ := e.Call(w, "getUrl", "()Ljava/lang/String;")
		return v, nil
	case loadURL:
		return Value{}, load(e, w, m.text, m.headers, false, false)
	case loadHTML:
		return Value{}, load(e, w, m.text, nil, false, true)
	case cookies:
		url, err := e.String(m.text)
		if err != nil {
			return Value{}, err
		}
		v, _ := e.Call(w, "getCookies", "(Ljava/lang/String;)Ljava/lang/String;", obj(url))
		return v, nil
	case back, forward, clearData, reload:
		return e.Call(w, m.kind, "()V")
	case canBack, canForward:
		return e.Call(w, m.kind, "()Z")
	}
	return Value{}, errors.New("unknown webview message")
}

func (p *MainPipe) create(e Env, a Ref, r *proxy, v *InnerWebView) error {
	attrs := v.attrs
	scripts := make([]string, len(attrs.InitializationScripts))
	for i, s := range attrs.InitializationScripts {
		scripts[i] = s.Script
	}
	array, err := e.Strings(scripts)
	if err != nil {
		return err
	}
	p.mu.Lock()
	if p.proxies[v.activity] != r || r.rotating || r.retiring || (r.pending != v && r.view != v) {
		p.mu.Unlock()
		return ErrGone
	}
	p.cancelLocked(r)
	p.generation++
	b := &binding{key: strconv.FormatUint(p.generation, 10), view: v, done: make(chan struct{})}
	r.instance = b
	r.view = v
	if r.pending == v {
		r.pending = nil
	}
	p.mu.Unlock()
	published := false
	defer func() {
		if !published {
			p.mu.Lock()
			if r.instance == b {
				p.cancelLocked(r)
			}
			p.mu.Unlock()
		}
	}()
	id, err := e.String(b.key)
	if err != nil {
		return err
	}
	class := func(name string) (Ref, error) {
		return FindClass(e, a, p.packageName+"/"+name)
	}
	webClass, err := class("RustWebView")
	if err != nil {
		return err
	}
	w, err := e.New(webClass, "(Landroid/content/Context;[Ljava/lang/String;Ljava/lang/String;)V", a, array, id)
	if err != nil {
		return err
	}
	settings, err := e.Call(w, "getSettings", "()Landroid/webkit/WebSettings;")
	if err != nil {
		return err
	}
	if _, err = e.Call(settings.Object, "setMediaPlaybackRequiresUserGesture", "(Z)V", flag(!attrs.Autoplay)); err != nil {
		return err
	}
	if attrs.UserAgent != nil {
		ua, err := e.String(*attrs.UserAgent)
		if err != nil {
			return err
		}
		if _, err = e.Call(settings.Object, "setUserAgentString", "(Ljava/lang/String;)V", obj(ua)); err != nil {
			return err
		}
	}
	if attrs.JavaScriptDisabled {
		if _, err = e.Call(settings.Object, "setJavaScriptEnabled", "(Z)V", flag(false)); err != nil {
			return err
		}
	}
	web := "L" + p.packageName + "/RustWebView;"
	if _, err = e.Call(a, "setWebView", "("+web+")V", obj(w)); err != nil {
		return err
	}
	p.mu.Lock()
	if r.instance != b {
		p.mu.Unlock()
		return ErrGone
	}
	r.installed = b.key
	p.mu.Unlock()
	if attrs.URL != nil {
		err = load(e, w, *attrs.URL, attrs.Headers, true, false)
	} else if attrs.HTML != nil {
		err = load(e, w, *attrs.HTML, nil, true, true)
	}
	if err != nil {
		return err
	}
	if p.devtools {
		if err = e.Debugging(webClass, attrs.Devtools); err != nil {
			return err
		}
	}
	if attrs.Transparent {
		err = setBackgroundColor(e, w, wry.RGBA{})
	} else if attrs.BackgroundColor != nil {
		err = setBackgroundColor(e, w, *attrs.BackgroundColor)
	}
	if err != nil {
		return err
	}
	clientClass, err := class("RustWebViewClient")
	if err != nil {
		return err
	}
	client, err := e.New(clientClass, "("+web+"Landroid/content/Context;)V", w, a)
	if err != nil {
		return err
	}
	if _, err = e.Call(w, "setWebViewClient", "(Landroid/webkit/WebViewClient;)V", obj(client)); err != nil {
		return err
	}
	chromeClass, err := class("RustWebChromeClient")
	if err != nil {
		return err
	}
	chrome, err := e.New(chromeClass, "(L"+p.packageName+"/WryActivity;Ljava/lang/String;)V", a, id)
	if err != nil {
		return err
	}
	if _, err = e.Call(w, "setWebChromeClient", "(Landroid/webkit/WebChromeClient;)V", obj(chrome)); err != nil {
		return err
	}
	ipc, err := class("Ipc")
	if err != nil {
		return err
	}
	if _, err = e.New(ipc, "("+web+"L"+p.packageName+"/RustWebViewClient;)V", w, client); err != nil {
		return err
	}
	if _, err = e.Call(a, "setContentView", "(Landroid/view/View;)V", obj(w)); err != nil {
		return err
	}
	if hook := v.platform.OnWebViewCreated; hook != nil {
		if err := hook(Context{e, a, w}); err != nil {
			slog.Warn("wry: failed to run webview created hook", "error", err)
		}
	}
	global, err := e.Global(w)
	if err != nil {
		return err
	}
	p.mu.Lock()
	if p.proxies[v.activity] != r || r.view != v || r.instance != b {
		p.mu.Unlock()
		e.DeleteGlobal(global)
		return ErrGone
	}
	old := r.webview
	r.rebuilding = false
	r.webview = global
	published = true
	p.mu.Unlock()
	if old != 0 {
		e.DeleteGlobal(old)
	}
	return nil
}

func load(e Env, w Ref, text string, h *wry.HeaderMap, initial, html bool) error {
	s, err := e.String(text)
	if err != nil {
		if initial {
			return nil
		}
		return err
	}
	name := "loadUrl"
	if initial {
		name = "loadUrlMainThread"
	}
	if html {
		name = "loadHTMLMainThread"
	}
	if h == nil {
		_, err = e.Call(w, name, "(Ljava/lang/String;)V", obj(s))
		return err
	}
	headers := map[string]string{}
	for _, entry := range h.Iter() {
		value, _ := entry.Value.ToStr()
		headers[entry.Name.String()] = value
	}
	m, err := e.Headers(headers)
	if err != nil {
		return err
	}
	_, err = e.Call(w, name, "(Ljava/lang/String;Ljava/util/Map;)V", obj(s), obj(m))
	return err
}
func setBackgroundColor(e Env, w Ref, c wry.RGBA) error {
	argb := int32(c.A)<<24 | int32(c.R)<<16 | int32(c.G)<<8 | int32(c.B)
	_, err := e.Call(w, "setBackgroundColor", "(I)V", Arg{Int: argb})
	return err
}

const (
	create     = "create"
	eval       = "eval"
	color      = "color"
	version    = "version"
	getURL     = "url"
	cookies    = "cookies"
	jni        = "jni"
	loadURL    = "loadURL"
	loadHTML   = "loadHTML"
	reload     = "reload"
	forward    = "goForward"
	back       = "goBack"
	canForward = "canGoForward"
	canBack    = "canGoBack"
	clearData  = "clearAllBrowsingData"
	destroy    = "destroy"
	remove     = "remove"
)

type message struct {
	plugin   *activityLifetime
	parked   bool
	after    func()
	kind     string
	id       ActivityID
	owner    *proxy
	view     *InnerWebView
	text     string
	headers  *wry.HeaderMap
	color    wry.RGBA
	changing bool
	callback func(string)
	run      func(Context)
	failed   func()
	reply    chan result
}
type result struct {
	value Value
	err   error
}
