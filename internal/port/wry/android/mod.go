// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from wry 0.57.4, src/android/mod.rs.
// A4 supplies the binding.rs entry points and document-start fallback.
package android

import (
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/wry"
)

type Context struct {
	Env               Env
	Activity, WebView Ref
}

var _ wry.WebViewBackend = (*MainPipe)(nil)
var _ wry.WebViewExtAndroid = (*InnerWebView)(nil)

// Destroy is the UI notification, queued behind earlier operations. Capture
// the proxy, since the activity ID alone may be reused before delivery.
func (p *MainPipe) Destroy(id ActivityID, webID string, changing bool) error {
	return p.DestroyMatched(id, webID, changing, nil)
}

// DestroyMatched checks the actual receiver before queuing removal. The
// predicate must be JNI IsSameObject only, since it runs under the mutex.
func (p *MainPipe) DestroyMatched(id ActivityID, webID string, changing bool, same func(Ref) bool) error {
	return p.DestroyObserved(id, webID, changing, same, nil)
}

// DestroyObserved executes the diagnostic only after final release. There is
// no second send that could fail the activity callback under saturation.
func (p *MainPipe) DestroyObserved(id ActivityID, webID string, changing bool, same func(Ref) bool, after func()) error {
	p.mu.Lock()
	owner := p.proxies[id]
	defer p.mu.Unlock()
	if owner == nil || owner.retiring || (same != nil && !same(owner.activity)) || (same == nil && webID != "" && owner.installed != webID && (owner.view == nil || owner.view.id != webID)) {
		return ErrGone
	}
	if changing && owner.rotating {
		return nil
	}
	if err := p.enqueueLocked(message{kind: destroy, id: id, owner: owner, changing: changing, after: after}); err != nil {
		return err
	}
	owner.retiring = !changing
	owner.rotating = changing
	p.parkLocked(id, owner)
	p.cancelLocked(owner)
	return nil
}
func (p *MainPipe) AndroidSetup(e Env, activity Ref) error {
	id, err := e.Call(activity, "getId", "()I")
	if err != nil {
		return err
	}
	m, err := e.Call(activity, "getWindowManager", "()Landroid/view/WindowManager;")
	if err != nil {
		return err
	}
	key := ActivityID(id.Int)
	_, err = p.register(e, key, activity, m.Object)
	return err
}

type InnerWebView struct {
	unfinished int  // ordinary work, including the executing callback, under pipe.mu
	closed     bool // protected by pipe.mu
	pipe       *MainPipe
	activity   ActivityID
	id         string
	attrs      wry.WebViewAttributes
	platform   wry.PlatformSpecificWebViewAttributes
	origins    []string
}

// WindowHandle borrows a local manager from the frame opened by New.
type WindowHandle func(Env) (Ref, error)

func (h WindowHandle) WindowHandle() (any, error) { return h, nil }

func (p *MainPipe) NewAsChild(w wry.HasWindowHandle, a *wry.WebViewAttributes, pl *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return p.New(w, a, pl)
}
func (p *MainPipe) New(w wry.HasWindowHandle, a *wry.WebViewAttributes, pl *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	raw, err := w.WindowHandle()
	if err != nil {
		return nil, err
	}
	handle, ok := raw.(WindowHandle)
	if !ok {
		return nil, wry.UnsupportedWindowHandleError{}
	}
	var activity ActivityID
	var owner *proxy
	err = p.host.WithEnv(func(e Env) error {
		m, err := handle(e)
		if err != nil {
			return err
		}
		activity, owner, err = p.activityForManager(e, m)
		return err
	})
	if err != nil {
		return nil, err
	}
	v := &InnerWebView{pipe: p, activity: activity, attrs: *a, platform: *pl}
	v.attrs.InitializationScripts = slices.Clone(a.InitializationScripts)
	v.attrs.CustomProtocols = maps.Clone(a.CustomProtocols)
	v.attrs.Headers = a.Headers.Clone()
	v.attrs.HTML = copyValue(a.HTML)
	v.attrs.UserAgent = copyValue(a.UserAgent)
	v.attrs.BackgroundColor = copyValue(a.BackgroundColor)
	v.platform.AssetLoaderDomain = copyValue(pl.AssetLoaderDomain)
	if a.URL != nil {
		raw := *a.URL
		if protocol, _, ok := strings.Cut(raw, "://"); ok {
			if _, found := a.CustomProtocols[protocol]; found {
				raw = wry.ApplyURIWorkAround(raw, v.scheme(), protocol)
			}
		}
		v.attrs.URL = &raw
	}
	v.platform.IPCOrigins = slices.Clone(pl.IPCOrigins)
	v.origins = v.senderOrigins()
	if a.ID != nil {
		v.id = *a.ID
	} else {
		v.id = strconv.FormatUint(uint64(p.ids.Next()), 10)
	}
	p.mu.Lock()
	if p.proxies[activity] != owner || owner.retiring || owner.rotating || owner.pending != nil {
		p.mu.Unlock()
		return nil, ErrGone
	}
	// The six callback registries and asset domain are kept together. An ID
	// collision must not route IPC from one activity into another.
	for _, r := range p.proxies {
		if (r.view != nil && r.view.id == v.id) || (r.pending != nil && r.pending.id == v.id) {
			p.mu.Unlock()
			return nil, errors.New("duplicate live webview ID")
		}
	}
	if err = p.enqueueLocked(message{kind: create, id: activity, view: v}); err != nil {
		p.mu.Unlock()
		return nil, err
	}
	owner.pending = v
	p.mu.Unlock()
	return v, nil
}
func (v *InnerWebView) scheme() string {
	if v.platform.UseHTTPS {
		return "https"
	}
	return "http"
}

// Request is the mod.rs custom-protocol closure. A4 supplies the response
// injector and calls this off the UI thread.
func (v *InnerWebView) Request(req wry.Request[[]byte], documentStart bool, inject func(wry.Response[[]byte], []wry.InitializationScript) wry.Response[[]byte]) (wry.Response[[]byte], bool) {
	return v.request(req, documentStart, inject, nil)
}
func (v *InnerWebView) request(req wry.Request[[]byte], documentStart bool, inject func(wry.Response[[]byte], []wry.InitializationScript) wry.Response[[]byte], expected *binding) (wry.Response[[]byte], bool) {
	v.pipe.mu.Lock()
	owner := v.pipe.proxies[v.activity]
	if owner == nil || owner.retiring || owner.view != v || owner.instance == nil || (expected != nil && owner.instance != expected) {
		v.pipe.mu.Unlock()
		return wry.Response[[]byte]{}, false
	}
	instance := owner.instance
	v.pipe.mu.Unlock()
	uri := req.URI.String()
	for name, h := range v.attrs.CustomProtocols {
		if !wry.IsWorkAroundURI(uri, v.scheme(), name) {
			continue
		}
		if original, err := porthttp.ParseURI(wry.RevertURIWorkAround(uri, v.scheme(), name)); err == nil {
			req.URI = original
		}
		ch := make(chan wry.Response[[]byte], 1)
		h(v.id, req, wry.NewRequestAsyncResponder(func(resp wry.Response[[]byte]) {
			if !documentStart {
				resp = inject(resp, v.attrs.InitializationScripts)
			}
			ch <- resp
		}))
		select {
		case resp := <-ch:
			v.pipe.mu.Lock()
			defer v.pipe.mu.Unlock()
			r := v.pipe.proxies[v.activity]
			if r == owner && !r.retiring && r.view == v && r.instance == instance {
				return resp, true
			}
			return wry.Response[[]byte]{}, false
		case <-instance.done:
		case <-time.After(3 * v.pipe.timeout):
			slog.Warn("wry: protocol response timed out")
		case <-v.pipe.done:
		}
		break
	}
	return wry.Response[[]byte]{}, false
}
func (v *InnerWebView) send(m message) error { m.id = v.activity; m.view = v; return v.pipe.send(m) }
func queryTimeout() error                    { return wry.ReceiverTimeoutError{Err: errors.New("main pipe timeout")} }
func (p *MainPipe) query(m message) (Value, error) {
	m.reply = make(chan result, 1)
	timer := time.NewTimer(p.timeout)
	defer timer.Stop()
	if err := p.admit(m, timer.C); err != nil {
		return Value{}, err
	}
	select {
	case r := <-m.reply:
		return r.value, r.err
	case <-p.done:
		return Value{}, ErrGone
	case <-timer.C:
		return Value{}, queryTimeout()
	}
}
func (v *InnerWebView) query(kind, text string) (Value, error) {
	return v.pipe.query(message{id: v.activity, view: v, kind: kind, text: text})
}

func (*InnerWebView) Print() error           { return nil }
func (v *InnerWebView) ID() string           { return v.id }
func (v *InnerWebView) URL() (string, error) { r, err := v.query(getURL, ""); return r.Text, err }
func (v *InnerWebView) Eval(js string, f func(string)) error {
	return v.send(message{kind: eval, text: js, callback: f})
}

// CompleteEval is the A4 result hook. The ID is consumed exactly once.
func (p *MainPipe) CompleteEval(webID string, id int32, value string) bool {
	p.mu.Lock()
	entry, ok := p.evals[id]
	if !ok || entry.instance == nil || entry.instance.key != webID {
		p.mu.Unlock()
		return false
	}
	delete(p.evals, id)
	r := p.proxies[entry.view.activity]
	valid := r != nil && !r.retiring && r.view == entry.view && r.instance == entry.instance
	p.mu.Unlock()
	if valid && entry.callback != nil {
		entry.callback(value)
	}
	return valid
}
func (*InnerWebView) OpenDevtools()        {}
func (*InnerWebView) CloseDevtools()       {}
func (*InnerWebView) IsDevtoolsOpen() bool { return false }
func (*InnerWebView) Zoom(float64) error   { return nil }
func (v *InnerWebView) SetBackgroundColor(c wry.RGBA) error {
	return v.send(message{kind: color, color: c})
}
func (v *InnerWebView) LoadURL(s string) error { return v.LoadURLWithHeaders(s, nil) }
func (v *InnerWebView) LoadURLWithHeaders(s string, h *wry.HeaderMap) error {
	return v.send(message{kind: loadURL, text: s, headers: h.Clone()})
}
func (v *InnerWebView) LoadHTML(s string) error { return v.send(message{kind: loadHTML, text: s}) }
func (v *InnerWebView) Reload() error           { return v.send(message{kind: reload}) }
func (v *InnerWebView) GoForward() error        { return v.send(message{kind: forward}) }
func (v *InnerWebView) GoBack() error           { return v.send(message{kind: back}) }
func (v *InnerWebView) CanGoForward() (bool, error) {
	r, err := v.query(canForward, "")
	return r.Int != 0, err
}
func (v *InnerWebView) CanGoBack() (bool, error) {
	r, err := v.query(canBack, "")
	return r.Int != 0, err
}
func (v *InnerWebView) ClearAllBrowsingData() error { return v.send(message{kind: clearData}) }
func (v *InnerWebView) CookiesForURL(url string) ([]wry.Cookie, error) {
	r, err := v.query(cookies, url)
	if err != nil {
		return nil, err
	}
	var out []wry.Cookie
	for _, pair := range strings.Split(r.Text, "; ") {
		name, value, ok := strings.Cut(pair, "=")
		if ok && strings.TrimSpace(name) != "" {
			out = append(out, wry.Cookie{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value)})
		}
	}
	return out, nil
}
func (*InnerWebView) SetCookie(*wry.Cookie) error    { return nil }
func (*InnerWebView) DeleteCookie(*wry.Cookie) error { return nil }
func (*InnerWebView) Cookies() ([]wry.Cookie, error) { return []wry.Cookie{}, nil }
func (*InnerWebView) Bounds() (wry.Rect, error)      { return wry.DefaultRect(), nil }
func (*InnerWebView) SetBounds(wry.Rect) error       { return nil }
func (*InnerWebView) SetVisible(bool) error          { return nil }
func (*InnerWebView) Focus() error                   { return nil }
func (*InnerWebView) FocusParent() error             { return nil }
func (v *InnerWebView) Close() error                 { return v.send(message{kind: remove}) }

type JniHandle struct {
	p        *MainPipe
	activity ActivityID
	view     *InnerWebView
}

func (v *InnerWebView) Handle() any { return JniHandle{v.pipe, v.activity, v} }
func (h JniHandle) Exec(f func(Context)) error {
	return h.p.send(message{kind: jni, id: h.activity, run: f, view: h.view})
}
func (p *MainPipe) WebViewVersion() (string, error) {
	for {
		if id, ok := p.first(); ok {
			r, err := p.query(message{kind: version, id: id})
			return r.Text, err
		}
		select {
		case <-p.done:
			return "", ErrGone
		case <-time.After(100 * time.Millisecond):
		}
	}
}
func (p *MainPipe) Dispatch(f func(Context)) error {
	id, _ := p.first()
	return JniHandle{p, id, nil}.Exec(f)
}

// FindClass calls the application's class loader in the borrowed frame.
func FindClass(e Env, activity Ref, name string) (Ref, error) {
	if strings.ContainsRune(name, 0) {
		return 0, errors.New("wry: invalid class name")
	}
	return e.AppClass(activity, strings.ReplaceAll(name, "/", "."))
}

// DispatchContext is Dispatch for callers that wait for registration.
// Queuing from the UI thread would deadlock such a caller. Enter another
// local frame there. A failed admission, frame or shutdown must also
// complete the wait, with an empty context and without holding the lock.
func (p *MainPipe) DispatchContext(f func(Context)) {
	var once sync.Once
	run := func(c Context) { once.Do(func() { f(c) }) }
	fail := func() { run(Context{}) }
	p.mu.Lock()
	id, ok := p.firstLocked()
	if !ok {
		p.mu.Unlock()
		fail()
		return
	}
	m := message{kind: jni, id: id, run: run, failed: fail, plugin: p.proxies[id].lifetime}
	p.mu.Unlock()
	if p.host.OnUI() {
		if err := p.host.WithEnv(func(e Env) error { _, err := p.handle(e, m); return err }); err != nil {
			fail()
		}
	} else if err := p.send(m); err != nil {
		fail()
	}
}

// Shutdown is called by the UI host before unregistering and closing the pipe.
func (p *MainPipe) Shutdown(e Env) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	close(p.done)
	live := p.proxies
	p.proxies = make(map[ActivityID]*proxy)
	clear(p.evals)
	for _, r := range live {
		p.cancelLocked(r)
	}
	for _, m := range p.queue {
		if m.charged() {
			m.view.unfinished--
		}
	}
	pending := p.queue
	p.queue = nil
	p.normal = 0
	p.notifyLocked()
	p.mu.Unlock()
	for _, m := range pending {
		if m.failed != nil {
			m.failed()
		}
	}
	for _, r := range live {
		if r.webview != 0 {
			e.DeleteGlobal(r.webview)
		}
		e.DeleteGlobal(r.activity)
		e.DeleteGlobal(r.manager)
	}
}

// ForActivity posts work for the current activity instance.
func (p *MainPipe) ForActivity(id ActivityID, run func(Context)) error {
	p.mu.Lock()
	owner := p.proxies[id]
	p.mu.Unlock()
	if owner == nil {
		return ErrGone
	}
	return p.send(message{kind: jni, id: id, run: run, owner: owner})
}

func copyValue[T any](v *T) *T {
	if v == nil {
		return nil
	}
	x := *v
	return &x
}

// Bindings is A4's lookup for the callbacks registered by mod.rs. The caller
// must release the snapshot after the callback. No lock crosses a user hook.
type Bindings struct {
	View        *InnerWebView
	IPC         func(wry.Request[string])
	Title       func(string)
	Navigate    func(string) bool
	Load        func(wry.PageLoadEvent, string)
	Permission  func(wry.PermissionKind) wry.PermissionResponse
	AssetDomain *string
}

func (p *MainPipe) Bindings(id string) (Bindings, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.proxies {
		if v := r.view; !r.retiring && v != nil && r.instance != nil && r.instance.key == id {
			a := &v.attrs
			return Bindings{v, a.IPCHandler, a.DocumentTitleChangedHandler, a.NavigationHandler, a.OnPageLoadHandler, a.PermissionHandler, copyValue(v.platform.AssetLoaderDomain)}, true
		}
	}
	return Bindings{}, false
}
