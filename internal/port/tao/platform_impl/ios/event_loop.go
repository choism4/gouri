// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/ios/event_loop.rs.
package ios

import (
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	t "github.com/choism4/gouri/internal/port/tao"
	p "github.com/choism4/gouri/internal/port/tao/platform"
)

// Native supplies the typed UIKit boundary. Observers use fixed C callbacks,
// one per behavior. No callback holds a pointer to the Go loop.
type Native interface {
	IsMainThread() bool
	SharedApplication() ID
	Strings() NSStringRust
	RegisterDelegates()
	Version() NSOperatingSystemVersion
	Idiom() p.Idiom
	Retain(ID)
	Release(ID)
	RetainCount(ID) int
	Windows(scene ID) []ID
	Scenes() []ID
	IsWindowScene(ID) bool
	SceneID(ID) string
	Scene(ID) ID
	Active(ID) bool
	MultipleScenes() bool
	SceneManifest() bool
	Activate(requester, session ID, modern bool)
	DestroySession(ID)
	SetScene(ID, ID)
	NewView(ID, CGRect) ID
	GPU(ID) bool
	NewController() ID
	NewWindow(CGRect) ID
	SetView(ID, ID)
	SetRoot(ID, ID)
	SetScreen(ID, ID)
	Screen(ID) ID
	MakeKey(ID)
	SetHidden(ID, bool)
	Hidden(ID) bool
	Display(ID)
	SetScale(ID, float64)
	Scale(ID) float64
	ScreenScale(ID) float64
	SetProperty(ID, Property, uint)
	Bounds(ID) CGRect
	Frame(ID) CGRect
	SetFrame(ID, CGRect)
	SetBounds(ID, CGRect)
	Convert(ID, ID, CGRect, bool) CGRect
	Insets(ID) UIEdgeInsets
	StatusFrame() CGRect
	SetBadge(int32)
	MainScreen() ID
	Screens() []ID
	Mirrored(ID) ID
	NativeBounds(ID) CGRect
	NativeScale(ID) float64
	Modes(ID) []ID
	Preferred(ID) ID
	ModeSize(ID) CGSize
	FPS(ID) int
	SetMode(ID, ID)
	DisableOverscan(ID)
}

type Callbacks struct {
	Begin, MainEnd, End, Timer, Perform uintptr
	InvalidateObserver                  func(ID)
}

type EventLoop struct {
	closed    bool // main thread only
	ui        Native
	api       Frameworks
	callbacks Callbacks
	now       func() time.Time
	observers []ID
	timer     ID
	windows   map[ID]*Window
	state     appState
	target    t.EventLoopWindowTarget
	handler   t.EventHandler
	mailbox   struct {
		sync.Mutex
		pending []any
		closed  bool
		sources map[*Proxy]bool
	}
	// Host extension. Frames are screen coordinates. This unqueued callback may run inside a Tao handler.
	KeyboardFrame func(CGRect, CGRect)
}

func NewEventLoop(ui Native, api Frameworks, callbacks Callbacks) *EventLoop {
	l := &EventLoop{ui: ui, api: api, callbacks: callbacks, now: time.Now, windows: make(map[ID]*Window)}
	l.main()
	l.state.flow = t.ControlFlowPoll{}
	l.state.gpu = make(map[*Window]bool)
	l.target = t.NewEventLoopWindowTarget(l)
	l.mailbox.sources = make(map[*Proxy]bool)
	return l
}

func (l *EventLoop) main()          { AssertMainThread(l.ui.IsMainThread(), "UIKit requires the main thread") }
func (l *EventLoop) Idiom() p.Idiom { l.main(); return l.ui.Idiom() }

// GuardCallback contains panics at the C boundary. UIApplicationMain never
// returns to a Go caller that could catch a re-raised panic.
func GuardCallback(call func(), report func(any)) {
	defer func() {
		if failure := recover(); failure != nil {
			report(failure)
		}
	}()
	call()
}

func (l *EventLoop) Prepare() {
	l.main()
	if l.closed || len(l.observers) != 0 {
		panic("invalid iOS loop preparation")
	}
	prepared := false
	defer func() {
		if !prepared {
			l.Close()
		}
	}()
	l.ui.RegisterDelegates()
	a := l.api
	rl := a.CFRunLoopGetMain()
	for _, o := range []struct {
		mask  uint
		order int
		fn    ID
	}{
		{RunLoopEntry | RunLoopAfterWaiting, math.MinInt, l.callbacks.Begin},
		{RunLoopBeforeWaiting | RunLoopExit, 0, l.callbacks.MainEnd},
		{RunLoopBeforeWaiting | RunLoopExit, math.MaxInt, l.callbacks.End},
	} {
		id := a.CFRunLoopObserverCreate(0, o.mask, 1, o.order, o.fn, 0)
		if id == 0 {
			panic("CFRunLoopObserverCreate failed")
		}
		l.observers = append(l.observers, id)
		a.CFRunLoopAddObserver(rl, id, a.DefaultMode)
	}
	l.timer = a.CFRunLoopTimerCreate(0, math.MaxFloat64, 1e-7, 0, 0, l.callbacks.Timer, 0)
	if l.timer == 0 {
		panic("CFRunLoopTimerCreate failed")
	}
	a.CFRunLoopAddTimer(rl, l.timer, a.CommonModes)
	prepared = true
}

// Run uses I1's singleton guard and native handoff. All callbacks are
// installed before UIApplicationMain, which owns the main thread thereafter.
var process Bootstrap
var _ t.PlatformEventLoop = (*EventLoop)(nil)

type launchHost struct {
	*EventLoop
	handler t.EventHandler
}

func (h launchHost) IsMainThread() bool    { return h.ui.IsMainThread() }
func (h launchHost) SharedApplication() ID { return h.ui.SharedApplication() }
func (h launchHost) WillLaunch()           { h.EventLoop.WillLaunch(h.handler) }
func (l *EventLoop) Run(handler t.EventHandler) {
	l.main()
	process.Run(launchHost{l, handler}, l.ui.Strings(), l.api)
}

func (l *EventLoop) WillLaunch(handler t.EventHandler) {
	l.main()
	l.state.move(launching)
	l.handler = handler
}

func (l *EventLoop) WindowTarget() t.PlatformEventLoopWindowTarget { return l }
func (l *EventLoop) CursorPosition() (dpi.PhysicalPositionF64, t.ExternalError) {
	l.main()
	slog.Debug("tao: Window::cursor_position is ignored on iOS")
	return dpi.PhysicalPositionF64{}, nil
}

func (l *EventLoop) MonitorFromPoint(float64, float64) (t.PlatformMonitorHandle, bool) {
	l.main()
	slog.Warn("tao: Window::monitor_from_point is ignored on iOS")
	return nil, false
}

func (l *EventLoop) SetProgressBar(t.ProgressBarState)        {}
func (l *EventLoop) SetTheme(*t.Theme)                        {}
func (l *EventLoop) SetDeviceEventFilter(t.DeviceEventFilter) {}

type Proxy struct {
	loop   *EventLoop
	source ID
}

func (l *EventLoop) CreateProxy() t.PlatformEventLoopProxy {
	a := l.api
	p := &Proxy{loop: l}
	m := &l.mailbox
	m.Lock()
	defer m.Unlock()
	if m.closed {
		return p
	}
	rl := a.CFRunLoopGetMain()
	p.source = a.CFRunLoopSourceCreate(0, math.MaxInt-1, &CFRunLoopSourceContext{Perform: l.callbacks.Perform})
	if p.source == 0 {
		panic("CFRunLoopSourceCreate failed")
	}
	m.sources[p] = true
	a.CFRunLoopAddSource(rl, p.source, a.CommonModes)
	a.CFRunLoopWakeUp(rl)
	return p
}

func (p *Proxy) Clone() t.PlatformEventLoopProxy { return p.loop.CreateProxy() }
func (p *Proxy) SendEvent(value any) error {
	l := p.loop
	m := &l.mailbox
	m.Lock()
	defer m.Unlock()
	if m.closed || !m.sources[p] {
		return t.EventLoopClosed{Event: value}
	}
	m.pending = append(m.pending, value)
	l.api.CFRunLoopSourceSignal(p.source)
	l.api.CFRunLoopWakeUp(l.api.CFRunLoopGetMain())
	return nil
}

func (p *Proxy) Close() {
	l := p.loop
	m := &l.mailbox
	m.Lock()
	if !m.sources[p] {
		m.Unlock()
		return
	}
	delete(m.sources, p)
	m.Unlock()
	l.api.CFRunLoopSourceInvalidate(p.source)
	l.api.CFRelease(p.source)
}

func (l *EventLoop) drainUsers(flow *t.ControlFlow) {
	for {
		m := &l.mailbox
		m.Lock()
		if len(m.pending) == 0 {
			m.Unlock()
			return
		}
		v := m.pending[0]
		m.pending[0] = nil
		m.pending = m.pending[1:]
		m.Unlock()
		l.handler(t.EventUser{Event: v}, &l.target, flow)
	}
}

func (l *EventLoop) Close() {
	l.main()
	m := &l.mailbox
	m.Lock()
	if m.closed {
		m.Unlock()
		return
	}
	l.closed = true
	m.closed = true
	m.pending = nil
	var proxies []*Proxy
	for p := range m.sources {
		proxies = append(proxies, p)
	}
	m.Unlock()
	for _, p := range proxies {
		p.Close()
	}
	for _, id := range l.observers {
		l.callbacks.InvalidateObserver(id)
		l.api.CFRelease(id)
	}
	if l.timer != 0 {
		l.api.CFRunLoopTimerInvalidate(l.timer)
		l.api.CFRelease(l.timer)
	}
	s := &l.state
	for _, q := range [][]*Window{s.key, s.awaiting, s.unassigned} {
		for _, w := range q {
			l.ui.Release(w.id)
		}
	}
	s.key, s.awaiting, s.unassigned = nil, nil, nil
	for _, e := range s.queue {
		e.drop()
	}
	s.queue = nil
	clear(s.gpu)
	l.handler = nil
}
