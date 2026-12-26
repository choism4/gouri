// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Translated from tao 0.37.3, src/platform_impl/macos/event_loop.rs.
package macos

import (
	"log/slog"
	"os"
	"runtime/debug"
	"strconv"
	"sync"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type PlatformSpecificEventLoopAttributes struct{}

// EventLoop is confined to the main thread. Copies share the same handler.
// Only proxies may cross threads.
type EventLoop struct{ *loopState }
type EventLoopWindowTarget struct{ state *loopState }

type loopState struct {
	handler
	native                   loopSystem
	target                   *EventLoopWindowTarget
	root                     tao.EventLoopWindowTarget
	aux                      auxiliary
	running, closing, closed bool
	firstPanic               any
	mayTerminate             func() bool // see SetShouldTerminate
	queue                    *userQueue
	previous                 AppState
}

type loopSystem interface {
	install(*loopState) error
	run()
	stopAndPost()
	dispose()
	activate(ActivationPolicy, bool)
	wake()
	arm(float64)
	absoluteTime() float64
	newSource() uintptr
	signal(uintptr)
	releaseSource(uintptr)
	transform(bool)
	application(string)
	policy(ActivationPolicy)
	ownsDelegate() bool
	progress(tao.ProgressBarState)
}

var newLoopSystem func() loopSystem
var currentLoop *loopState

func (Backend) NewEventLoop(_ *tao.PlatformEventLoopAttributes) (tao.PlatformEventLoop, error) {
	if newLoopSystem == nil {
		return nil, ErrThreadGone
	}
	return newEventLoop(newLoopSystem())
}

func newEventLoop(n loopSystem) (*EventLoop, error) {
	if !isMainThread() {
		return nil, errNotMainThread
	}
	if currentLoop != nil {
		panic("macOS already has an event loop")
	}
	s := &loopState{native: n, previous: appState, queue: &userQueue{native: n}, aux: auxiliary{visible: true, ignore: true}}
	s.flow = tao.DefaultControlFlow()
	s.prev = s.flow
	s.target = &EventLoopWindowTarget{s}
	s.root = tao.NewEventLoopWindowTarget(s.target)
	if err := n.install(s); err != nil {
		n.dispose()
		return nil, err
	}
	currentLoop = s
	SetAppState(s)
	return &EventLoop{s}, nil
}

func (l *EventLoop) WindowTarget() tao.PlatformEventLoopWindowTarget { return l.target }

func (l *EventLoop) Run(f tao.EventHandler) { os.Exit(int(l.RunReturn(f))) }

func (l *EventLoop) RunReturn(f tao.EventHandler) (code int32) {
	s := l.loopState
	if !isMainThread() || s.closed || s.running || f == nil {
		panic("invalid macOS run_return")
	}
	s.running = true
	defer func() {
		s.callback = nil
		s.running = false
		if s.closing {
			s.dispose()
		}
	}()
	sys.AutoreleasePool(func() {
		s.callback = f
		s.resumePanic() // of a callback between two runs; nothing would stop this one
		s.native.run()
		s.resumePanic()
		code = s.exit()
	})
	return
}

// Close during delivery defers native disposal until AppKit has returned.
func (l *EventLoop) Close() {
	if l == nil || l.loopState == nil {
		return
	}
	if !isMainThread() {
		panic(errNotMainThread)
	}
	s := l.loopState
	if s.closed || s.closing {
		return
	}
	s.closing = true
	if s.running {
		s.native.stopAndPost()
		return
	}
	s.dispose()
}

func (s *loopState) dispose() {
	s.closed = true
	s.queue.close()
	currentLoop = nil
	SetAppState(s.previous)
	sys.AutoreleasePool(s.native.dispose)
	for _, e := range s.events {
		e.Close()
	}
	s.events = nil
	s.redraw = nil
}

// resumePanic goes on with the panic that a callback has left.
func (s *loopState) resumePanic() {
	if p := s.firstPanic; p != nil {
		s.firstPanic = nil
		s.callback = nil
		panic(p)
	}
}

// stopAppOnPanic is deferred directly at the foreign callback boundary. It logs each panic
// where it happens, as the panic hook of Rust does: the value alone does not tell the place,
// and AppKit may end the process before RunReturn goes on with it.
func (s *loopState) stopAppOnPanic() {
	p := recover()
	if p == nil {
		return
	}
	slog.Error("tao: panic in the event loop", "panic", p, "stack", string(debug.Stack()))
	if s.firstPanic == nil {
		s.firstPanic = p
		if s.running {
			// Even a second panic while stopping must stay on the Go side.
			defer recoverCallback("stop application after panic")
			s.native.stopAndPost()
		}
	}
}

type userQueue struct {
	sync.Mutex
	native  loopSystem
	items   []any
	closed  bool
	sources map[*proxySource]struct{}
}
type proxySource struct{ ref uintptr }
type Proxy struct {
	q      *userQueue
	source *proxySource
}

func (l *EventLoop) CreateProxy() tao.PlatformEventLoopProxy { return l.queue.proxy() }

func (p *Proxy) Clone() tao.PlatformEventLoopProxy { return p.q.proxy() }

func (q *userQueue) proxy() *Proxy {
	q.Lock()
	defer q.Unlock()
	p := &Proxy{q, &proxySource{}}
	if !q.closed {
		if q.sources == nil {
			q.sources = make(map[*proxySource]struct{})
		}
		p.source.ref = q.native.newSource()
		q.sources[p.source] = struct{}{}
		q.native.wake()
	}
	return p
}

func (p *Proxy) SendEvent(e any) error {
	q := p.q
	q.Lock()
	defer q.Unlock()
	if q.closed || p.source.ref == 0 {
		return tao.EventLoopClosed{Event: e}
	}
	q.items = append(q.items, e)
	q.native.signal(p.source.ref)
	q.native.wake()
	return nil
}

func (p *Proxy) Close() { q := p.q; q.Lock(); defer q.Unlock(); q.release(p.source) }

func (q *userQueue) release(p *proxySource) {
	if p.ref != 0 {
		q.native.releaseSource(p.ref)
		p.ref = 0
		delete(q.sources, p)
	}
}

func (q *userQueue) close() {
	q.Lock()
	defer q.Unlock()
	q.closed = true
	q.items = nil
	for p := range q.sources {
		q.release(p)
	}
}

func (q *userQueue) pop() (any, bool) {
	q.Lock()
	defer q.Unlock()
	if len(q.items) == 0 {
		return nil, false
	}
	e := q.items[0]
	q.items[0] = nil
	q.items = q.items[1:]
	return e, true
}

func (*EventLoopWindowTarget) AvailableMonitors() []tao.PlatformMonitorHandle {
	var out []tao.PlatformMonitorHandle
	for _, m := range availableMonitors() {
		out = append(out, m)
	}
	return out
}

func (*EventLoopWindowTarget) PrimaryMonitor() (tao.MonitorHandle, bool) {
	return tao.NewMonitorHandle(primaryMonitor()), true
}

func (*EventLoopWindowTarget) MonitorFromPoint(x, y float64) (tao.PlatformMonitorHandle, bool) {
	m, ok := monitorFromPoint(x, y)
	if !ok {
		return nil, false
	}
	return m, true
}

func (*EventLoopWindowTarget) CursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	return cursorPosition()
}

func (*EventLoopWindowTarget) SetDeviceEventFilter(tao.DeviceEventFilter) {}

func (*EventLoopWindowTarget) SetProgressBar(p tao.ProgressBarState) { SetProgressIndicator(p) }

func (*EventLoopWindowTarget) SetBadgeLabel(l *string) { setBadgeLabel(l) }

func (*EventLoopWindowTarget) SetBadgeCount(count *int64, _ *string) {
	if count == nil {
		setBadgeLabel(nil)
		return
	}
	v := strconv.FormatInt(*count, 10)
	setBadgeLabel(&v)
}

func (*EventLoopWindowTarget) SetTheme(t *tao.Theme) { setNSTheme(t) }

// NSScreen transfers one retained reference to the caller, like into_raw.
func (m MonitorHandle) NSScreen() (ID, bool) { v := m.nsScreen(); return v, v != 0 }

func (m MonitorHandle) NativeID() uint32 { return m.NativeIdentifier() }

// AppKit display handles have no fields in either raw-window-handle version.
type AppKitDisplayHandle struct{}

func (*EventLoopWindowTarget) RawDisplayHandleRWH05() AppKitDisplayHandle {
	return AppKitDisplayHandle{}
}

func (*EventLoopWindowTarget) RawDisplayHandleRWH06() (AppKitDisplayHandle, error) {
	return AppKitDisplayHandle{}, nil
}
