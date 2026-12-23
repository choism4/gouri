// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntime

import (
	"bytes"
	"maps"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

// The fake runtime implements the contract without a window system. It has the structure of
// tauri-runtime-wry (a map of windows, messages that run at once on the main thread and are queued
// from elsewhere) and only the methods that the tests need: the others are those of a nil interface.

type fakeType struct{ log *fakeLog }

type fakeLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *fakeLog) add(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, s)
}

func (l *fakeLog) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	lines := l.lines
	l.lines = nil
	return lines
}

// thread stands for the thread identity. Goroutines are good enough for a fake.
func thread() string {
	var b [64]byte
	id, _, _ := bytes.Cut(b[len("goroutine "):runtime.Stack(b[:], false)], []byte(" "))
	return string(id)
}

type message struct{ run, drop func() }

type fakeCore struct {
	log  *fakeLog
	main string

	mu     sync.Mutex
	wake   *sync.Cond
	queue  []message
	closed bool
	nextID uint32

	// Only for the main thread.
	windows  map[WindowID]*fakeWindow
	callback func(RunEvent)
	ready    bool
	exit     *int32
}

type fakeWindow struct {
	label     string
	title     string
	builder   *fakeBuilder
	open      bool // false from the approved close on; the listeners still get the last event
	webviews  map[uint32]*fakeWebview
	listeners map[WindowEventID]func(WindowEvent)
}

type fakeWebview struct {
	pending   *PendingWebview
	listeners map[WebviewEventID]func(WebviewEvent)
}

func (t fakeType) New(RuntimeInitArgs) (Runtime, error) {
	c := &fakeCore{log: t.log, main: thread(), windows: map[WindowID]*fakeWindow{}, callback: func(RunEvent) {}}
	c.wake = sync.NewCond(&c.mu)
	return &fakeRuntime{c: c}, nil
}

func (t fakeType) NewAnyThread(args RuntimeInitArgs) (Runtime, error) {
	switch goos {
	case "windows", "linux", "dragonfly", "freebsd", "netbsd", "openbsd":
		return t.New(args)
	}
	return nil, UnsupportedError{}
}

func (t fakeType) NewWindowBuilder() WindowBuilder {
	return &fakeBuilder{log: t.log, title: "default"}
}

func (t fakeType) NewWindowBuilderWithConfig(config *tauriutils.WindowConfig) WindowBuilder {
	return t.NewWindowBuilder().Title(config.Title).Theme(config.Theme)
}

// Messages.

func (c *fakeCore) post(m message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return FailedToSendMessageError{}
	}
	c.queue = append(c.queue, m)
	c.wake.Signal()
	return nil
}

func (c *fakeCore) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// send runs f now on the main thread, or later. If it fails, f does not run.
func (c *fakeCore) send(m message) error {
	if thread() != c.main {
		return c.post(m)
	}
	if c.isClosed() {
		return FailedToSendMessageError{}
	}
	m.run()
	return nil
}

// ask waits for the answer of f. drop runs if f never will.
func ask[T any](c *fakeCore, f func() (T, error), drop func()) (value T, err error) {
	done := make(chan struct{})
	m := message{
		run:  func() { value, err = f(); close(done) },
		drop: func() { drop(); err = FailedToReceiveMessageError{}; close(done) },
	}
	if sendErr := c.send(m); sendErr != nil {
		drop()
		return value, sendErr
	}
	<-done
	return value, err
}

func (c *fakeCore) id() uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	return c.nextID
}

// Creating.

func (c *fakeCore) createWindow(pending *PendingWindow, after func(RawWindow)) (DetachedWindow, error) {
	pending, err := pending.Take()
	if err != nil {
		return DetachedWindow{}, err
	}
	builder, ok := pending.WindowBuilder.(*fakeBuilder)
	if !ok {
		pending.Close()
		return DetachedWindow{}, InvalidArgumentError{"the window builder belongs to another runtime"}
	}
	id := WindowIDFrom(c.id())
	return ask(c, func() (DetachedWindow, error) {
		c.windows[id] = &fakeWindow{pending.Label, builder.title, builder, true, map[uint32]*fakeWebview{}, map[WindowEventID]func(WindowEvent){}}
		if after != nil {
			after(RawWindow{HWND: uintptr(id)})
		}
		detached := DetachedWindow{ID: id, Label: pending.Label, Dispatcher: fakeWindowDispatch{c: c, id: id}}
		if pending.Webview != nil {
			https := pending.Webview.WebviewAttributes.UseHTTPSScheme
			webview, err := c.addWebview(id, pending.Webview)
			if err != nil {
				c.destroy(id)
				return DetachedWindow{}, err
			}
			detached.Webview = &DetachedWindowWebview{webview, https}
		}
		return detached, nil
	}, pending.Close)
}

func (c *fakeCore) createWebview(id WindowID, pending *PendingWebview) (DetachedWebview, error) {
	pending, err := pending.Take()
	if err != nil {
		return DetachedWebview{}, err
	}
	return ask(c, func() (DetachedWebview, error) { return c.addWebview(id, pending) }, pending.Close)
}

func (c *fakeCore) addWebview(id WindowID, pending *PendingWebview) (DetachedWebview, error) {
	w := c.window(id)
	if w == nil {
		pending.Close()
		return DetachedWebview{}, WindowNotFoundError{}
	}
	// A webview is found by an ID of its own: labels are used again.
	view := c.id()
	w.webviews[view] = &fakeWebview{pending, map[WebviewEventID]func(WebviewEvent){}}
	window := &atomic.Uint32{}
	window.Store(uint32(id))
	return DetachedWebview{pending.Label, fakeWebviewDispatch{c: c, window: window, id: view}}, nil
}

// window returns the window if it is open.
func (c *fakeCore) window(id WindowID) *fakeWindow {
	if w := c.windows[id]; w != nil && w.open {
		return w
	}
	return nil
}

// Events. The listeners are called on a snapshot, in the order of a map, which is random: nobody may
// rely on one.

func notify[E any](listeners map[uint32]func(E), event E) {
	for _, f := range maps.Clone(listeners) {
		f(event)
	}
}

func (c *fakeCore) windowEvent(id WindowID, event WindowEvent) {
	if w := c.windows[id]; w != nil {
		listeners := w.listeners
		c.callback(RunEventWindowEvent{w.label, event})
		notify(listeners, event)
	}
}

func (c *fakeCore) webviewEvent(d fakeWebviewDispatch, event WebviewEvent) {
	if v := d.get(); v != nil {
		label, listeners := v.pending.Label, v.listeners
		c.callback(RunEventWebviewEvent{label, event})
		notify(listeners, event)
	}
}

func (c *fakeCore) closeRequested(id WindowID) {
	w := c.window(id)
	if w == nil {
		return
	}
	tx, rx := NewChannel[bool]()
	event := WindowEventCloseRequested{tx}
	notify(w.listeners, WindowEvent(event))
	c.callback(RunEventWindowEvent{w.label, event})
	prevent, _ := rx.TryRecv()
	rx.Close()
	if !prevent {
		c.destroy(id)
	}
}

// destroy closes the window. The system tells that it is destroyed later, as an event.
func (c *fakeCore) destroy(id WindowID) {
	w := c.window(id)
	if w == nil {
		return
	}
	w.open = false
	w.builder.Close()
	_ = c.post(message{func() {
		c.windowEvent(id, WindowEventDestroyed{})
		w.release()
		delete(c.windows, id)
		if len(c.windows) == 0 {
			c.requestExit(nil)
		}
	}, func() {}})
}

func (w *fakeWindow) release() {
	w.builder.Close()
	for id, v := range w.webviews {
		v.pending.Close()
		delete(w.webviews, id)
	}
}

func (c *fakeCore) requestExit(code *int32) {
	tx, rx := NewChannel[ExitRequestedEventAction]()
	c.callback(RunEventExitRequested{code, tx})
	_, prevent := rx.TryRecv()
	rx.Close()
	if prevent {
		return
	}
	if code == nil {
		code = new(int32)
	}
	c.exit = code
}

// turn handles what is queued. It returns whether the loop goes on.
func (c *fakeCore) turn(wait bool) bool {
	c.mu.Lock()
	for wait && len(c.queue) == 0 {
		c.wake.Wait()
	}
	queue := c.queue
	c.queue = nil
	c.mu.Unlock()
	for i, m := range queue {
		m.run()
		if c.exit != nil {
			c.mu.Lock()
			c.queue = append(queue[i+1:], c.queue...)
			c.mu.Unlock()
			return false
		}
	}
	c.callback(RunEventMainEventsCleared{})
	return c.exit == nil
}

func (c *fakeCore) start(callback func(RunEvent)) {
	c.callback = callback
	if !c.ready {
		c.ready = true
		callback(RunEventReady{})
	}
}

// end is what upstream does by dropping the last reference to the context.
func (c *fakeCore) end() {
	c.mu.Lock()
	queue := c.queue
	c.queue, c.closed = nil, true
	c.mu.Unlock()
	for _, m := range queue {
		m.drop()
	}
	for id, w := range c.windows {
		w.release()
		delete(c.windows, id)
	}
}

type fakeRuntime struct {
	Runtime
	c    *fakeCore
	used bool
}

func (r *fakeRuntime) check() error {
	switch {
	case thread() != r.c.main:
		return WrongThreadError{}
	case r.used:
		return AlreadyUsedError{"runtime"}
	}
	return nil
}

func (r *fakeRuntime) CreateProxy() EventLoopProxy { return fakeProxy{r.c} }
func (r *fakeRuntime) Handle() RuntimeHandle       { return fakeHandle{c: r.c} }

func (r *fakeRuntime) CreateWindow(pending *PendingWindow, after func(RawWindow)) (DetachedWindow, error) {
	if err := r.check(); err != nil {
		pending.Close()
		return DetachedWindow{}, err
	}
	return r.c.createWindow(pending, after)
}

func (r *fakeRuntime) CreateWebview(id WindowID, pending *PendingWebview) (DetachedWebview, error) {
	if err := r.check(); err != nil {
		pending.Close()
		return DetachedWebview{}, err
	}
	return r.c.createWebview(id, pending)
}

func (r *fakeRuntime) RunIteration(callback func(RunEvent)) error {
	if err := r.check(); err != nil {
		return err
	}
	if callback == nil {
		return InvalidArgumentError{"the callback is nil"}
	}
	r.c.start(callback)
	r.c.turn(false)
	r.c.exit = nil
	callback(RunEventExit{})
	return nil
}

func (r *fakeRuntime) RunReturn(callback func(RunEvent)) (int32, error) {
	if err := r.check(); err != nil {
		return 0, err
	}
	if callback == nil {
		return 0, InvalidArgumentError{"the callback is nil"}
	}
	r.used = true
	r.c.start(callback)
	for r.c.exit != nil || r.c.turn(true) {
		if r.c.exit != nil {
			break
		}
	}
	callback(RunEventExit{})
	r.c.end()
	return *r.c.exit, nil
}

func (r *fakeRuntime) Close() {
	if r.check() == nil {
		r.used = true
		r.c.end()
	}
}

type fakeProxy struct{ c *fakeCore }

func (p fakeProxy) SendEvent(event UserEvent) error {
	if p.c.post(message{func() { p.c.callback(RunEventUserEvent{event}) }, func() {}}) != nil {
		return EventLoopClosedError{}
	}
	return nil
}

type fakeHandle struct {
	RuntimeHandle
	c *fakeCore
}

func (h fakeHandle) CreateProxy() EventLoopProxy { return fakeProxy{h.c} }

func (h fakeHandle) RequestExit(code int32) error {
	return h.c.post(message{func() { h.c.requestExit(&code) }, func() {}})
}

func (h fakeHandle) CreateWindow(pending *PendingWindow, after func(RawWindow)) (DetachedWindow, error) {
	return h.c.createWindow(pending, after)
}

func (h fakeHandle) CreateWebview(id WindowID, pending *PendingWebview) (DetachedWebview, error) {
	return h.c.createWebview(id, pending)
}

func (h fakeHandle) RunOnMainThread(f func()) error {
	if f == nil {
		return InvalidArgumentError{"the function is nil"}
	}
	return h.c.send(message{f, func() {}})
}

func (h fakeHandle) PrimaryMonitor() (*Monitor, error) {
	return ask(h.c, func() (*Monitor, error) { return nil, nil }, func() {})
}

func (h fakeHandle) SetDockVisibility(bool) error { return h.RunOnMainThread(func() {}) }

func (h fakeHandle) RemoveDataStore([16]byte, func(error)) error { return UnsupportedError{} }

func (h fakeHandle) RunOnAndroidContext(f func(env, activity, webview any)) {
	if f != nil {
		_ = h.RunOnMainThread(func() { f("env", "activity", nil) })
	}
}

type fakeWindowDispatch struct {
	WindowDispatch
	c  *fakeCore
	id WindowID
}

func (d fakeWindowDispatch) RunOnMainThread(f func()) error {
	return fakeHandle{c: d.c}.RunOnMainThread(f)
}

func (d fakeWindowDispatch) OnWindowEvent(f func(WindowEvent)) WindowEventID {
	id := d.c.id()
	_ = d.c.post(message{func() {
		if w := d.c.window(d.id); w != nil && f != nil {
			w.listeners[id] = f
		}
	}, func() {}})
	return id
}

func (d fakeWindowDispatch) Title() (string, error) {
	return ask(d.c, func() (string, error) {
		w := d.c.window(d.id)
		if w == nil {
			return "", FailedToReceiveMessageError{}
		}
		return w.title, nil
	}, func() {})
}

func (d fakeWindowDispatch) SetTitle(title string) error {
	return d.RunOnMainThread(func() {
		if w := d.c.window(d.id); w != nil {
			w.title = title
		}
	})
}

func (d fakeWindowDispatch) SetPosition(position dpi.Position) error {
	if position == nil {
		return InvalidArgumentError{"the position is nil"}
	}
	return d.RunOnMainThread(func() {
		if p, ok := position.(dpi.PhysicalPosition); ok && d.c.window(d.id) != nil {
			d.c.windowEvent(d.id, WindowEventMoved{p})
		}
	})
}

func (d fakeWindowDispatch) CreateWebview(pending *PendingWebview) (DetachedWebview, error) {
	return d.c.createWebview(d.id, pending)
}

func (d fakeWindowDispatch) CreateWindow(pending *PendingWindow, after func(RawWindow)) (DetachedWindow, error) {
	return d.c.createWindow(pending, after)
}

func (d fakeWindowDispatch) Close() error {
	return d.c.post(message{func() { d.c.closeRequested(d.id) }, func() {}})
}

func (d fakeWindowDispatch) Destroy() error {
	return d.c.post(message{func() { d.c.destroy(d.id) }, func() {}})
}

type fakeWebviewDispatch struct {
	WebviewDispatch
	c      *fakeCore
	window *atomic.Uint32 // shared by the copies, as Reparent changes it for all
	id     uint32
}

func (d fakeWebviewDispatch) get() *fakeWebview {
	if w := d.c.window(WindowID(d.window.Load())); w != nil {
		return w.webviews[d.id]
	}
	return nil
}

func (d fakeWebviewDispatch) Reparent(to WindowID) error {
	_, err := ask(d.c, func() (struct{}, error) {
		v := d.get()
		if v == nil {
			return struct{}{}, FailedToSendMessageError{}
		}
		delete(d.c.windows[WindowID(d.window.Load())].webviews, d.id)
		target := d.c.window(to)
		if target == nil {
			v.pending.Close()
			return struct{}{}, FailedToReceiveMessageError{}
		}
		target.webviews[d.id] = v
		d.window.Store(uint32(to))
		return struct{}{}, nil
	}, func() {})
	return err
}

func (d fakeWebviewDispatch) OnWebviewEvent(f func(WebviewEvent)) WebviewEventID {
	id := d.c.id()
	_ = d.c.post(message{func() {
		if v := d.get(); v != nil && f != nil {
			v.listeners[id] = f
		}
	}, func() {}})
	return id
}

func (d fakeWebviewDispatch) URL() (string, error) {
	return ask(d.c, func() (string, error) {
		if v := d.get(); v != nil {
			return v.pending.URL, nil
		}
		return "", FailedToReceiveMessageError{}
	}, func() {})
}

func (d fakeWebviewDispatch) Navigate(to *url.URL) error {
	if to == nil {
		return InvalidArgumentError{"the url is nil"}
	}
	return fakeHandle{c: d.c}.RunOnMainThread(func() {
		v := d.get()
		if v == nil || v.pending.NavigationHandler != nil && !v.pending.NavigationHandler(to) {
			return
		}
		v.pending.URL = to.AsStr()
		if v.pending.OnPageLoadHandler != nil {
			v.pending.OnPageLoadHandler(to, PageLoadEventStarted)
		}
	})
}

func (d fakeWebviewDispatch) Close() error {
	return d.c.send(message{func() {
		if v := d.get(); v != nil {
			v.pending.Close()
			delete(d.c.windows[WindowID(d.window.Load())].webviews, d.id)
		}
	}, func() {}})
}

// fakeBuilder changes itself, as upstream may.
type fakeBuilder struct {
	WindowBuilder
	log    *fakeLog
	title  string
	theme  *tauriutils.Theme
	icon   bool
	closed bool
}

func (b *fakeBuilder) Clone() WindowBuilder { c := *b; return &c }

func (b *fakeBuilder) Close() {
	if !b.closed {
		b.closed = true
		b.log.add("builder of " + b.title + " released")
	}
}

func (b *fakeBuilder) Title(title string) WindowBuilder                     { b.title = title; return b }
func (b *fakeBuilder) Theme(theme *tauriutils.Theme) WindowBuilder          { b.theme = theme; return b }
func (b *fakeBuilder) GetTheme() *tauriutils.Theme                          { return b.theme }
func (b *fakeBuilder) HasIcon() bool                                        { return b.icon }
func (b *fakeBuilder) TitleBarStyle(tauriutils.TitleBarStyle) WindowBuilder { return b }

func (b *fakeBuilder) Icon(icon Icon) (WindowBuilder, error) {
	if len(icon.RGBA) != int(icon.Width)*int(icon.Height)*4 {
		b.Close()
		return nil, InvalidIconError{errTest}
	}
	b.icon = true
	return b, nil
}
