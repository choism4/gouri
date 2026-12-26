// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/event_loop.rs.
package linux

import (
	"errors"
	"math"
	"os"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type PlatformSpecificEventLoopAttributes struct {
	AnyThread bool
	AppID     *string
}

type Backend struct{}
type EventLoopWindowTarget struct{ *EventLoop }
type EventLoopProxy struct{ loop *EventLoop }
type EventLoop struct {
	g                                 *gtkAPI
	owner                             int
	context, app, display, activation uintptr
	target                            EventLoopWindowTarget
	wayland, x11                      bool
	windows                           map[WindowId]*Window
	parents                           map[*TransientParent]struct{}
	taskbar                           *TaskbarIndicator
	now                               func() tao.Instant
	running, closePending             bool
	devicesStopped                    atomic.Bool
	mu                                sync.Mutex
	closed                            bool
	events                            []tao.Event
	draws                             []WindowId
	requests                          []func()
	source                            uint32
}

var _ tao.PlatformEventLoopBackend = Backend{}

func (Backend) NewEventLoop(a *tao.PlatformEventLoopAttributes) (tao.PlatformEventLoop, error) {
	var attrs PlatformSpecificEventLoopAttributes
	if a != nil && *a != nil {
		attrs = (*a).(PlatformSpecificEventLoopAttributes)
	}
	g, err := loadGTK()
	if err != nil {
		return nil, err
	}
	api := *g
	if api.sources != nil {
		api.sources(&api)
	}
	loop, err := newLoop(&api, attrs)
	if err != nil {
		if api.stop != nil {
			api.stop()
		}
		return nil, err
	}
	return loop, nil
}

func assertMainThread(g *gtkAPI) error {
	if !isMainThread(g) {
		return errors.New("GTK event loop requires the main thread unless AnyThread is set")
	}
	return nil
}

func isMainThread(g *gtkAPI) bool { return g.thread() == os.Getpid() }
func newLoop(g *gtkAPI, a PlatformSpecificEventLoopAttributes) (*EventLoop, error) {
	runtime.LockOSThread()
	success := false
	defer func() {
		if !success {
			runtime.UnlockOSThread()
		}
	}()
	if !a.AnyThread {
		if err := assertMainThread(g); err != nil {
			return nil, err
		}
	}
	l := &EventLoop{g: g, context: g.GMainContextDefault(), owner: g.thread(), windows: make(map[WindowId]*Window), now: tao.InstantNow}
	l.target.EventLoop = l
	// gtk::init retains the default context, including between runs. A
	// thread-default push takes its own recursive hold. Keep the first
	// acquisition until owner teardown, even after the push is popped.
	if g.GMainContextAcquire(l.context) == 0 {
		return nil, errors.New("GTK default context already owned")
	}
	defer func() {
		if !success {
			g.GMainContextRelease(l.context)
		}
	}()
	g.GMainContextPushThreadDefault(l.context)
	defer l.leave()
	if err := l.newGTK(a.AppID); err != nil {
		if l.app != 0 {
			g.GObjectUnref(l.app)
		}
		return nil, err
	}
	success = true
	return l, nil
}

func (l *EventLoop) enter() bool {
	if l.g.GMainContextAcquire(l.context) == 0 {
		return false
	}
	l.g.GMainContextPushThreadDefault(l.context)
	l.g.GMainContextRelease(l.context)
	return true
}

func (l *EventLoop) leave() { l.g.GMainContextPopThreadDefault(l.context) }
func (l *EventLoop) newGTK(id *string) error {
	g := l.g
	if g.GtkInitCheck(0, 0) == 0 {
		return errors.New("GtkInitCheck failed")
	}
	var name *byte
	if id != nil {
		b := append([]byte(*id), 0)
		name = &b[0]
	}
	l.app = g.GtkApplicationNew(name, 0)
	if l.app == 0 {
		return errors.New("cannot create GtkApplication")
	}
	var failure uintptr
	if g.GApplicationRegister(l.app, 0, &failure) == 0 {
		if failure != 0 {
			g.GErrorFree(failure)
		}
		return errors.New("cannot register GtkApplication")
	}
	l.display = g.monitors.GdkDisplayGetDefault()
	if l.display == 0 {
		return errors.New("no GdkDisplay")
	}
	l.activation = g.connect(l.app, "activate", func(signalPtr) bool { l.enqueue(tao.EventNewEvents{Cause: tao.StartCauseInit{}}); return false })
	if l.activation == 0 {
		return errors.New("could not connect GtkApplication activation")
	}
	l.wayland = g.GTypeCheckInstanceIsA(l.display, g.GTypeFromName("GdkWaylandDisplay")) != 0
	l.x11 = g.GTypeCheckInstanceIsA(l.display, g.GTypeFromName("GdkX11Display")) != 0
	if l.x11 && g.deviceFactory != nil {
		g.devices = g.deviceFactory()
	}
	if l.x11 && g.devices != nil {
		_, _ = SpawnDeviceThread(g.devices, func(e tao.DeviceEvent) bool {
			if l.devicesStopped.Load() {
				return false
			}
			return l.post(func() { l.enqueue(tao.EventDevice{DeviceId: deviceID, Event: e}) })
		})
	}
	l.taskbar = NewTaskbarIndicator(g.unity)
	if g.portal != nil {
		_, _ = ReceiveThemeChanged(g.portal, func(fn func()) { l.post(fn) }, func(t tao.Theme) bool { l.applyTheme(&t); return true })
	}
	return nil
}

func (l *EventLoop) onThread() bool { return l.owner == l.g.thread() }
func (l *EventLoop) enqueue(e tao.Event) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false
	}
	l.events = append(l.events, e)
	return true
}

// GLib's default-priority request channel drains until empty. Never hold
// the queue lock while calling GTK, which can synchronously emit signals.
func (l *EventLoop) post(fn func()) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false
	}
	l.requests = append(l.requests, fn)
	if l.source == 0 {
		l.source = l.g.idle(0, l.dispatch)
	}
	return true
}

func (l *EventLoop) dispatch() bool {
	// GLib drops a panicking idle source at the callback boundary. Re-arm
	// pending work before letting the boundary report the panic.
	defer func() {
		if failure := recover(); failure != nil {
			l.mu.Lock()
			l.source = 0
			if !l.closed && len(l.requests) > 0 {
				l.source = l.g.idle(0, l.dispatch)
			}
			l.mu.Unlock()
			panic(failure)
		}
	}()
	for {
		l.mu.Lock()
		if len(l.requests) == 0 {
			l.source = 0
			l.mu.Unlock()
			return false
		}
		fn := l.requests[0]
		l.requests[0] = nil
		l.requests = l.requests[1:]
		l.mu.Unlock()
		fn()
	}
}

func (l *EventLoop) WindowTarget() tao.PlatformEventLoopWindowTarget { return &l.target }
func (l *EventLoop) CreateProxy() tao.PlatformEventLoopProxy         { return EventLoopProxy{l} }
func (p EventLoopProxy) Clone() tao.PlatformEventLoopProxy           { return p }
func (p EventLoopProxy) SendEvent(e any) error {
	if !p.loop.enqueue(tao.EventUser{Event: e}) {
		return tao.EventLoopClosed{Event: e}
	}
	p.loop.g.GMainContextWakeup(p.loop.context)
	return nil
}

func (l *EventLoop) Run(f tao.EventHandler) { os.Exit(int(l.RunReturn(f))) }
func (l *EventLoop) RunReturn(f tao.EventHandler) int32 {
	if !l.onThread() || l.running || l.app == 0 || !l.enter() {
		return 1
	}
	l.running = true
	defer func() {
		l.leave()
		l.running = false
		if l.closePending {
			l.Close()
		}
	}()
	target := tao.NewEventLoopWindowTarget(&l.target)
	flow := tao.DefaultControlFlow()
	call := func(e tao.Event) { f(e, &target, &flow) }
	l.g.GApplicationActivate(l.app)
	if l.g.GApplicationGetIsRemote(l.app) != 0 {
		return 0
	}
	defer l.devicesStopped.Store(true)
	const (
		start = iota
		events
		draws
	)
	phase := start
	for {
		if exit, ok := flow.(tao.ControlFlowExitWithCode); ok {
			call(tao.EventLoopDestroyed{})
			return exit.Code
		}
		block := false
		switch phase {
		case start:
			var cause tao.StartCause
			switch mode := flow.(type) {
			case tao.ControlFlowWait:
				if l.pending() {
					cause = tao.StartCauseWaitCancelled{Start: l.now()}
				}
			case tao.ControlFlowWaitUntil:
				// Upstream rechecks the deadline on GTK wakes, without a timer source.
				now := l.now()
				if now.Compare(mode.Instant) >= 0 {
					cause = tao.StartCauseResumeTimeReached{Start: now, RequestedResume: mode.Instant}
				} else if l.pending() {
					cause = tao.StartCauseWaitCancelled{Start: now, RequestedResume: &mode.Instant}
				}
			default:
				cause = tao.StartCausePoll{}
			}
			if cause == nil {
				block = true
			} else {
				call(tao.EventNewEvents{Cause: cause})
				phase = events
			}
		case events:
			l.mu.Lock()
			var e tao.Event
			if len(l.events) > 0 {
				e = l.events[0]
				l.events[0] = nil
				l.events = l.events[1:]
			}
			l.mu.Unlock()
			switch e.(type) {
			case nil:
				call(tao.EventMainEventsCleared{})
				phase = draws
			case tao.EventLoopDestroyed:
				flow = tao.ControlFlowExitWithCode{Code: 1}
			default:
				call(e)
			}
		case draws:
			l.mu.Lock()
			redraw := len(l.draws) > 0
			var id WindowId
			if redraw {
				id = l.draws[0]
				l.draws = l.draws[1:]
			}
			l.mu.Unlock()
			if redraw {
				call(tao.EventRedrawRequested{WindowId: tao.NewWindowId(id)})
			}
			call(tao.EventRedrawEventsCleared{})
			phase = start
		}
		l.g.GtkMainIterationDo(flag(block))
	}
}

func (l *EventLoop) pending() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	// GTK can keep drawing without any other event to end the wait.
	return len(l.events) > 0 || len(l.draws) > 0
}

func (l *EventLoop) Close() {
	if !l.onThread() || l.app == 0 {
		return
	}
	if l.running {
		l.closePending = true
		l.enqueue(tao.EventLoopDestroyed{})
		return
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.closed = true
	source := l.source
	l.requests = nil
	l.events = nil
	l.draws = nil
	l.mu.Unlock()
	if source != 0 {
		l.g.GSourceRemove(source)
	}
	for p := range l.parents {
		p.Close()
	}
	for _, w := range l.windows {
		w.Close()
	}
	l.taskbar.Close()
	if l.g.stop != nil {
		l.g.stop()
	}
	l.g.GSignalHandlerDisconnect(l.app, l.activation)
	l.g.GObjectUnref(l.app)
	l.app = 0
	l.g.GMainContextRelease(l.context)
	runtime.UnlockOSThread()
}

func (t *EventLoopWindowTarget) IsWayland() bool { return t.wayland }
func (t *EventLoopWindowTarget) IsX11() bool     { return t.x11 }
func (t *EventLoopWindowTarget) GTKApp() uintptr {
	if t.onThread() {
		return t.app
	}
	return 0
}

func (t *EventLoopWindowTarget) SetDeviceEventFilter(tao.DeviceEventFilter) {}
func (t *EventLoopWindowTarget) AvailableMonitors() (out []tao.PlatformMonitorHandle) {
	if t.onThread() {
		for _, m := range AvailableMonitors(t.g.monitors, t.display) {
			out = append(out, m)
		}
	}
	return
}

func (t *EventLoopWindowTarget) PrimaryMonitor() (tao.MonitorHandle, bool) {
	if t.onThread() {
		if m := PrimaryMonitor(t.g.monitors, t.display); m != nil {
			return tao.NewMonitorHandle(m), true
		}
	}
	return tao.MonitorHandle{}, false
}

func (t *EventLoopWindowTarget) MonitorFromPoint(x, y float64) (tao.PlatformMonitorHandle, bool) {
	if t.onThread() {
		if m := FromPoint(t.g.monitors, t.display, x, y); m != nil {
			return m, true
		}
	}
	return nil, false
}

func (t *EventLoopWindowTarget) CursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	if !t.onThread() {
		return dpi.PhysicalPositionF64{}, tao.ExternalErrorNotSupported{Err: tao.NewNotSupportedError()}
	}
	p, e := CursorPosition(t.wayland, t.g)
	if e != nil {
		return p, tao.ExternalErrorOs{Err: tao.NewOsErrorFromCaller(e)}
	}
	return p, nil
}

func copyValue[T any](v *T) *T {
	if v == nil {
		return nil
	}
	x := *v
	return &x
}

func (t *EventLoopWindowTarget) SetProgressBar(p tao.ProgressBarState) {
	p.State = copyValue(p.State)
	p.Progress = copyValue(p.Progress)
	p.DesktopFilename = copyValue(p.DesktopFilename)
	t.post(func() { t.taskbar.Update(p) })
}

func (t *EventLoopWindowTarget) SetBadgeCount(n *int64, name *string) {
	n = copyValue(n)
	name = copyValue(name)
	t.post(func() { t.taskbar.UpdateCount(n, name) })
}

func (t *EventLoopWindowTarget) SetTheme(theme *tao.Theme) {
	theme = copyValue(theme)
	t.post(func() { t.applyTheme(theme) })
}

func (l *EventLoop) resolveTheme(theme *tao.Theme) *tao.Theme {
	if theme == nil && l.g.portal != nil {
		if t, err := PortalTheme(l.g.portal); err == nil {
			return &t
		}
	}
	return theme
}

func (l *EventLoop) preferDark(theme tao.Theme) bool {
	s := l.g.GtkSettingsGetDefault()
	if s == 0 {
		return false
	}
	l.g.GObjectSet(s, "gtk-application-prefer-dark-theme", flag(theme == tao.ThemeDark), 0)
	return true
}

func (l *EventLoop) applyTheme(theme *tao.Theme) {
	value := tao.DefaultTheme()
	if x := l.resolveTheme(theme); x != nil {
		value = *x
	}
	if l.preferDark(value) {
		for _, id := range l.g.windows(l.app) {
			l.enqueue(tao.EventWindow{WindowId: tao.NewWindowId(id), Event: tao.WindowEventThemeChanged{Theme: value}})
		}
	}
}

// signalEvent contains only copied scalar data. Native event pointers are
// borrowed for the signal emission, including IM filtering.
type signalEvent struct {
	rect                              GdkRectangle
	state, changed, time, button, key uint32
	hardware                          uint16
	device                            uintptr
	touchBegin, rootOK, smooth        bool
	x, y                              float64
}

func (e signalEvent) HardwareKeycode() uint16 { return e.hardware }
func (e signalEvent) Keyval() RawKey          { return e.key }
func (w *Window) emit(e tao.WindowEvent) {
	w.enqueue(tao.EventWindow{WindowId: tao.NewWindowId(w.id), Event: e})
}

func (w *Window) on(name string, f func(signalEvent)) {
	w.signal(w.handle(), name, func(ptr signalPtr) bool { f(w.g.decode(name, ptr)); return false })
}

func (w *Window) wireUpEvents(transparent, fullscreen, cursorMoved bool) {
	g := w.g
	const masks = 1<<2 | 1<<5 | 1<<8 | 1<<22 | 1<<15 | 1<<14 | 1<<21
	g.GtkWidgetAddEvents(w.handle(), masks)
	w.on("window-state-event", func(e signalEvent) {
		if e.changed&16 != 0 {
			fullscreen = e.state&16 != 0
		}
	})
	w.on("motion-notify-event", func(e signalEvent) {
		if !w.undecoratedResizable(false) {
			return
		}
		if h := g.GtkWidgetGetWindow(w.handle()); h != 0 {
			edge, hit := w.gdkEdge(h, e)
			name := "default"
			if hit && !fullscreen {
				name = edgeCursor(edge)
			}
			w.setCursor(name)
		}
	})
	w.on("button-press-event", func(e signalEvent) {
		if !w.undecoratedResizable(w.wayland) || e.button != 1 {
			return
		}
		var r GdkRectangle
		g.GtkWindowGetPosition(w.handle(), &r.X, &r.Y)
		g.GtkWindowGetSize(w.handle(), &r.Width, &r.Height)
		if d, ok := hitEdge(r, e, g.GtkWidgetGetScaleFactor(w.handle())); ok {
			g.GtkWindowBeginResizeDrag(w.handle(), gtkEdge(d), 1, rootPixel(e.x), rootPixel(e.y), e.time)
		}
	})
	w.on("touch-event", func(e signalEvent) {
		if !e.touchBegin || !w.undecoratedResizable(false) {
			return
		}
		if h := g.GtkWidgetGetWindow(w.handle()); h != 0 && e.rootOK && e.device != 0 {
			if d, ok := w.gdkEdge(h, e); ok {
				g.GdkWindowBeginResizeDragForDevice(h, gtkEdge(d), e.device, 0, rootPixel(e.x), rootPixel(e.y), e.time)
			}
		}
	})
	w.signal(w.handle(), "delete-event", func(signalPtr) bool { w.emit(tao.WindowEventCloseRequested{}); return true })
	w.on("configure-event", func(e signalEvent) {
		scale := float64(g.GtkWidgetGetScaleFactor(w.handle()))
		w.emit(tao.WindowEventMoved{Position: physicalPosition(w.root(e.rect), scale)})
		w.emit(tao.WindowEventResized{Size: physicalSize(e.rect, scale)})
	})
	w.on("focus-in-event", func(signalEvent) { w.emit(tao.WindowEventFocused{Focused: true}) })
	w.on("focus-out-event", func(signalEvent) { w.emit(tao.WindowEventFocused{}) })
	// The early destroy guard now also delivers the upstream Destroyed event.
	w.wired = true
	w.on("enter-notify-event", func(signalEvent) { w.emit(tao.WindowEventCursorEntered{DeviceId: deviceID}) })
	var lastMotion uint32
	w.on("motion-notify-event", func(e signalEvent) {
		last := lastMotion
		lastMotion = e.time
		if cursorMoved && last != e.time && e.device != 0 {
			scale := float64(g.GtkWidgetGetScaleFactor(w.handle()))
			var x, y int32
			g.GdkDeviceGetWindowAtPosition(e.device, &x, &y)
			w.emit(tao.WindowEventCursorMoved{DeviceId: deviceID, Position: dpi.PhysicalPositionF64{X: float64(x) * scale, Y: float64(y) * scale}})
		}
	})
	w.on("leave-notify-event", func(signalEvent) { w.emit(tao.WindowEventCursorLeft{DeviceId: deviceID}) })
	w.button("button-press-event", tao.ElementStatePressed)
	w.button("button-release-event", tao.ElementStateReleased)
	w.on("scroll-event", func(e signalEvent) {
		phase := tao.TouchPhaseEnded
		if e.smooth {
			phase = tao.TouchPhaseMoved
		}
		w.emit(tao.WindowEventMouseWheel{DeviceId: deviceID, Delta: tao.MouseScrollDeltaLineDelta{X: -float32(e.x), Y: -float32(e.y)}, Phase: phase})
	})
	w.ime = g.GtkImContextSimpleNew()
	if w.ime != 0 {
		g.GtkImContextSetClientWindow(w.ime, g.GtkWidgetGetWindow(w.handle()))
		w.handle()
		g.GtkImContextFocusIn(w.ime)
		w.signal(w.ime, "commit", func(s signalPtr) bool { w.emit(tao.WindowEventReceivedImeText{Text: g.text(s)}); return false })
	}
	w.signal(w.handle(), "key-press-event", func(ptr signalPtr) bool {
		w.keyboard(g.decode("key-press-event", ptr), tao.ElementStatePressed)
		if w.ime != 0 && !w.dead.Load() {
			g.GtkImContextFilterKeypress(w.ime, uintptr(ptr))
		}
		return false
	})
	w.on("key-release-event", func(e signalEvent) { w.keyboard(e, tao.ElementStateReleased) })
	w.on("window-state-event", func(e signalEvent) {
		if e.changed&6 != 0 {
			scale := float64(g.GtkWidgetGetScaleFactor(w.handle()))
			var r GdkRectangle
			g.GtkWindowGetPosition(w.handle(), &r.X, &r.Y)
			w.emit(tao.WindowEventMoved{Position: physicalPosition(r, scale)})
			g.GtkWindowGetSize(w.handle(), &r.Width, &r.Height)
			w.emit(tao.WindowEventResized{Size: physicalSize(r, scale)})
		}
	})
	w.signal(w.handle(), "draw", func(cr signalPtr) bool {
		w.RequestRedraw()
		if transparent {
			w.paint(uintptr(cr))
		}
		return false
	})
}

func (w *Window) undecoratedResizable(allowDecorated bool) bool {
	g := w.g
	return (allowDecorated || g.GtkWindowGetDecorated(w.handle()) == 0) && g.GtkWindowGetResizable(w.handle()) != 0 && g.GtkWindowIsMaximized(w.handle()) == 0
}

// Event root coordinates use Rust as i32, not dpi rounding.
func rootPixel(v float64) int32 { return dpi.PixelI32(math.Trunc(v)) }
func hitEdge(r GdkRectangle, e signalEvent, scale int32) (tao.ResizeDirection, bool) {
	return tao.HitTest(r.X, r.Y, r.X+r.Width, r.Y+r.Height, rootPixel(e.x), rootPixel(e.y), scale*5, scale*5)
}

func (w *Window) gdkEdge(h uintptr, e signalEvent) (tao.ResizeDirection, bool) {
	g := w.g
	var r GdkRectangle
	g.GdkWindowGetPosition(h, &r.X, &r.Y)
	r.Width = g.GdkWindowGetWidth(h)
	r.Height = g.GdkWindowGetHeight(h)
	return hitEdge(r, e, g.GdkWindowGetScaleFactor(h))
}

func (w *Window) button(signal string, state tao.ElementState) {
	var last uint32
	w.on(signal, func(e signalEvent) {
		if last == e.time {
			return
		}
		last = e.time
		var b tao.MouseButton
		switch e.button {
		case 1:
			b = tao.MouseButtonLeft{}
		case 2:
			b = tao.MouseButtonMiddle{}
		case 3:
			b = tao.MouseButtonRight{}
		default:
			b = tao.MouseButtonOther{Button: uint16(e.button)}
		}
		w.emit(tao.WindowEventMouseInput{DeviceId: deviceID, State: state, Button: b})
	})
}

func (w *Window) keyboard(e signalEvent, state tao.ElementState) {
	if mods := GetModifiers(e); mods != 0 {
		if state == tao.ElementStateReleased {
			mods = 0
		}
		w.emit(tao.WindowEventModifiersChanged{Modifiers: mods})
		return
	}
	if key, ok := MakeKeyEvent(e, false, nil, state); ok {
		w.emit(tao.WindowEventKeyboardInput{DeviceId: deviceID, Event: key})
	}
}

func (w *Window) paint(cr uintptr) {
	g := w.g
	var color tao.RGBA
	if w.background != nil {
		color = *w.background
	}
	child := g.GtkBinGetChild(w.handle())
	if child == 0 {
		child = w.handle()
	}
	var r GdkRectangle
	g.GtkWidgetGetAllocation(child, &r)
	g.CairoRectangle(cr, float64(r.X), float64(r.Y), float64(r.Width), float64(r.Height))
	// The pinned source divides only alpha by 255.
	g.CairoSetSourceRgba(cr, float64(color.R), float64(color.G), float64(color.B), float64(color.A)/255)
	g.CairoSetOperator(cr, 1)
	g.CairoFill(cr)
	g.CairoSetOperator(cr, 2)
}

func cursorName(c tao.CursorIcon) string {
	return [...]string{"default", "crosshair", "pointer", "arrow", "move", "text", "wait", "help", "progress", "not-allowed", "context-menu", "cell", "vertical-text", "alias", "copy", "no-drop", "grab", "grabbing", "all-scroll", "zoom-in", "zoom-out", "e-resize", "n-resize", "ne-resize", "nw-resize", "s-resize", "se-resize", "sw-resize", "w-resize", "ew-resize", "ns-resize", "nesw-resize", "nwse-resize", "col-resize", "row-resize"}[c]
}

func edgeCursor(d tao.ResizeDirection) string {
	return [...]string{"e-resize", "n-resize", "ne-resize", "nw-resize", "s-resize", "se-resize", "sw-resize", "w-resize"}[d]
}

func gtkEdge(d tao.ResizeDirection) int32 { return [...]int32{4, 1, 2, 0, 6, 7, 5, 3}[d] }

// DisplayHandle owns a separate XOpenDisplay connection on X11. Wayland
// lends the display until GTK shutdown. Call Close even on copied handles.
type DisplayHandle struct {
	Wayland bool
	Display uintptr
	Screen  int32
	close   func()
}

func (d DisplayHandle) Close() {
	if d.close != nil {
		d.close()
	}
}

func (t *EventLoopWindowTarget) RawDisplayHandle05() DisplayHandle {
	d := DisplayHandle{Wayland: t.wayland}
	if t.GTKApp() == 0 {
		return d
	}
	if d.Wayland {
		if t.g.waylandDisplay != nil {
			d.Display = t.g.waylandDisplay(t.display)
		}
	} else if t.g.openX != nil {
		d.Display, d.Screen, d.close = t.g.openX()
	}
	return d
}

func (t *EventLoopWindowTarget) RawDisplayHandle06() (DisplayHandle, error) {
	d := t.RawDisplayHandle05()
	if d.Display == 0 {
		return d, errors.New("display unavailable")
	}
	return d, nil
}
