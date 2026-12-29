// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/lib.rs: the stores and the Context. The other parts of
// the file are in lib_convert.go (wrappers of values), lib_builder.go (WindowBuilderWrapper),
// lib_message.go, lib_window_dispatch.go, lib_webview_dispatch.go, lib_runtime.go (Wry, WryHandle,
// EventProxy, plugins), lib_handle.go (handle_user_message), lib_events.go (handle_event_loop) and
// lib_create.go (create_window, create_webview).
//
// Changed in form, not in behaviour:
//   - Context and its Arc fields are one struct behind a pointer: copying the pointer is Clone.
//   - RefCell and the mutexes that only the main thread locks are gone; see "RefCell" under "Locks and
//     reentrancy" in port/ARCHITECTURE.md.
//   - Arc<Window> and Rc<WebView> count their references in sharedWindow and webviewWrapper.
//
// Departures:
//   - After the loop has ended the runtime drops its windows and every call fails. Upstream they live as
//     long as any handle; see "The runtime contract" in port/ARCHITECTURE.md.
//
// Missing: everything of the feature tracing.

package tauriruntimewry

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

// WebContext is a web context of wry and who uses it.
type WebContext struct {
	Inner                *wry.WebContext
	ReferencedByWebviews map[string]struct{}
	// RegisteredCustomProtocols are kept on Linux, where a context registers a protocol only once.
	RegisteredCustomProtocols map[string]struct{}
}

// WebContextStore has the contexts by data directory. Only the main thread uses it.
type WebContextStore struct {
	contexts map[webContextKey]*WebContext
}

// webContextKey is an Option<PathBuf>. Rust compares paths by their components.
type webContextKey struct {
	some bool
	path string
}

func newWebContextKey(dataDirectory *string) webContextKey {
	if dataDirectory == nil {
		return webContextKey{}
	}
	return webContextKey{true, pathComponents(*dataDirectory)}
}

// pathComponents brings paths with the same components into one form: Path::components leaves out
// repeated separators, a separator at the end and "." except at the start. "x/.." stays.
func pathComponents(path string) string {
	volume := filepath.VolumeName(path)
	rest := filepath.ToSlash(path[len(volume):])
	var b strings.Builder
	b.WriteString(filepath.ToSlash(volume))
	if strings.HasPrefix(rest, "/") {
		b.WriteByte('/')
	}
	first := true
	for i, part := range strings.Split(rest, "/") {
		if part == "" || part == "." && (i > 0 || volume != "") {
			continue
		}
		if !first {
			b.WriteByte('/')
		}
		b.WriteString(part)
		first = false
	}
	return b.String()
}

// WindowEventHandler listens to a window.
type WindowEventHandler func(tauriruntime.WindowEvent)

// WebviewEventHandler listens to a webview.
type WebviewEventHandler func(tauriruntime.WebviewEvent)

// eventListeners is a HashMap of listeners. Only the main thread uses it.
type eventListeners[F any] map[uint32]F

// snapshot returns the listeners in no particular order, as the values of a HashMap. Upstream holds
// a lock while it calls them.
func (l eventListeners[F]) snapshot() []F {
	return slices.Collect(maps.Values(l))
}

// WindowIDStore finds the ID of a window of tao.
type WindowIDStore struct {
	mu  sync.Mutex
	ids map[tao.PlatformWindowId]tauriruntime.WindowID
}

// Insert sets the ID of a window. As upstream, it is never removed.
func (s *WindowIDStore) Insert(w tao.WindowId, id tauriruntime.WindowID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ids == nil {
		s.ids = map[tao.PlatformWindowId]tauriruntime.WindowID{}
	}
	s.ids[w.Inner()] = id
}

// Get returns the ID of a window.
func (s *WindowIDStore) Get(w tao.WindowId) (tauriruntime.WindowID, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.ids[w.Inner()]
	return id, ok
}

// windowIDCell is the Arc<Mutex<WindowId>> that the dispatchers of a webview share.
type windowIDCell struct {
	id atomic.Uint32
	// reparenting is held by a Reparent off the main thread, so that the next one knows the new window.
	// The main thread must not wait for it, as the other one waits for the main thread.
	reparenting sync.Mutex
}

func newWindowIDCell(id tauriruntime.WindowID) *windowIDCell {
	c := &windowIDCell{}
	c.set(id)
	return c
}

func (c *windowIDCell) get() tauriruntime.WindowID   { return tauriruntime.WindowID(c.id.Load()) }
func (c *windowIDCell) set(id tauriruntime.WindowID) { c.id.Store(uint32(id)) }

// Context is shared by the runtime and everything that it gives out.
type Context struct {
	WindowIDMap *WindowIDStore
	Proxy       MessageProxy

	system       System
	mainThreadID uint64
	mainThread   DispatcherMainThreadContext

	// Only the main thread uses these two: how many calls of the runtime are on its stack, and what is to
	// happen once there are none.
	calls int
	idle  func()

	pluginsMu sync.Mutex
	plugins   []Plugin

	nextWindowIDCounter       atomic.Uint32
	nextWebviewIDCounter      atomic.Uint32
	nextWindowEventIDCounter  atomic.Uint32
	nextWebviewEventIDCounter atomic.Uint32

	webviewRuntimeInstalled bool
	zeroExitStatus          bool
	monitorLayout           MonitorLayout
	devtools                bool // cfg(any(debug_assertions, feature = "devtools"))
	debugAssertions         bool
}

// DispatcherMainThreadContext is what only the main thread uses.
type DispatcherMainThreadContext struct {
	WindowTarget tao.EventLoopWindowTarget
	WebContext   *WebContextStore
	windows      *windowsStore
}

// String is the Debug implementation.
func (c *Context) String() string {
	return fmt.Sprintf("Context { main_thread_id: %d, .. }", c.mainThreadID)
}

func (c *Context) onMainThread() bool { return c.system.CurrentThread() == c.mainThreadID }

// RunThreaded gives f the main thread context on the main thread and nil elsewhere. f runs here.
func (c *Context) RunThreaded(f func(mainThread *DispatcherMainThreadContext)) {
	if c.onMainThread() {
		f(&c.mainThread)
	} else {
		f(nil)
	}
}

// sendUserMessage handles message at once on the main thread and queues it from elsewhere. If it
// returns an error, message has been dropped.
func (c *Context) sendUserMessage(message Message) error {
	if !c.onMainThread() {
		return c.Proxy.send(message)
	}
	if c.Proxy.queue.isClosed() {
		dropMessage(message)
		return tauriruntime.FailedToSendMessageError{}
	}
	c.handleUserMessage(c.mainThread.WindowTarget, message)
	return nil
}

func (c *Context) nextWindowID() tauriruntime.WindowID {
	return tauriruntime.WindowID(c.nextWindowIDCounter.Add(1) - 1)
}

func (c *Context) nextWebviewID() WebviewID { return c.nextWebviewIDCounter.Add(1) - 1 }

func (c *Context) nextWindowEventID() uint32 { return c.nextWindowEventIDCounter.Add(1) - 1 }

func (c *Context) nextWebviewEventID() uint32 { return c.nextWebviewEventIDCounter.Add(1) - 1 }

// createWindow takes pending and waits for the window.
func (c *Context) createWindow(pending *tauriruntime.PendingWindow, afterWindowCreation func(tauriruntime.RawWindow)) (tauriruntime.DetachedWindow, error) {
	pending, err := pending.Take()
	if err != nil {
		return tauriruntime.DetachedWindow{}, err
	}
	label := pending.Label
	windowID := c.nextWindowID()
	webviewID, detached := c.reserveWebview(windowID, pending)
	created, err := getter(c, func(tx Reply[error]) Message {
		return MessageCreateWindow{
			WindowID: windowID,
			handler: func(eventLoop tao.EventLoopWindowTarget) (*windowWrapper, error) {
				return createWindow(windowID, webviewID, eventLoop, c, pending, afterWindowCreation)
			},
			pending: pending,
			Reply:   tx,
		}
	})
	if err := cmp.Or(err, created); err != nil {
		return tauriruntime.DetachedWindow{}, err
	}
	return tauriruntime.DetachedWindow{
		ID:         windowID,
		Label:      label,
		Dispatcher: WryWindowDispatcher{windowID, c},
		Webview:    detached,
	}, nil
}

// reserveWebview gives the webview of a pending window an ID, 0 if it has none, and describes it. Its
// dispatcher has a window ID of its own, which is not the one that the handlers of the webview use.
func (c *Context) reserveWebview(windowID tauriruntime.WindowID, pending *tauriruntime.PendingWindow) (WebviewID, *tauriruntime.DetachedWindowWebview) {
	if pending.Webview == nil {
		return 0, nil
	}
	id := c.nextWebviewID()
	return id, &tauriruntime.DetachedWindowWebview{
		Webview: tauriruntime.DetachedWebview{
			Label:      pending.Label,
			Dispatcher: WryWebviewDispatcher{newWindowIDCell(windowID), id, c},
		},
		UseHTTPSScheme: pending.Webview.WebviewAttributes.UseHTTPSScheme,
	}
}

// createWebview takes pending and waits for the webview.
func (c *Context) createWebview(windowID tauriruntime.WindowID, pending *tauriruntime.PendingWebview) (tauriruntime.DetachedWebview, error) {
	pending, err := pending.Take()
	if err != nil {
		return tauriruntime.DetachedWebview{}, err
	}
	label := pending.Label
	webviewID := c.nextWebviewID()
	cell := newWindowIDCell(windowID)
	created, err := getter(c, func(tx Reply[error]) Message {
		return MessageCreateWebview{
			WindowID: windowID,
			handler: func(window *sharedWindow, options createWebviewOptions) (*webviewWrapper, error) {
				return createWebview(webviewKindWindowChild, window, cell, webviewID, c, pending, options.focusedWebview)
			},
			pending: pending,
			Reply:   tx,
		}
	})
	if err := cmp.Or(err, created); err != nil {
		return tauriruntime.DetachedWebview{}, err
	}
	return tauriruntime.DetachedWebview{Label: label, Dispatcher: WryWebviewDispatcher{cell, webviewID, c}}, nil
}

// close is the end of the loop: what is queued is dropped, and nothing can be sent any more.
func (c *Context) close() {
	for _, message := range c.Proxy.queue.close() {
		if m, ok := message.(MessageRelease); ok {
			m.Release()
		}
		dropMessage(message)
	}
}

func (c *Context) enter() { c.calls++ }

func (c *Context) leave() {
	c.calls--
	if idle := c.idle; c.calls == 0 && idle != nil {
		c.idle = nil
		idle()
	}
}

// whenIdle runs end once no call of the runtime is on the stack any more, which can be now.
func (c *Context) whenIdle(end func()) {
	if c.calls == 0 {
		end()
		return
	}
	c.idle = end
}

// releaseOnMainThread runs release on the main thread, there at once and whatever the loop does. It fails
// only elsewhere, once the loop has ended.
func (c *Context) releaseOnMainThread(release func()) error {
	if c.onMainThread() {
		release()
		return nil
	}
	return c.Proxy.send(MessageRelease{release})
}

// drop releases what the runtime owns, in the order in which upstream drops the event handler: the
// plugins, the windows by ID and the web contexts. A callback that runs meanwhile finds what is left.
func (c *Context) drop() {
	c.pluginsMu.Lock()
	c.plugins = nil
	c.pluginsMu.Unlock()
	for _, id := range c.mainThread.windows.ids() {
		c.mainThread.windows.remove(id).drop()
	}
	if c.system.OS() == OSLinux {
		for _, ctx := range c.mainThread.WebContext.contexts {
			if ctx.Inner != nil {
				if closer, ok := ctx.Inner.OS().(interface{ Close() error }); ok {
					_ = closer.Close()
				}
			}
		}
	}
	c.mainThread.WebContext.contexts = nil
}

// forget lets go of the same as drop, but leaves the windows and webviews open.
func (c *Context) forget() {
	c.pluginsMu.Lock()
	c.plugins = nil
	c.pluginsMu.Unlock()
	clear(c.mainThread.windows.windows)
	c.mainThread.WebContext.contexts = nil
}

// messageQueue knows which messages are on their way through the event loop. tao's queue is lost with
// the loop, but a message can hold native objects, or somebody may wait for its answer.
type messageQueue struct {
	mu     sync.Mutex
	closed bool
	queued map[*envelope]struct{}
	count  uint64
}

type envelope struct {
	message Message
	number  uint64 // in the order of sending
}

func (q *messageQueue) isClosed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.closed
}

func (q *messageQueue) add(message Message) *envelope {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return nil
	}
	q.count++
	e := &envelope{message, q.count}
	if q.queued == nil {
		q.queued = map[*envelope]struct{}{}
	}
	q.queued[e] = struct{}{}
	return e
}

// claim makes the caller responsible for the message, unless somebody else is already.
func (q *messageQueue) claim(e *envelope) (Message, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.queued[e]; !ok {
		return nil, false
	}
	delete(q.queued, e)
	return e.message, true
}

// close returns what is left, in the order of sending.
func (q *messageQueue) close() (left []Message) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	for _, e := range slices.SortedFunc(maps.Keys(q.queued), func(a, b *envelope) int { return cmp.Compare(a.number, b.number) }) {
		left = append(left, e.message)
	}
	q.queued = nil
	return left
}

// MessageProxy is TaoEventLoopProxy<Message<T>>. Every goroutine may use it.
type MessageProxy struct {
	proxy tao.EventLoopProxy
	queue *messageQueue
}

// SendEvent queues message, also on the main thread. If it returns an error, message has been dropped.
func (p MessageProxy) SendEvent(message Message) error { return p.send(message) }

func (p MessageProxy) send(message Message) error {
	e := p.queue.add(message)
	if e == nil {
		dropMessage(message)
		return tauriruntime.FailedToSendMessageError{}
	}
	if p.proxy.SendEvent(e) != nil {
		if message, ok := p.queue.claim(e); ok {
			dropMessage(message)
		}
		return tauriruntime.FailedToSendMessageError{}
	}
	return nil
}

// windowsStore has the windows by ID. Only the main thread uses it. Nothing may be kept from it over
// a call into the system or the application, except what is counted.
type windowsStore struct {
	windows map[tauriruntime.WindowID]*windowWrapper
}

func (s *windowsStore) get(id tauriruntime.WindowID) *windowWrapper { return s.windows[id] }

func (s *windowsStore) insert(id tauriruntime.WindowID, window *windowWrapper) {
	s.windows[id] = window
}

// remove takes a window out, nil if it is not there.
func (s *windowsStore) remove(id tauriruntime.WindowID) *windowWrapper {
	window := s.windows[id]
	delete(s.windows, id)
	return window
}

// ids are sorted, as the keys of a BTreeMap.
func (s *windowsStore) ids() []tauriruntime.WindowID { return slices.Sorted(maps.Keys(s.windows)) }

// sharedWindow is an Arc<Window>.
type sharedWindow struct {
	*tao.Window
	context      *Context
	multiwebview bool            // first webview also built as a child
	gtkRoom      *gtkWebviewRoom // owned, confined to the GTK thread
	refs         atomic.Int32
}

func newSharedWindow(window *tao.Window, context *Context) *sharedWindow {
	s := &sharedWindow{Window: window, context: context}
	s.refs.Store(1)
	return s
}

// clone adds a reference. It returns nil for a window that is gone, and for nil.
func (s *sharedWindow) clone() *sharedWindow {
	if s == nil {
		return nil
	}
	for {
		n := s.refs.Load()
		if n == 0 {
			return nil
		}
		if s.refs.CompareAndSwap(n, n+1) {
			return s
		}
	}
}

// drop gives a reference back. The last one closes the window, on the main thread.
func (s *sharedWindow) drop() {
	if s == nil || s.refs.Add(-1) != 0 {
		return
	}
	// Only a WeakWindow gets here from another thread, and only if the runtime has let go of the window.
	// If the loop has ended too, the window ends with the process, as closing it there is not safe.
	_ = s.context.releaseOnMainThread(func() {
		if s.gtkRoom != nil {
			s.gtkRoom.release()
		}
		_ = s.Window.Close()
	})
}

// WeakWindow is a Weak<Window>.
type WeakWindow struct{ window *sharedWindow }

// Upgrade returns the window, or nil if it is gone. release has to be called, once, when it is not
// needed any more; until then the window stays open. Its methods are for the main thread.
func (w WeakWindow) Upgrade() (window *tao.Window, release func()) {
	s := w.window.clone()
	if s == nil {
		return nil, func() {}
	}
	return s.Window, sync.OnceFunc(s.drop)
}

// webviewWrapper is a webview of a window. Only the main thread uses it.
type webviewWrapper struct {
	*wry.WebView
	label                 string
	id                    WebviewID
	refs                  int
	moving                bool // a Reparent of it is under way
	contextStore          *WebContextStore
	webviewEventListeners eventListeners[WebviewEventHandler]
	contextKey            webContextKey
	bounds                *webviewBounds // nil if the webview does not resize with the window
	system                System
}

func (w *webviewWrapper) clone() *webviewWrapper {
	w.refs++
	return w
}

// drop gives a reference back. The last one closes the webview, after its context.
func (w *webviewWrapper) drop() {
	w.refs--
	if w.refs != 0 {
		return
	}
	if webContext := w.contextStore.contexts[w.contextKey]; webContext != nil {
		delete(webContext.ReferencedByWebviews, w.label)
		// On Linux the context stays: the webview process may still use it, and the protocols are
		// registered on it.
		if w.system.OS() != OSLinux && len(webContext.ReferencedByWebviews) == 0 {
			delete(w.contextStore.contexts, w.contextKey)
		}
	}
	_ = w.WebView.Close()
}

// focusState is FocusState (Windows). The runtime computes the focus of a window with several webviews
// out of that of the webviews.
type focusState struct {
	kind  focusKind
	label string // the webview with the focus, or the last one that had it, "" with hasLabel false
	has   bool
}

type focusKind int

const (
	focusBlured focusKind = iota // the default, with no last webview
	focusWindowFocused
	focusWebviewFocused
)

// focusCell is an Arc<Mutex<FocusState>>. The focus events of a webview come on the main thread.
type focusCell struct{ state focusState }

// windowWrapper is a window with what belongs to it. Only the main thread uses it.
type windowWrapper struct {
	label                string
	inner                *sharedWindow // nil once the window is to be closed
	hasChildren          bool
	webviews             []*webviewWrapper
	windowEventListeners eventListeners[WindowEventHandler]
	backgroundColor      *RGBA          // Windows
	isWindowTransparent  bool           // Windows
	surface              *windowSurface // Windows
	focusedWebview       *focusCell     // Windows
}

// windowSurface is a surface with the references to the window that it has upstream.
type windowSurface struct {
	surface Surface
	window  *sharedWindow
}

func (s *windowSurface) drop() {
	if s != nil {
		s.surface.Close()
		s.window.drop()
	}
}

// Label is the label of the window.
func (w *windowWrapper) Label() string { return w.label }

// String is the Debug implementation.
func (w *windowWrapper) String() string {
	return fmt.Sprintf("WindowWrapper { label: %q, inner: %v }", w.label, w.inner)
}

// webview finds a webview by ID, nil if it is not there.
func (w *windowWrapper) webview(id WebviewID) *webviewWrapper {
	if i := w.indexOf(id); i >= 0 {
		return w.webviews[i]
	}
	return nil
}

func (w *windowWrapper) indexOf(id WebviewID) int {
	return slices.IndexFunc(w.webviews, func(v *webviewWrapper) bool { return v.id == id })
}

// takeWebview takes a webview out, nil if it is not there.
func (w *windowWrapper) takeWebview(id WebviewID) *webviewWrapper {
	i := w.indexOf(id)
	if i < 0 {
		return nil
	}
	webview := w.webviews[i]
	w.webviews = slices.Delete(w.webviews, i, i+1)
	return webview
}

// cloneWebviews adds a reference to each webview.
func (w *windowWrapper) cloneWebviews() []*webviewWrapper {
	webviews := slices.Clone(w.webviews)
	for _, webview := range webviews {
		webview.clone()
	}
	return webviews
}

func dropWebviews(webviews []*webviewWrapper) {
	for _, webview := range webviews {
		webview.drop()
	}
}

// abandon releases a window that does not get into the store, in the order in which upstream drops the
// locals of the function that makes it.
func (w *windowWrapper) abandon() {
	inner, webviews, surface := w.inner, w.webviews, w.surface
	w.inner, w.webviews, w.surface = nil, nil, nil
	surface.drop()
	dropWebviews(webviews)
	inner.drop()
}

// drop releases the fields in the order of their declaration. w must be out of the store.
func (w *windowWrapper) drop() {
	if w == nil {
		return
	}
	inner, webviews, surface := w.inner, w.webviews, w.surface
	w.inner, w.webviews, w.surface = nil, nil, nil
	inner.drop()
	dropWebviews(webviews)
	surface.drop()
}
