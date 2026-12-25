// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri_test

import (
	"bytes"
	"cmp"
	"fmt"
	"runtime"
	"strconv"
	"sync"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/wry"
)

// memorySystem is the least that tauriruntimewry needs below it: a loop, windows and webviews in
// memory. The fake of tauriruntimewry does more, but only its own tests can use it. A method that
// is not here panics, and so does a native call on another goroutine than the first one.
type memorySystem struct {
	wryrt.UnsupportedSystem
	os    wryrt.OS
	owner uint64

	loopErr   error
	windowErr map[int]error // by the number of the window
	onExit    func()        // once the loop has decided to end
	hasty     bool          // the end leaves the rest of the queue, as on Windows
	afterExit func()        // after the last event
	twice     bool          // the last event comes twice

	mu      sync.Mutex
	wake    *sync.Cond
	queue   []tao.Event
	closed  bool
	loops   int
	over    bool // RunReturn came to an exit
	windows []*memoryWindow
	target  tao.PlatformEventLoopWindowTarget // s, or what embeds it
}

func newMemorySystem(os wryrt.OS) *memorySystem {
	s := &memorySystem{os: os, owner: goroutine()}
	s.wake, s.target = sync.NewCond(&s.mu), s
	return s
}

// goroutine stands for the thread.
func goroutine() uint64 {
	var b [64]byte
	id, _, _ := bytes.Cut(b[len("goroutine "):runtime.Stack(b[:], false)], []byte(" "))
	n, _ := strconv.ParseUint(string(id), 10, 64)
	return n
}

func (s *memorySystem) onOwner(what string) {
	if g := goroutine(); g != s.owner {
		panic(fmt.Sprintf("%s on goroutine %d, the owner is %d", what, g, s.owner))
	}
}

func (s *memorySystem) OS() wryrt.OS          { return s.os }
func (s *memorySystem) CurrentThread() uint64 { return goroutine() }
func (s *memorySystem) NewEventLoop(wryrt.EventLoopOptions) (tao.EventLoop, error) {
	s.onOwner("NewEventLoop")
	if s.loopErr != nil {
		return tao.EventLoop{}, s.loopErr
	}
	s.loops++
	return tao.NewEventLoopFromPlatform(s), nil
}
func (s *memorySystem) Windows() tao.PlatformWindowBackend { return s }
func (s *memorySystem) BuilderAttributes(a wryrt.PlatformAttributes) tao.PlatformSpecificWindowBuilderAttributes {
	return a
}
func (s *memorySystem) Webviews() wry.WebViewBackend                         { return memoryWebviews{} }
func (s *memorySystem) WebContexts() wry.WebContextFactory                   { return memoryContexts{} }
func (s *memorySystem) WindowHandle(*tao.Window) (any, error)                { return "window", nil }
func (s *memorySystem) GTKWindow(*tao.Window) any                            { return "gtk" }
func (s *memorySystem) DefaultVBox(*tao.Window) any                          { return "vbox" }
func (s *memorySystem) RawWindow(*tao.Window) (w tauriruntime.RawWindow)     { return }
func (s *memorySystem) Center(*tao.Window)                                   {}
func (s *memorySystem) DisplayHandle(tao.EventLoopWindowTarget) (any, error) { return nil, nil }
func (s *memorySystem) Exit(int32)                                           { panic("the adapter ended the process") }
func (s *memorySystem) Icons() tao.IconBackend                               { return nil }
func (s *memorySystem) IsEnabled(*tao.Window) bool                           { return true }
func (s *memorySystem) SetEnabled(*tao.Window, bool)                         {}
func (s *memorySystem) Reparent(*wry.WebView, *tao.Window) error             { panic("not used") }
func (s *memorySystem) WorkArea(tao.MonitorHandle) (r wryrt.PhysicalRect)    { return }
func (s *memorySystem) Webview(*tao.Window, *wry.WebView) (any, func())      { panic("not used") }
func (s *memorySystem) NewWindowWebview(*wry.WebView) (any, error)           { panic("not used") }
func (s *memorySystem) SetSkipTaskbar(*tao.Window, bool) error               { return nil }
func (s *memorySystem) ResizeHandler() wryrt.ResizeHandler                   { return nil }
func (s *memorySystem) SetActivateIgnoringOtherApps(tao.EventLoop, bool)     {}
func (s *memorySystem) AddFocusListeners(*wry.WebView, func(), func()) (gotErr, lostErr error) {
	return nil, nil
}
func (s *memorySystem) AddFullscreenListener(*wry.WebView, func(bool)) error { return nil }

func (s *memorySystem) push(e tao.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return tao.EventLoopClosed{Event: e}
	}
	s.queue = append(s.queue, e)
	s.wake.Broadcast()
	return nil
}

func (s *memorySystem) next(wait bool) (tao.Event, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for wait && len(s.queue) == 0 {
		s.wake.Wait()
	}
	if len(s.queue) == 0 {
		return nil, false
	}
	if wait {
		return nil, true
	}
	e := s.queue[0]
	s.queue = s.queue[1:]
	return e, true
}

// RunReturn is run_return of tao: an exit stays, also if a later event sets something else, and
// LoopDestroyed is the last event.
func (s *memorySystem) RunReturn(_ tao.EventLoop, handler tao.EventHandler) (int32, error) {
	s.onOwner("RunReturn")
	target := tao.NewEventLoopWindowTarget(s.target)
	var flow tao.ControlFlow = tao.ControlFlowPoll{}
	send := func(e tao.Event) {
		if exit, ok := flow.(tao.ControlFlowExitWithCode); ok {
			defer func() { flow = exit }()
		}
		handler(e, &target, &flow)
	}
	send(tao.EventNewEvents{Cause: tao.StartCauseInit{}})
	for {
		for e, ok := s.next(false); ok; e, ok = s.next(false) {
			send(e)
			if _, exit := flow.(tao.ControlFlowExitWithCode); exit && s.hasty {
				break
			}
		}
		send(tao.EventMainEventsCleared{})
		if exit, ok := flow.(tao.ControlFlowExitWithCode); ok {
			if s.onExit != nil {
				s.onExit()
			}
			send(tao.EventLoopDestroyed{})
			if s.twice {
				send(tao.EventLoopDestroyed{})
			}
			if s.afterExit != nil {
				s.afterExit()
			}
			s.over = true
			return exit.Code, nil
		}
		s.next(true)
		send(tao.EventNewEvents{Cause: tao.StartCauseWaitCancelled{}})
	}
}

func (s *memorySystem) Run(tao.EventHandler)                            { panic("not used") }
func (s *memorySystem) CreateProxy() tao.PlatformEventLoopProxy         { return memoryProxy{s} }
func (s *memorySystem) WindowTarget() tao.PlatformEventLoopWindowTarget { return s.target }
func (s *memorySystem) Close() {
	s.onOwner("close the loop")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}
func (s *memorySystem) AvailableMonitors() []tao.PlatformMonitorHandle { return nil }
func (s *memorySystem) PrimaryMonitor() (m tao.MonitorHandle, ok bool) { return }
func (s *memorySystem) MonitorFromPoint(float64, float64) (tao.PlatformMonitorHandle, bool) {
	return nil, false
}
func (s *memorySystem) SetDeviceEventFilter(tao.DeviceEventFilter) {}
func (s *memorySystem) CursorPosition() (p dpi.PhysicalPositionF64, err tao.ExternalError) {
	return
}
func (s *memorySystem) SetProgressBar(tao.ProgressBarState) {}
func (s *memorySystem) SetTheme(*tao.Theme)                 {}

type memoryProxy struct{ s *memorySystem }

func (p memoryProxy) Clone() tao.PlatformEventLoopProxy { return p }
func (p memoryProxy) SendEvent(e any) error             { return p.s.push(tao.EventUser{Event: e}) }

func (s *memorySystem) NewWindow(_ tao.PlatformEventLoopWindowTarget, a tao.WindowAttributes, _ tao.PlatformSpecificWindowBuilderAttributes) (tao.PlatformWindow, error) {
	s.onOwner("NewWindow")
	if err := s.windowErr[len(s.windows)]; err != nil {
		return nil, err
	}
	w := &memoryWindow{s: s, id: memoryID(len(s.windows))}
	s.windows = append(s.windows, w)
	return w, nil
}

type memoryID int

func (i memoryID) Equal(o tao.PlatformWindowId) bool  { return i == o }
func (i memoryID) Compare(o tao.PlatformWindowId) int { return cmp.Compare(i, o.(memoryID)) }
func (i memoryID) String() string                     { return strconv.Itoa(int(i)) }

type memoryWindow struct {
	focused bool
	tao.PlatformWindow
	s      *memorySystem
	id     memoryID
	closed bool
}

func (w *memoryWindow) event(e tao.WindowEvent) {
	_ = w.s.push(tao.EventWindow{WindowId: tao.NewWindowId(w.id), Event: e})
}
func (w *memoryWindow) Close() {
	w.s.onOwner("close a window")
	if w.closed {
		panic("window closed twice")
	}
	if w.stays() {
		panic("window closed after the last event")
	}
	w.closed = true
	w.event(tao.WindowEventDestroyed{})
}

// stays says that the loop has ended by an exit, after which a window of macOS that is still open stays so.
func (w *memoryWindow) stays() bool { return w.s.over && w.s.os == wryrt.OSMacOS }

// leaked is a window that is open although it does not stay.
func (w *memoryWindow) leaked() bool { return !w.closed && !w.stays() }

func (w *memoryWindow) Id() tao.PlatformWindowId    { return w.id }
func (w *memoryWindow) ScaleFactor() float64        { return 1 }
func (w *memoryWindow) Fullscreen() *tao.Fullscreen { return nil }
func (w *memoryWindow) RequestRedraw()              {}
func (w *memoryWindow) InnerSize() dpi.PhysicalSize { return dpi.PhysicalSize{Width: 800, Height: 600} }
func (w *memoryWindow) SetVisible(bool)             {}
func (w *memoryWindow) IsFocused() bool             { return w.focused }
func (w *memoryWindow) Theme() tao.Theme            { return tao.ThemeLight }

type memoryWebviews struct{ wry.WebViewBackend }

func (memoryWebviews) WebViewVersion() (string, error) { return "1", nil }
func (memoryWebviews) New(wry.HasWindowHandle, *wry.WebViewAttributes, *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return memoryWebview{}, nil
}
func (memoryWebviews) NewGTK(any, *wry.WebViewAttributes, *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return memoryWebview{}, nil
}

type memoryContexts struct{}

func (memoryContexts) New(*string) wry.WebContextImpl   { return memoryContexts{} }
func (memoryContexts) NewEphemeral() wry.WebContextImpl { return memoryContexts{} }
func (memoryContexts) SetAllowsAutomation(bool)         {}

type memoryWebview struct{ wry.InnerWebView }

func (memoryWebview) Close() error                    { return nil }
func (memoryWebview) ID() string                      { return "" }
func (memoryWebview) Eval(string, func(string)) error { return nil }
