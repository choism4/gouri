// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/android/mod.rs.
// Input dispatch and logical key tables are disabled in this release.
// The mobile host implements the JNI and looper calls and owns process exit.
package android

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// JNI is scoped to a single thread and local reference frame. The adapter
// returns the JNI value in its exact Go type (Ref for objects, int32 for I).
// A caller retaining a reference beyond the frame must first make it global.
type JNI interface {
	ExceptionCheck() (bool, error)
	ExceptionOccurred() (Ref, error)
	ExceptionClear() error
	CallMethod(Ref, string, string, ...any) (any, error)
	NewString(string) (Ref, error)
	GetString(Ref) (string, error)
}

func NewJniCallError(source error, message *string) JniCallError {
	e := JniCallError{Source: source}
	if message != nil {
		e.JavaException = *message
		e.HasJavaException = true
	}
	return e
}

func JniCallErrorFrom(source error) JniCallError {
	return NewJniCallError(source, nil)
}

// Do not recursively inspect exceptions while reading Throwable.toString.
func pendingException(env JNI) (*string, error) {
	pending, err := env.ExceptionCheck()
	if err != nil || !pending {
		return nil, err
	}
	obj, err := env.ExceptionOccurred()
	if err != nil {
		return nil, err
	}
	if err = env.ExceptionClear(); err != nil {
		return nil, err
	}
	s, err := callMethod[Ref](env, obj, "toString", "()Ljava/lang/String;")
	if err != nil {
		return nil, err
	}
	message, err := env.GetString(s)
	return &message, err
}

func handleJNIError(env JNI, source error) JniCallError {
	_, file, line, _ := runtime.Caller(2)
	message, err := pendingException(env)
	switch {
	case err != nil:
		text := fmt.Sprintf("failed to read Java exception: %v", err)
		message = &text
		log.Printf("tao: JNI call failed at %s:%d: %v; %s", file, line, source, text)
	case message != nil:
		log.Printf("tao: JNI call failed at %s:%d with Java exception: %s", file, line, *message)
	default:
		log.Printf("tao: JNI call failed at %s:%d: %v", file, line, source)
	}
	return NewJniCallError(source, message)
}

func callMethod[T any](env JNI, obj Ref, method, sig string, args ...any) (T, error) {
	var zero T
	raw, err := env.CallMethod(obj, method, sig, args...)
	if err != nil {
		return zero, err
	}
	v, ok := raw.(T)
	if !ok {
		return zero, fmt.Errorf("JNI %s%s returned %T, expected %T", method, sig, raw, zero)
	}
	return v, nil
}

func JNICallMethod[T any](env JNI, obj Ref, method, sig string, args ...any) (T, error) {
	v, err := callMethod[T](env, obj, method, sig, args...)
	if err != nil {
		return v, handleJNIError(env, err)
	}
	return v, nil
}

type JniCallError struct {
	Source           error
	JavaException    string
	HasJavaException bool // Some("") is different from None.
}

func (e JniCallError) Error() string {
	if e.HasJavaException || e.JavaException != "" {
		return fmt.Sprintf("%v: %s", e.Source, e.JavaException)
	}
	return e.Source.Error()
}
func (e JniCallError) Unwrap() error { return e.Source }

// Original host boundary. Attach and Poll execute on the same locked OS
// thread. The host borrows a local JNI frame only for the supplied call.
type Native interface {
	Attach() error
	Poll(timeout time.Duration) (int, error)
	Read() (Record, error)
	Write(Record) error
	Wake()
	Owner() bool
	Close() error
	WithEnv(func(WindowEnv) error) error
}
type WindowEnv interface {
	Env
	SDK() int
	CurrentWindowMetrics(Ref) (Ref, error)
	Bounds(Ref) (Ref, error)
	Width(Ref) (int32, error)
	Height(Ref) (int32, error)
	DefaultDisplay(Ref) (Ref, error)
	NewDisplayMetrics() (Ref, error)
	RealMetrics(display, metrics Ref) error
	WidthPixels(Ref) (int32, error)
	HeightPixels(Ref) (int32, error)
}
type Backend struct {
	Native Native
	Glue   *Glue
	Events *Events
	// Supplied by the host for the non-returning Run path only.
	Exit func(int32, error)
}
type Configuration struct{ Density *uint32 }

var ErrNoAvailableActivity = errors.New("no available activity")

type OsError struct{ Err error }

func (e OsError) Error() string {
	if errors.Is(e.Err, ErrNoAvailableActivity) {
		return e.Err.Error()
	}
	return "JNI error: " + e.Err.Error()
}
func (e OsError) Unwrap() error { return e.Err }

type eventSource uint8

const (
	noEvent eventSource = iota
	callback
	inputQueue
	others
)

func poll(ident int) eventSource {
	switch ident {
	case PipeIdent:
		return callback
	case InputIdent:
		return inputQueue
	}
	return others
}

type KeyEventExtra struct{}

func (KeyEventExtra) TextWithAllModifiers() (string, bool) { return "", false }
func (KeyEventExtra) KeyWithoutModifiers() tao.Key {
	return tao.KeyUnidentified{Native: tao.NativeKeyCodeUnidentified{}}
}

type EventLoop struct {
	target  *EventLoopWindowTarget
	shared  tao.EventLoopWindowTarget
	queue   *proxyQueue
	first   eventSource
	cause   tao.StartCause
	running map[ActivityID]bool
}
type PlatformSpecificEventLoopAttributes struct{}

func (b *Backend) NewEventLoop(_ *tao.PlatformEventLoopAttributes) (tao.PlatformEventLoop, error) {
	return b.Attach()
}
func (b *Backend) Attach() (*EventLoop, error) {
	if err := b.Native.Attach(); err != nil {
		return nil, err
	}
	t := &EventLoopWindowTarget{MonitorHandle{b}}
	return &EventLoop{target: t, shared: tao.NewEventLoopWindowTarget(t), queue: &proxyQueue{native: b.Native}, cause: tao.StartCauseInit{}, running: make(map[ActivityID]bool)}, nil
}
func (l *EventLoop) Run(handler tao.EventHandler) {
	code, err := l.RunReturn(handler)
	l.target.backend.Exit(code, errors.Join(err, l.CloseChecked()))
}

var (
	ErrLoopClosed   = errors.New("Android event loop closed")
	ErrRecursiveRun = errors.New("Android event loop is already running")
	ErrWrongThread  = errors.New("Android looper requires its owner thread")
)

func (l *EventLoop) RunReturn(handler tao.EventHandler) (code int32, err error) {
	q := l.queue
	q.mu.Lock()
	if q.closed.Load() {
		q.mu.Unlock()
		return 0, ErrLoopClosed
	}
	if !q.native.Owner() {
		q.mu.Unlock()
		return 0, ErrWrongThread
	}
	if q.active {
		q.mu.Unlock()
		return 0, ErrRecursiveRun
	}
	q.active = true
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		q.active = false
		if q.closed.Load() {
			err = errors.Join(err, q.releaseLocked())
		}
	}()
	flow := tao.DefaultControlFlow()
	b := l.target.backend
	emit := func(e tao.Event) {
		if !q.closed.Load() {
			l.callEventHandler(handler, &flow, e)
		}
	}
	for {
		emit(tao.EventNewEvents{Cause: l.cause})
		if q.closed.Load() {
			return 0, ErrLoopClosed
		}
		var resized, redraw *tao.WindowId
		if l.first != noEvent {
			source := l.first
			l.first = noEvent
			switch source {
			case callback:
				r, err := b.Native.Read()
				if err != nil {
					return 0, err
				}
				id := tao.NewWindowId(WindowId(r.ID))
				window := func(e tao.WindowEvent) { emit(tao.EventWindow{WindowId: id, Event: e}) }
				switch r.Kind {
				case Resume:
					window(tao.WindowEventResumed{})
				case Resized:
					if l.running[r.ID] {
						resized = &id
					}
				case RedrawNeeded:
					if l.running[r.ID] {
						redraw = &id
					}
				case Started:
					l.running[r.ID] = true
					window(tao.WindowEventStarted{})
				case Focused, Unfocused:
					window(tao.WindowEventFocused{Focused: r.Kind == Focused})
				case Stopped:
					delete(l.running, r.ID)
					window(tao.WindowEventStopped{})
				case Destroyed:
					delete(l.running, r.ID)
					window(tao.WindowEventDestroyed{})
				case Pause:
					window(tao.WindowEventSuspended{})
				case Opened:
					if urls := b.Events.TakeIntentURLs(); len(urls) > 0 {
						emit(tao.EventOpened{URLs: urls})
					}
				}
			case inputQueue:
				// mod.rs leaves the entire native input path commented out.
			}
			// Every poll result can also indicate ALooper_wake, even a timeout.
			for {
				value, ok := l.queue.pop()
				if !ok {
					break
				}
				emit(tao.EventUser{Event: value})
			}
		}
		emit(tao.EventMainEventsCleared{})
		if q.closed.Load() {
			return 0, ErrLoopClosed
		}
		if resized != nil {
			emit(tao.EventWindow{WindowId: *resized, Event: tao.WindowEventResized{Size: l.target.Size()}})
		}
		if redraw != nil {
			emit(tao.EventRedrawRequested{WindowId: *redraw})
		}
		emit(tao.EventRedrawEventsCleared{})
		var timeout time.Duration
		var start tao.Instant
		switch f := flow.(type) {
		case tao.ControlFlowWait:
			timeout = -1
		case tao.ControlFlowWaitUntil:
			start = tao.InstantNow()
			timeout = max(0, f.Instant.Sub(start))
		}
		if q.closed.Load() {
			return 0, ErrLoopClosed
		}
		ident, err := b.Native.Poll(timeout)
		if q.closed.Load() {
			return 0, ErrLoopClosed
		}
		if err != nil {
			return 0, err
		}
		l.first = poll(ident)
		switch f := flow.(type) {
		case tao.ControlFlowExitWithCode:
			l.cause = tao.StartCauseWaitCancelled{Start: tao.InstantNow()}
			emit(tao.EventLoopDestroyed{})
			return f.Code, nil
		case tao.ControlFlowPoll:
			l.cause = tao.StartCausePoll{}
		case tao.ControlFlowWait:
			l.cause = tao.StartCauseWaitCancelled{Start: tao.InstantNow()}
		case tao.ControlFlowWaitUntil:
			// poll always populated first_event, even on timeout.
			l.cause = tao.StartCauseWaitCancelled{Start: start, RequestedResume: &f.Instant}
		}
	}
}
func (l *EventLoop) callEventHandler(h tao.EventHandler, flow *tao.ControlFlow, e tao.Event) {
	if _, exit := (*flow).(tao.ControlFlowExitWithCode); exit {
		copy := *flow
		flow = &copy
	}
	h(e, &l.shared, flow)
}
func (l *EventLoop) WindowTarget() tao.PlatformEventLoopWindowTarget { return l.target }
func (l *EventLoop) CreateProxy() tao.PlatformEventLoopProxy         { return EventLoopProxy{l.queue} }
func (l *EventLoop) Close()                                          { _ = l.CloseChecked() }

// When a run owns the looper, only that run can release it. A foreign
// shutdown wakes a blocked poll. An idle loop must be closed by its owner.
func (l *EventLoop) CloseChecked() error {
	q := l.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed.Load() {
		return q.closeErr
	}
	owner := q.native.Owner()
	if !q.active && !owner {
		return ErrWrongThread
	}
	q.closed.Store(true)
	q.items = nil
	if events := l.target.backend.Events; events != nil {
		events.close()
	}
	if q.active {
		if !owner {
			q.native.Wake()
		}
		return nil
	}
	return q.releaseLocked()
}

type proxyQueue struct {
	mu       sync.Mutex
	native   Native
	items    []any
	active   bool
	closed   atomic.Bool
	closeErr error
}

func (q *proxyQueue) releaseLocked() error {
	q.closeErr = q.native.Close()
	q.native = nil
	return q.closeErr
}

func (q *proxyQueue) pop() (any, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return nil, false
	}
	v := q.items[0]
	q.items[0] = nil
	q.items = q.items[1:]
	return v, true
}

type EventLoopProxy struct{ q *proxyQueue }

func (p EventLoopProxy) SendEvent(event any) error {
	p.q.mu.Lock()
	defer p.q.mu.Unlock()
	if !p.q.closed.Load() {
		p.q.items = append(p.q.items, event)
		p.q.native.Wake()
	}
	return nil // tao ignores the send result, including a disconnected receiver.
}
func (p EventLoopProxy) Clone() tao.PlatformEventLoopProxy { return p }

type EventLoopWindowTarget struct{ MonitorHandle }

func (t EventLoopWindowTarget) PrimaryMonitor() (tao.MonitorHandle, bool) {
	return tao.NewMonitorHandle(t.MonitorHandle), true
}
func (EventLoopWindowTarget) MonitorFromPoint(float64, float64) (tao.PlatformMonitorHandle, bool) {
	return nil, false
}
func (t EventLoopWindowTarget) AvailableMonitors() []tao.PlatformMonitorHandle {
	return []tao.PlatformMonitorHandle{t.MonitorHandle}
}

type AndroidDisplayHandle struct{}

func (EventLoopWindowTarget) RawDisplayHandleRWH05() AndroidDisplayHandle {
	return AndroidDisplayHandle{}
}
func (EventLoopWindowTarget) RawDisplayHandleRWH06() (AndroidDisplayHandle, error) {
	return AndroidDisplayHandle{}, nil
}
func (EventLoopWindowTarget) CursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	return dpi.PhysicalPositionF64{}, nil
}

// Shared trait methods with no Android implementation.
func (EventLoopWindowTarget) SetDeviceEventFilter(tao.DeviceEventFilter) {}
func (EventLoopWindowTarget) SetProgressBar(tao.ProgressBarState)        {}
func (EventLoopWindowTarget) SetTheme(*tao.Theme)                        {}

type WindowId ActivityID

func DummyWindowId() WindowId                              { return 0 }
func (id WindowId) String() string                         { return fmt.Sprint(int32(id)) }
func (id WindowId) Equal(other tao.PlatformWindowId) bool  { return id == other }
func (id WindowId) Compare(other tao.PlatformWindowId) int { return cmp.Compare(id, other.(WindowId)) }

type DeviceId struct{}

func DummyDeviceId() DeviceId                          { return DeviceId{} }
func (DeviceId) String() string                        { return "DeviceId" }
func (DeviceId) Equal(other tao.PlatformDeviceId) bool { _, ok := other.(DeviceId); return ok }
func (DeviceId) Compare(tao.PlatformDeviceId) int      { return 0 }

type PlatformSpecificWindowBuilderAttributes struct {
	ActivityID                          *ActivityID
	ActivityName, CreatedByActivityName *string
}

func (b PlatformSpecificWindowBuilderAttributes) WithActivityName(name string) PlatformSpecificWindowBuilderAttributes {
	b.ActivityName = &name
	return b
}
func (b PlatformSpecificWindowBuilderAttributes) WithCreatedByActivityName(name string) PlatformSpecificWindowBuilderAttributes {
	b.CreatedByActivityName = &name
	return b
}

type Window struct {
	EventLoopWindowTarget
	id       ActivityID
	name     string
	lifetime *byte
}

func (b *Backend) NewWindow(_ tao.PlatformEventLoopWindowTarget, _ tao.WindowAttributes, platform tao.PlatformSpecificWindowBuilderAttributes) (tao.PlatformWindow, error) {
	attrs, _ := platform.(PlatformSpecificWindowBuilderAttributes)
	g := b.Glue
	var id ActivityID
	var c AndroidContext
	var ok bool
	var name string
	if attrs.ActivityName != nil {
		parent, selected, found := g.firstNamed(attrs.CreatedByActivityName)
		if !found {
			return nil, tao.NewOsErrorFromCaller(OsError{ErrNoAvailableActivity})
		}
		name = *attrs.ActivityName
		var child *byte
		err := b.Native.WithEnv(func(e WindowEnv) error {
			var err error
			id, child, err = g.createActivity(e, parent, selected.lifetime, name)
			return err
		})
		if err != nil {
			return nil, tao.NewOsErrorFromCaller(OsError{err})
		}
		g.mu.Lock()
		c, ok = g.contexts[id]
		ok = ok && c.lifetime == child
		g.mu.Unlock()
	} else {
		id, c, ok = g.NextAvailableActivity()
		name = c.Name
	}
	if !ok {
		return nil, tao.NewOsErrorFromCaller(OsError{ErrNoAvailableActivity})
	}
	return &Window{EventLoopWindowTarget{MonitorHandle{b}}, id, name, c.lifetime}, nil
}
func (w *Window) Id() tao.PlatformWindowId { return WindowId(w.id) }

// The shared window interface wraps the optional platform monitor.
func (*Window) MonitorFromPoint(float64, float64) (tao.MonitorHandle, bool) {
	return tao.MonitorHandle{}, false
}
func (w *Window) CurrentMonitor() (tao.MonitorHandle, bool) { return w.PrimaryMonitor() }
func (w *Window) ScaleFactor() float64                      { return w.MonitorHandle.ScaleFactor() }
func (*Window) RequestRedraw()                              {}
func (*Window) InnerPosition() (dpi.PhysicalPosition, error) {
	return dpi.PhysicalPosition{}, tao.NewNotSupportedError()
}
func (*Window) OuterPosition() (dpi.PhysicalPosition, error) {
	return dpi.PhysicalPosition{}, tao.NewNotSupportedError()
}
func (*Window) SetOuterPosition(dpi.Position)                     {}
func (w *Window) InnerSize() dpi.PhysicalSize                     { return w.OuterSize() }
func (*Window) SetInnerSize(dpi.Size)                             {}
func (w *Window) OuterSize() dpi.PhysicalSize                     { return w.MonitorHandle.Size() }
func (*Window) SetMinInnerSize(dpi.Size)                          {}
func (*Window) SetMaxInnerSize(dpi.Size)                          {}
func (*Window) SetInnerSizeConstraints(tao.WindowSizeConstraints) {}
func (*Window) SetTitle(string)                                   {}
func (*Window) Title() string                                     { return "" }
func (*Window) SetVisible(bool)                                   {}
func (*Window) SetFocus()                                         {}
func (*Window) SetFocusable(bool)                                 {}
func (*Window) IsFocused() bool                                   { return false }
func (*Window) IsAlwaysOnTop() bool                               { return false }
func (*Window) SetResizable(bool)                                 {}
func (*Window) SetMinimizable(bool)                               {}
func (*Window) SetMaximizable(bool)                               {}
func (*Window) SetClosable(bool)                                  {}
func (*Window) SetMinimized(bool)                                 {}
func (*Window) SetMaximized(bool)                                 {}
func (*Window) IsMaximized() bool                                 { return false }
func (*Window) IsMinimized() bool                                 { return false }
func (*Window) IsVisible() bool                                   { return false }
func (*Window) IsResizable() bool                                 { return false }
func (*Window) IsMinimizable() bool                               { return false }
func (*Window) IsMaximizable() bool                               { return false }
func (*Window) IsClosable() bool                                  { return false }
func (*Window) IsDecorated() bool                                 { return false }
func (*Window) SetFullscreen(*tao.Fullscreen) error               { return nil }
func (*Window) Fullscreen() *tao.Fullscreen                       { return nil }
func (*Window) SetDecorations(bool)                               {}
func (*Window) SetAlwaysOnBottom(bool)                            {}
func (*Window) SetAlwaysOnTop(bool)                               {}
func (*Window) SetWindowIcon(*tao.Icon)                           {}
func (*Window) SetImePosition(dpi.Position)                       {}
func (*Window) RequestUserAttention(*tao.UserAttentionType)       {}
func (*Window) SetCursorIcon(tao.CursorIcon)                      {}
func unsupported() tao.ExternalError {
	return tao.ExternalErrorNotSupported{Err: tao.NewNotSupportedError()}
}
func (*Window) SetCursorPosition(dpi.Position) tao.ExternalError       { return unsupported() }
func (*Window) SetCursorGrab(bool) tao.ExternalError                   { return unsupported() }
func (*Window) SetCursorVisible(bool)                                  {}
func (*Window) DragWindow() tao.ExternalError                          { return unsupported() }
func (*Window) DragResizeWindow(tao.ResizeDirection) tao.ExternalError { return unsupported() }
func (*Window) SetBackgroundColor(*tao.RGBA)                           {}
func (*Window) SetIgnoreCursorEvents(bool) tao.ExternalError           { return unsupported() }

// CursorPosition and display handles match the target. These three methods
// have no corresponding action on Android.
func (*Window) SetContentProtection(bool)      {}
func (*Window) SetVisibleOnAllWorkspaces(bool) {}
func (*Window) Close()                         {}

// All three handle versions borrow the manager in a local JNI frame. A
// jobject must never be dereferenced as a native surface.
func (w *Window) RawWindowHandleRWH04(e Env) (Ref, error) { return w.RawWindowHandleRWH06(e) }
func (w *Window) RawWindowHandleRWH05(e Env) (Ref, error) { return w.RawWindowHandleRWH06(e) }
func (w *Window) RawWindowHandleRWH06(e Env) (Ref, error) {
	g := w.backend.Glue
	g.mu.Lock()
	defer g.mu.Unlock()
	c, ok := g.contexts[w.id]
	if !ok || c.lifetime != w.lifetime {
		return 0, ErrNoAvailableActivity
	}
	return e.Local(c.manager)
}
func (*Window) Config() Configuration  { return Configuration{} }
func (*Window) ContentRect() Rect      { return ContentRect() }
func (w *Window) ActivityName() string { return w.name }
func (*Window) Theme() tao.Theme       { return tao.ThemeLight }

type PlatformIcon = tao.NoIcon

type MonitorHandle struct{ backend *Backend }

func currentWindowMetricsSize(e WindowEnv, m Ref) (dpi.PhysicalSize, error) {
	metrics, err := e.CurrentWindowMetrics(m)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	rect, err := e.Bounds(metrics)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	w, err := e.Width(rect)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	h, err := e.Height(rect)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	return dpi.PhysicalSize{Width: uint32(w), Height: uint32(h)}, nil
}
func legacyDisplayMetricsSize(e WindowEnv, m Ref) (dpi.PhysicalSize, error) {
	display, err := e.DefaultDisplay(m)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	metrics, err := e.NewDisplayMetrics()
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	if err = e.RealMetrics(display, metrics); err != nil {
		return dpi.PhysicalSize{}, err
	}
	w, err := e.WidthPixels(metrics)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	h, err := e.HeightPixels(metrics)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	return dpi.PhysicalSize{Width: uint32(w), Height: uint32(h)}, nil
}
func (MonitorHandle) Name() (string, bool) { return "Android Device", true }
func (m MonitorHandle) Size() (size dpi.PhysicalSize) {
	err := m.backend.Native.WithEnv(func(e WindowEnv) error {
		r, err := m.backend.Glue.MainWindowManager(e)
		if err != nil {
			return err
		}
		if e.SDK() >= 30 {
			size, err = currentWindowMetricsSize(e, r)
		} else {
			size, err = legacyDisplayMetricsSize(e, r)
		}
		return err
	})
	if err != nil {
		return dpi.PhysicalSize{}
	}
	return size
}
func (MonitorHandle) Position() dpi.PhysicalPosition { return dpi.PhysicalPosition{} }
func (MonitorHandle) ScaleFactor() float64 {
	// CONFIG starts with Configuration::new and ConfigChanged is commented out.
	return 1
}
func (m MonitorHandle) VideoModes() []tao.VideoMode {
	return []tao.VideoMode{tao.NewVideoMode(VideoMode{m.Size(), 32, 60, m})}
}
func (m MonitorHandle) String() string { name, _ := m.Name(); return name }
func (MonitorHandle) Equal(other tao.PlatformMonitorHandle) bool {
	_, ok := other.(MonitorHandle)
	return ok
}
func (MonitorHandle) Compare(tao.PlatformMonitorHandle) int { return 0 }

type VideoMode struct {
	size        dpi.PhysicalSize
	depth, rate uint16
	monitor     MonitorHandle
}

func (v VideoMode) Size() dpi.PhysicalSize     { return v.size }
func (v VideoMode) BitDepth() uint16           { return v.depth }
func (v VideoMode) RefreshRate() uint16        { return v.rate }
func (v VideoMode) Monitor() tao.MonitorHandle { return tao.NewMonitorHandle(v.monitor) }
func (v VideoMode) String() string {
	return fmt.Sprintf("%dx%d @ %d Hz (%d bpp)", v.size.Width, v.size.Height, v.rate, v.depth)
}
func (v VideoMode) Equal(other tao.PlatformVideoMode) bool {
	o, ok := other.(VideoMode)
	return ok && o.size == v.size && o.depth == v.depth && o.rate == v.rate
}
func (VideoMode) Close() {}

// mod.rs 1125–1500 is a block comment. Only the scancode stubs are compiled.
func (*Backend) KeyCodeToScancode(tao.KeyCode) (uint32, bool) { return 0, false }
func (*Backend) KeyCodeFromScancode(uint32) tao.KeyCode       { return tao.KeyCode{} }
