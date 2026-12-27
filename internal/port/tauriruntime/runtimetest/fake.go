// SPDX-License-Identifier: Apache-2.0 OR MIT

package runtimetest

import (
	"bytes"
	"maps"
	"os"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Fake is a RuntimeType without a window system. It has the structure of tauri-runtime-wry: a map of
// windows, and messages that run at once on the main thread and are queued from elsewhere. The zero
// value is ready to use.
//
// A window keeps what it is told in a State. There is one monitor with the scale factor 1. Commands
// that leave nothing to look at write a line to the log.
type Fake struct {
	// GOOS is the system that the fake behaves like, or "" for the one it runs on.
	GOOS string
	// Exit is what Run calls at the end instead of os.Exit, if it is set.
	Exit func(code int32)

	mu    sync.Mutex
	lines []string
}

// Log adds a line to the log.
func (f *Fake) Log(line string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lines = append(f.lines, line)
}

// TakeLog returns the log and empties it.
func (f *Fake) TakeLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	lines := f.lines
	f.lines = nil
	return lines
}

func (f *Fake) goos() string {
	if f.GOOS == "" {
		return runtime.GOOS
	}
	return f.GOOS
}

func mobile(goos string) bool { return goos == "ios" || goos == "android" }

// thread stands for the thread identity. Goroutines are good enough for a fake.
func thread() string {
	var b [64]byte
	id, _, _ := bytes.Cut(b[len("goroutine "):runtime.Stack(b[:], false)], []byte(" "))
	return string(id)
}

func (f *Fake) New(rt.RuntimeInitArgs) (rt.Runtime, error) {
	c := &core{fake: f, main: thread(), windows: map[rt.WindowID]*window{}, callback: func(rt.RunEvent) {}}
	c.wake = sync.NewCond(&c.mu)
	return &FakeRuntime{c: c}, nil
}

func (f *Fake) NewAnyThread(args rt.RuntimeInitArgs) (rt.Runtime, error) {
	switch f.goos() {
	case "windows", "linux", "dragonfly", "freebsd", "netbsd", "openbsd":
		return f.New(args)
	}
	return nil, rt.UnsupportedError{}
}

func (f *Fake) NewWindowBuilder() rt.WindowBuilder {
	return &builder{fake: f, state: State{
		Title: "default", Resizable: true, Maximizable: true, Minimizable: true, Closable: true,
		Decorated: true, Visible: true, Focusable: true, Enabled: true, Size: dpi.PhysicalSize{Width: 800, Height: 600},
	}}
}

// NewWindowBuilderWithConfig takes the parts of the configuration that a State has.
func (f *Fake) NewWindowBuilderWithConfig(config *tauriutils.WindowConfig) rt.WindowBuilder {
	b := f.NewWindowBuilder().(*builder)
	if config == nil {
		return b
	}
	s := &b.state
	s.Title, s.Theme = config.Title, clone(config.Theme)
	s.Resizable, s.Maximizable, s.Minimizable, s.Closable = config.Resizable, config.Maximizable, config.Minimizable, config.Closable
	s.Fullscreen, s.Focused, s.Focusable, s.Maximized = config.Fullscreen, config.Focus, config.Focusable, config.Maximized
	s.Visible, s.Decorated, s.AlwaysOnTop = config.Visible, config.Decorations, config.AlwaysOnTop
	b.InnerSize(config.Width, config.Height)
	if config.X != nil && config.Y != nil {
		b.Position(*config.X, *config.Y)
	}
	return b
}

func clone[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

type message struct{ run, drop func() }

func command(f func()) message { return message{f, func() {}} }

type core struct {
	fake *Fake
	main string

	mu     sync.Mutex
	wake   *sync.Cond
	queue  []message
	closed bool
	nextID uint32

	// Only for the main thread.
	windows  map[rt.WindowID]*window
	callback func(rt.RunEvent)
	ready    bool
	exit     *int32
}

type window struct {
	label     string
	builder   *builder
	open      bool // false from the approved close on; what needs only the entry still works
	webviews  map[uint32]*webview
	listeners map[rt.WindowEventID]func(rt.WindowEvent)
}

type webview struct {
	pending   *rt.PendingWebview
	bounds    rt.Rect
	devtools  bool
	cookies   []rt.Cookie
	listeners map[rt.WebviewEventID]func(rt.WebviewEvent)
}

// Messages.

func (c *core) post(m message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return rt.FailedToSendMessageError{}
	}
	c.queue = append(c.queue, m)
	c.wake.Signal()
	return nil
}

func (c *core) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// send runs m now on the main thread, or later. If it fails, m does not run.
func (c *core) send(m message) error {
	if thread() != c.main {
		return c.post(m)
	}
	if c.isClosed() {
		return rt.FailedToSendMessageError{}
	}
	m.run()
	return nil
}

// ask waits for the answer of f. drop runs if f never will.
func ask[T any](c *core, f func() (T, error), drop func()) (value T, err error) {
	done := make(chan struct{})
	m := message{
		run:  func() { value, err = f(); close(done) },
		drop: func() { drop(); err = rt.FailedToReceiveMessageError{}; close(done) },
	}
	if sendErr := c.send(m); sendErr != nil {
		drop()
		return value, sendErr
	}
	<-done
	return value, err
}

func (c *core) id() uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	return c.nextID
}

// Creating.

func (c *core) createWindow(pending *rt.PendingWindow, after func(rt.RawWindow)) (rt.DetachedWindow, error) {
	pending, err := pending.Take()
	if err != nil {
		return rt.DetachedWindow{}, err
	}
	b, ok := pending.WindowBuilder.(*builder)
	if !ok {
		pending.Close()
		return rt.DetachedWindow{}, rt.InvalidArgumentError{What: "the window builder belongs to another runtime"}
	}
	id := rt.WindowIDFrom(c.id())
	return ask(c, func() (rt.DetachedWindow, error) {
		c.windows[id] = &window{pending.Label, b, true, map[uint32]*webview{}, map[rt.WindowEventID]func(rt.WindowEvent){}}
		if after != nil {
			after(rt.RawWindow{HWND: uintptr(id)})
		}
		detached := rt.DetachedWindow{ID: id, Label: pending.Label, Dispatcher: windowDispatch{c, id}}
		if pending.Webview != nil {
			https := pending.Webview.WebviewAttributes.UseHTTPSScheme
			view, err := c.addWebview(id, pending.Webview, rt.WindowNotFoundError{})
			if err != nil {
				return rt.DetachedWindow{}, err
			}
			view.Label = pending.Label
			detached.Webview = &rt.DetachedWindowWebview{Webview: view, UseHTTPSScheme: https}
		}
		return detached, nil
	}, pending.Close)
}

// createWebview fails with missing if there is no such window, or it is closed.
func (c *core) createWebview(id rt.WindowID, pending *rt.PendingWebview, missing error) (rt.DetachedWebview, error) {
	pending, err := pending.Take()
	if err != nil {
		return rt.DetachedWebview{}, err
	}
	return ask(c, func() (rt.DetachedWebview, error) { return c.addWebview(id, pending, missing) }, pending.Close)
}

func (c *core) addWebview(id rt.WindowID, pending *rt.PendingWebview, missing error) (rt.DetachedWebview, error) {
	w := c.window(id)
	if w == nil {
		pending.Close()
		return rt.DetachedWebview{}, missing
	}
	// A webview is found by an ID of its own: labels are used again.
	view := c.id()
	v := &webview{pending: pending, bounds: rt.DefaultRect(), listeners: map[rt.WebviewEventID]func(rt.WebviewEvent){}}
	if b := pending.WebviewAttributes.Bounds; b != nil {
		v.bounds = *b
	}
	w.webviews[view] = v
	at := &atomic.Uint32{}
	at.Store(uint32(id))
	return rt.DetachedWebview{Label: pending.Label, Dispatcher: webviewDispatch{c, at, view}}, nil
}

// window returns the window if it is open.
func (c *core) window(id rt.WindowID) *window {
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

func (c *core) windowEvent(id rt.WindowID, event rt.WindowEvent) {
	if w := c.windows[id]; w != nil {
		c.callback(rt.RunEventWindowEvent{Label: w.label, Event: event})
		notify(w.listeners, event)
	}
}

func (c *core) webviewEvent(d webviewDispatch, event rt.WebviewEvent) {
	if w := c.windows[rt.WindowID(d.window.Load())]; w != nil && w.webviews[d.id] != nil {
		v := w.webviews[d.id]
		c.callback(rt.RunEventWebviewEvent{Label: v.pending.Label, Event: event})
		notify(v.listeners, event)
	}
}

// closeRequested asks also for a window that is closed already, until it is destroyed.
func (c *core) closeRequested(id rt.WindowID) {
	w := c.windows[id]
	if w == nil {
		return
	}
	tx, rx := rt.NewChannel[bool]()
	event := rt.WindowEventCloseRequested{SignalTx: tx}
	notify(w.listeners, rt.WindowEvent(event))
	c.callback(rt.RunEventWindowEvent{Label: w.label, Event: event})
	prevent, _ := rx.TryRecv()
	rx.Close()
	if !prevent {
		c.destroy(id)
	}
}

// destroy closes the window. The system tells that it is destroyed later, as an event.
func (c *core) destroy(id rt.WindowID) {
	w := c.window(id)
	if w == nil {
		return
	}
	w.open = false
	w.builder.Close()
	_ = c.post(command(func() {
		c.windowEvent(id, rt.WindowEventDestroyed{})
		w.release()
		delete(c.windows, id)
		if len(c.windows) == 0 {
			c.requestExit(nil)
		}
	}))
}

func (w *window) release() {
	w.builder.Close()
	for id, v := range w.webviews {
		v.pending.Close()
		delete(w.webviews, id)
	}
}

func (c *core) requestExit(code *int32) {
	tx, rx := rt.NewChannel[rt.ExitRequestedEventAction]()
	c.callback(rt.RunEventExitRequested{Code: code, Tx: tx})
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

// turn handles what is queued, until the exit is decided.
func (c *core) turn(wait bool) {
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
			return
		}
	}
	c.callback(rt.RunEventMainEventsCleared{})
}

// start tells that the loop is ready: macOS once, the others each time.
func (c *core) start(callback func(rt.RunEvent)) {
	c.callback = callback
	if !c.ready || c.fake.goos() != "darwin" {
		c.ready = true
		callback(rt.RunEventReady{})
	}
}

// end is what upstream does by dropping the last reference to the context.
func (c *core) end() {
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

// FakeRuntime is the Runtime that a Fake makes.
type FakeRuntime struct {
	c    *core
	used bool
}

func (r *FakeRuntime) check() error {
	switch {
	case thread() != r.c.main:
		return rt.WrongThreadError{}
	case r.used:
		return rt.AlreadyUsedError{What: "runtime"}
	}
	return nil
}

// SendRunEvent delivers an event to the callback, as if it came from the system.
func (r *FakeRuntime) SendRunEvent(event rt.RunEvent) error {
	return r.c.send(command(func() { r.c.callback(event) }))
}

// SendWindowEvent delivers an event of a window. A WindowEventCloseRequested, whose sender is not used,
// is a click on the close button.
func (r *FakeRuntime) SendWindowEvent(id rt.WindowID, event rt.WindowEvent) error {
	return r.c.send(command(func() {
		if _, ok := event.(rt.WindowEventCloseRequested); ok {
			r.c.closeRequested(id)
			return
		}
		r.c.windowEvent(id, event)
	}))
}

// SendWebviewEvent delivers an event of a webview.
func (r *FakeRuntime) SendWebviewEvent(view rt.DetachedWebview, event rt.WebviewEvent) error {
	d, ok := view.Dispatcher.(webviewDispatch)
	if !ok || d.c != r.c {
		return rt.InvalidArgumentError{What: "the webview belongs to another runtime"}
	}
	return r.c.send(command(func() { r.c.webviewEvent(d, event) }))
}

// Queued is the number of messages that wait for the main thread.
func (r *FakeRuntime) Queued() int {
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	return len(r.c.queue)
}

func (r *FakeRuntime) CreateProxy() rt.EventLoopProxy { return proxy{r.c} }
func (r *FakeRuntime) Handle() rt.RuntimeHandle       { return handle{r.c} }

func (r *FakeRuntime) CreateWindow(pending *rt.PendingWindow, after func(rt.RawWindow)) (rt.DetachedWindow, error) {
	if err := r.check(); err != nil {
		pending.Close()
		return rt.DetachedWindow{}, err
	}
	return r.c.createWindow(pending, after)
}

func (r *FakeRuntime) CreateWebview(id rt.WindowID, pending *rt.PendingWebview) (rt.DetachedWebview, error) {
	if err := r.check(); err != nil {
		pending.Close()
		return rt.DetachedWebview{}, err
	}
	return r.c.createWebview(id, pending, rt.WindowNotFoundError{})
}

func (r *FakeRuntime) RunIteration(callback func(rt.RunEvent)) error {
	if err := r.check(); err != nil {
		return err
	}
	if mobile(r.c.fake.goos()) {
		return rt.UnsupportedError{}
	}
	return r.Turn(callback)
}

// Turn is RunIteration, but works also when the fake behaves like a phone.
func (r *FakeRuntime) Turn(callback func(rt.RunEvent)) error {
	if err := r.check(); err != nil {
		return err
	}
	if callback == nil {
		return rt.InvalidArgumentError{What: "the callback is nil"}
	}
	r.c.start(callback)
	r.c.turn(false)
	r.c.exit = nil
	callback(rt.RunEventExit{})
	return nil
}

func (r *FakeRuntime) RunReturn(callback func(rt.RunEvent)) (int32, error) {
	if err := r.check(); err != nil {
		return 0, err
	}
	if callback == nil {
		return 0, rt.InvalidArgumentError{What: "the callback is nil"}
	}
	r.used = true
	r.c.start(callback)
	for r.c.exit == nil {
		r.c.turn(true)
	}
	callback(rt.RunEventExit{})
	r.c.end()
	return *r.c.exit, nil
}

func (r *FakeRuntime) Run(callback func(rt.RunEvent)) error {
	code, err := r.RunReturn(callback)
	if err != nil {
		return err
	}
	if r.c.fake.Exit == nil {
		os.Exit(int(code))
	}
	r.c.fake.Exit(code)
	return nil
}

func (r *FakeRuntime) Close() {
	if r.check() == nil {
		r.used = true
		r.c.end()
	}
}

// do runs a command of the runtime itself, which exists only on its thread.
func (r *FakeRuntime) do(f func(rt.RuntimeHandle)) {
	if r.check() == nil {
		f(r.Handle())
	}
}

func (r *FakeRuntime) PrimaryMonitor() (m *rt.Monitor) {
	r.do(func(h rt.RuntimeHandle) { m, _ = h.PrimaryMonitor() })
	return m
}

func (r *FakeRuntime) MonitorFromPoint(x, y float64) (m *rt.Monitor) {
	r.do(func(h rt.RuntimeHandle) { m, _ = h.MonitorFromPoint(x, y) })
	return m
}

func (r *FakeRuntime) AvailableMonitors() (m []rt.Monitor) {
	r.do(func(h rt.RuntimeHandle) { m, _ = h.AvailableMonitors() })
	return m
}

func (r *FakeRuntime) CursorPosition() (dpi.PhysicalPositionF64, error) {
	if err := r.check(); err != nil {
		return dpi.PhysicalPositionF64{}, err
	}
	return r.Handle().CursorPosition()
}

func (r *FakeRuntime) SetTheme(theme *tauriutils.Theme) {
	r.do(func(h rt.RuntimeHandle) { h.SetTheme(theme) })
}

func (r *FakeRuntime) SetActivationPolicy(policy rt.ActivationPolicy) {
	r.do(func(h rt.RuntimeHandle) { _ = h.SetActivationPolicy(policy) })
}

func (r *FakeRuntime) SetActivateIgnoringOtherApps(bool) {
	r.do(func(rt.RuntimeHandle) { r.c.fake.Log("app: set activate ignoring other apps") })
}

func (r *FakeRuntime) SetDockVisibility(visible bool) {
	r.do(func(h rt.RuntimeHandle) { _ = h.SetDockVisibility(visible) })
}

func (r *FakeRuntime) Show() { r.do(func(h rt.RuntimeHandle) { _ = h.Show() }) }
func (r *FakeRuntime) Hide() { r.do(func(h rt.RuntimeHandle) { _ = h.Hide() }) }

func (r *FakeRuntime) SetDeviceEventFilter(filter rt.DeviceEventFilter) {
	r.do(func(h rt.RuntimeHandle) { h.SetDeviceEventFilter(filter) })
}

type proxy struct{ c *core }

func (p proxy) SendEvent(event rt.UserEvent) error {
	if p.c.post(command(func() { p.c.callback(rt.RunEventUserEvent{Event: event}) })) != nil {
		return rt.EventLoopClosedError{}
	}
	return nil
}

type handle struct{ c *core }

func (h handle) CreateProxy() rt.EventLoopProxy { return proxy{h.c} }

func (h handle) RequestExit(code int32) error {
	return h.c.post(command(func() { h.c.requestExit(&code) }))
}

func (h handle) CreateWindow(pending *rt.PendingWindow, after func(rt.RawWindow)) (rt.DetachedWindow, error) {
	return h.c.createWindow(pending, after)
}

func (h handle) CreateWebview(id rt.WindowID, pending *rt.PendingWebview) (rt.DetachedWebview, error) {
	return h.c.createWebview(id, pending, rt.FailedToReceiveMessageError{})
}

func (h handle) RunOnMainThread(f func()) error {
	if f == nil {
		return rt.InvalidArgumentError{What: "the function is nil"}
	}
	return h.c.send(command(f))
}

func (h handle) ReleaseOnMainThread(release func()) error {
	if release == nil {
		return rt.InvalidArgumentError{What: "the function is nil"}
	}
	if thread() == h.c.main {
		release()
		return nil
	}
	return h.c.post(message{release, release})
}

func (h handle) log(line string) error {
	return h.RunOnMainThread(func() { h.c.fake.Log("app: " + line) })
}

func (h handle) SetActivationPolicy(rt.ActivationPolicy) error {
	return h.log("set activation policy")
}
func (h handle) SetDockVisibility(bool) error { return h.log("set dock visibility") }
func (h handle) Show() error                  { return h.log("show") }
func (h handle) Hide() error                  { return h.log("hide") }

func (h handle) SetDeviceEventFilter(rt.DeviceEventFilter) { _ = h.log("set device event filter") }

func (h handle) SetTheme(theme *tauriutils.Theme) {
	_ = h.RunOnMainThread(func() {
		for _, w := range h.c.windows {
			w.builder.state.Theme = clone(theme)
		}
	})
}

func (h handle) DisplayHandle() (any, error) {
	return ask(h.c, func() (any, error) { return "display", nil }, func() {})
}

func monitor() rt.Monitor {
	name, size := "fake", dpi.PhysicalSize{Width: 1920, Height: 1080}
	return rt.Monitor{Name: &name, Size: size, WorkArea: rt.PhysicalRect{Size: size}, ScaleFactor: 1}
}

func (h handle) PrimaryMonitor() (*rt.Monitor, error) { return h.MonitorFromPoint(0, 0) }

func (h handle) MonitorFromPoint(x, y float64) (*rt.Monitor, error) {
	return ask(h.c, func() (*rt.Monitor, error) {
		m := monitor()
		if x < 0 || y < 0 || x >= float64(m.Size.Width) || y >= float64(m.Size.Height) {
			return nil, nil
		}
		return &m, nil
	}, func() {})
}

func (h handle) AvailableMonitors() ([]rt.Monitor, error) {
	return ask(h.c, func() ([]rt.Monitor, error) { return []rt.Monitor{monitor()}, nil }, func() {})
}

func (h handle) CursorPosition() (dpi.PhysicalPositionF64, error) {
	return ask(h.c, func() (dpi.PhysicalPositionF64, error) { return dpi.PhysicalPositionF64{}, nil }, func() {})
}

func (h handle) FindClass(_, _ any, name string) (any, error) {
	if h.c.fake.goos() != "android" {
		return nil, rt.UnsupportedError{}
	}
	return name, nil
}

func (h handle) RunOnAndroidContext(f func(env, activity, webview any), dropped ...func()) {
	if f == nil || h.c.fake.goos() != "android" || h.c.send(message{
		run:  func() { f("env", "activity", nil) },
		drop: func() { drop(dropped) },
	}) != nil {
		drop(dropped)
	}
}

// drop tells that a closure never will run.
func drop(dropped []func()) {
	for _, f := range dropped {
		if f != nil {
			f()
		}
	}
}

func (h handle) apple() bool { return h.c.fake.goos() == "darwin" || h.c.fake.goos() == "ios" }

func (h handle) FetchDataStoreIdentifiers(cb func([][16]byte)) error {
	switch {
	case !h.apple():
		return rt.UnsupportedError{}
	case cb == nil:
		return rt.InvalidArgumentError{What: "the callback is nil"}
	}
	return h.RunOnMainThread(func() { cb(nil) })
}

func (h handle) RemoveDataStore(_ [16]byte, cb func(error)) error {
	switch {
	case !h.apple():
		return rt.UnsupportedError{}
	case cb == nil:
		return rt.InvalidArgumentError{What: "the callback is nil"}
	}
	return h.RunOnMainThread(func() { cb(nil) })
}

func (h handle) FetchProfileIdentifiers(_ []string, cb func([][16]byte)) error {
	if h.c.fake.goos() != "windows" {
		return h.FetchDataStoreIdentifiers(cb)
	}
	if cb == nil {
		return rt.InvalidArgumentError{What: "the callback is nil"}
	}
	return h.RunOnMainThread(func() { cb(nil) })
}

func (h handle) RemoveProfile(_ []string, id [16]byte, cb func(error)) error {
	if h.c.fake.goos() != "windows" {
		return h.RemoveDataStore(id, cb)
	}
	if cb == nil {
		return rt.InvalidArgumentError{What: "the callback is nil"}
	}
	return h.RunOnMainThread(func() { cb(nil) })
}
