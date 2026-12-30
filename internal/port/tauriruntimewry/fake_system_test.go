// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"bytes"
	"cmp"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

// fakeSystem is a System without a window system. Every call into it that changes something is in its
// log, together with what the test itself writes there, so that a test can compare the order.
//
// Closing a window queues its Destroyed event, as tao does on every system.
type fakeSystem struct {
	android func(run, dropped func()) // in the place of RunOnAndroidContext
	UnsupportedSystem
	os   OS
	loop *fakeLoop

	mu  sync.Mutex
	log []string

	monitorFactory func(int32) tao.PlatformMonitorHandle
	windows        []*loopWindow
	webviews       []*fakeWebview
	stay           bool // a test ends the loop by an exit with every window open, which stay so on macOS

	// What a test can change.

	windowErr, webviewErr, versionErr, reparentErr error
	onCall                                         func(call string) // sees every logged call
	exitCode                                       *int32
	resize                                         ResizeHandler
}

func newFakeSystem(os OS) *fakeSystem {
	s := &fakeSystem{os: os}
	s.loop = &fakeLoop{system: s}
	s.loop.wake = sync.NewCond(&s.loop.mu)
	return s
}

func (s *fakeSystem) add(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	s.mu.Lock()
	s.log = append(s.log, line)
	s.mu.Unlock()
	if s.onCall != nil {
		s.onCall(line)
	}
}

// take returns the log and empties it.
func (s *fakeSystem) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	log := s.log
	s.log = nil
	return log
}

func (s *fakeSystem) want(t *testing.T, want ...string) {
	t.Helper()
	if got := s.take(); !slices.Equal(got, want) {
		t.Errorf("got:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// goroutine stands for the thread.
func goroutine() uint64 {
	var b [64]byte
	id, _, _ := bytes.Cut(b[len("goroutine "):runtime.Stack(b[:], false)], []byte(" "))
	n, _ := strconv.ParseUint(string(id), 10, 64)
	return n
}

func (s *fakeSystem) OS() OS                { return s.os }
func (s *fakeSystem) CurrentThread() uint64 { return goroutine() }

func (s *fakeSystem) NewEventLoop(options EventLoopOptions) (tao.EventLoop, error) {
	s.add("new event loop app=%s hook=%t any=%t", str(options.AppID), options.MsgHook != nil, options.AnyThread)
	return tao.NewEventLoopFromPlatform(s.loop), nil
}

func (s *fakeSystem) RunReturn(_ tao.EventLoop, handler tao.EventHandler) (int32, error) {
	return s.loop.run(handler), nil
}

func (s *fakeSystem) Exit(code int32) {
	s.add("exit process %d", code)
	s.exitCode = &code
}

func (s *fakeSystem) Icons() tao.IconBackend             { return fakeIcons{s} }
func (s *fakeSystem) Windows() tao.PlatformWindowBackend { return fakeWindows{s} }
func (s *fakeSystem) BuilderAttributes(a PlatformAttributes) tao.PlatformSpecificWindowBuilderAttributes {
	return a
}
func (s *fakeSystem) Webviews() wry.WebViewBackend       { return fakeWebviews{s} }
func (s *fakeSystem) WebContexts() wry.WebContextFactory { return fakeContexts{s} }

func (s *fakeSystem) window(w *tao.Window) *loopWindow {
	for _, f := range s.windows {
		if w != nil && w.Id().Inner() == fakeID(f.id) {
			return f
		}
	}
	return nil
}

func (s *fakeSystem) webview(w *wry.WebView) *fakeWebview {
	for _, f := range s.webviews {
		if f.id == w.ID() && !f.closed {
			return f
		}
	}
	return nil
}

func (s *fakeSystem) WindowHandle(w *tao.Window) (any, error) { return s.window(w), nil }
func (s *fakeSystem) DisplayHandle(tao.EventLoopWindowTarget) (any, error) {
	return "display", nil
}
func (s *fakeSystem) RawWindow(w *tao.Window) tauriruntime.RawWindow {
	return tauriruntime.RawWindow{HWND: uintptr(s.window(w).id)}
}
func (s *fakeSystem) WorkArea(m tao.MonitorHandle, _ MonitorLayout) PhysicalRect {
	p, size := m.Position(), m.Size()
	return PhysicalRect{Position: dpi.PhysicalPosition{X: p.X, Y: p.Y + 40}, Size: dpi.PhysicalSize{Width: size.Width, Height: size.Height - 40}}
}
func (s *fakeSystem) SetEnabled(w *tao.Window, enabled bool) {
	s.window(w).set("enabled", enabled)
	s.window(w).disabled = !enabled
}
func (s *fakeSystem) IsEnabled(w *tao.Window) bool          { return !s.window(w).disabled }
func (s *fakeSystem) Center(w *tao.Window, _ MonitorLayout) { s.window(w).set("center", true) }

func (s *fakeSystem) Webview(w *tao.Window, v *wry.WebView) (any, func()) {
	return s.webview(v), func() { s.add("release with_webview") }
}
func (s *fakeSystem) NewWindowWebview(v *wry.WebView) (any, error) { return s.webview(v), nil }
func (s *fakeSystem) LendOpener(opener wry.NewWindowOpener, lending *Lending) tauriruntime.NewWindowOpener {
	for _, object := range []*any{&opener.Environment, &opener.TargetConfiguration, &opener.WebView} {
		if native, ok := (*object).(*countedObject); ok {
			*object = lentObject{native, lending}
		}
	}
	return opener
}
func (s *fakeSystem) Reparent(v *wry.WebView, w *tao.Window) error {
	s.add("webview %s reparent to %d", v.ID(), s.window(w).id)
	return s.reparentErr
}
func (s *fakeSystem) SetBadgeCount(w *tao.Window, count *int64, desktop *string) {
	n := "none"
	if count != nil {
		n = strconv.FormatInt(*count, 10)
	}
	s.window(w).set("badge count", n+" "+str(desktop))
}
func (s *fakeSystem) SetSkipTaskbar(w *tao.Window, skip bool) error {
	s.window(w).set("skip taskbar", skip)
	return nil
}
func (s *fakeSystem) SetActivationPolicy(_ tao.EventLoop, p tauriruntime.ActivationPolicy) {
	s.add("activation policy %d", p)
}
func (s *fakeSystem) SetActivationPolicyAtRuntime(_ tao.EventLoopWindowTarget, p tauriruntime.ActivationPolicy) {
	s.add("activation policy at runtime %d", p)
}
func (s *fakeSystem) SetActivateIgnoringOtherApps(_ tao.EventLoop, ignore bool) {
	s.add("ignore other apps %t", ignore)
}
func (s *fakeSystem) SetDockVisibility(_ tao.EventLoop, visible bool) {
	s.add("dock at launch %t", visible)
}
func (s *fakeSystem) SetDockVisibilityAtRuntime(_ tao.EventLoopWindowTarget, visible bool) {
	s.add("dock %t", visible)
}
func (s *fakeSystem) ShowApplication(tao.EventLoopWindowTarget) { s.add("show application") }
func (s *fakeSystem) HideApplication(tao.EventLoopWindowTarget) { s.add("hide application") }
func (s *fakeSystem) SetBadgeLabel(w *tao.Window, label *string) {
	s.window(w).set("badge label", str(label))
}
func (s *fakeSystem) SetSimpleFullscreen(w *tao.Window, enable bool) {
	s.window(w).set("simple fullscreen", enable)
}
func (s *fakeSystem) SetTrafficLightInset(w *tao.Window, p dpi.Position) {
	s.window(w).set("traffic light inset", p)
}
func (s *fakeSystem) SetTitlebarTransparent(w *tao.Window, transparent bool) {
	s.window(w).set("titlebar transparent", transparent)
}
func (s *fakeSystem) SetFullsizeContentView(w *tao.Window, fullsize bool) {
	s.window(w).set("fullsize content", fullsize)
}
func (s *fakeSystem) SetShadow(w *tao.Window, enable bool) { s.window(w).set("shadow", enable) }
func (s *fakeSystem) WebviewFrameSize(*wry.WebView) dpi.LogicalSize {
	return dpi.LogicalSize{Width: 111, Height: 222}
}
func (s *fakeSystem) SetOverlayIcon(w *tao.Window, icon *tao.Icon) {
	s.window(w).set("overlay icon", icon != nil)
}
func (s *fakeSystem) SetWebviewTheme(v *wry.WebView, theme wry.Theme) error {
	s.add("webview %s theme %d", v.ID(), theme)
	return nil
}
func (s *fakeSystem) NewSurface(w *tao.Window) (Surface, error) {
	s.add("surface new")
	return loopSurface{s}, nil
}
func (s *fakeSystem) AdjustWindowRect() (left, top, right int32, ok bool) { return -8, -31, 8, true }
func (s *fakeSystem) AddFocusListeners(v *wry.WebView, got, lost func()) (gotErr, lostErr error) {
	w := s.webview(v)
	w.gotFocus, w.lostFocus = got, lost
	return nil, nil
}
func (s *fakeSystem) AddFullscreenListener(v *wry.WebView, changed func(bool)) error {
	s.webview(v).fullscreenChanged = changed
	return nil
}
func (s *fakeSystem) WebviewRuntimeMissing(string)       { s.add("runtime missing") }
func (s *fakeSystem) GTKWindow(w *tao.Window) any        { return s.window(w) }
func (s *fakeSystem) DefaultVBox(w *tao.Window) any      { return s.window(w) }
func (s *fakeSystem) ActivityName(*tao.Window) string    { return "activity" }
func (s *fakeSystem) SceneIdentifier(*tao.Window) string { return "scene" }
func (s *fakeSystem) CreationContext(context any) tauriruntime.CreationContext {
	return tauriruntime.CreationContext{Webview: context}
}
func (s *fakeSystem) FindClass(_, _ any, name string) (any, error) { return name, nil }
func (s *fakeSystem) RunOnAndroidContext(f func(env, activity, webview any), dropped func()) {
	if s.android != nil {
		s.android(func() { f("env", nil, nil) }, dropped)
		return
	}
	f("env", "activity", nil)
}
func (s *fakeSystem) ResizeHandler() ResizeHandler { return s.resize }

type fakeResize struct{ s *fakeSystem }

func (r fakeResize) AttachWindow(*tao.Window)               { r.s.add("resize attach") }
func (r fakeResize) DetachWindow(*tao.Window)               { r.s.add("resize detach") }
func (r fakeResize) UpdateDragRegion(_ *tao.Window, b bool) { r.s.add("resize drag region %t", b) }
func (r fakeResize) AttachWebview(v *wry.WebView)           { r.s.add("resize attach webview %s", v.ID()) }

type loopSurface struct{ s *fakeSystem }

func (f loopSurface) Draw(_ *tao.Window, color *RGBA) { f.s.add("surface draw %t", color != nil) }
func (f loopSurface) Close()                          { f.s.add("surface close") }

func str(s *string) string {
	if s == nil {
		return "-"
	}
	return *s
}

// fakeLoop is the event loop: a queue of events of the system and of messages, in one order.
type fakeLoop struct {
	system *fakeSystem
	mu     sync.Mutex
	wake   *sync.Cond
	queue  []tao.Event
	closed bool
	// started is false until Init was sent.
	started bool
	// device is the last filter, theme the last theme.
	device tao.DeviceEventFilter
}

func (l *fakeLoop) push(e tao.Event) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return tao.EventLoopClosed{Event: e}
	}
	l.queue = append(l.queue, e)
	l.wake.Broadcast()
	return nil
}

// run is run_return: an exit sticks, and LoopDestroyed is the last event.
func (l *fakeLoop) run(handler tao.EventHandler) int32 {
	target := tao.NewEventLoopWindowTarget(l)
	var flow tao.ControlFlow = tao.ControlFlowPoll{}
	exit := func() (int32, bool) {
		e, ok := flow.(tao.ControlFlowExitWithCode)
		return e.Code, ok
	}
	send := func(e tao.Event) {
		if code, ok := exit(); ok {
			dummy := flow
			handler(e, &target, &dummy)
			flow = tao.ControlFlowExitWithCode{Code: code}
			return
		}
		handler(e, &target, &flow)
	}
	cause := tao.StartCause(tao.StartCauseWaitCancelled{})
	if !l.started || l.system.os != OSMacOS { // reset_runner and activate do it again each time
		l.started, cause = true, tao.StartCauseInit{}
	}
	send(tao.EventNewEvents{Cause: cause})
	for {
		for {
			l.mu.Lock()
			if len(l.queue) == 0 {
				l.mu.Unlock()
				break
			}
			e := l.queue[0]
			l.queue = l.queue[1:]
			l.mu.Unlock()
			send(e)
		}
		send(tao.EventMainEventsCleared{})
		send(tao.EventRedrawEventsCleared{})
		if code, ok := exit(); ok {
			send(tao.EventLoopDestroyed{})
			return code
		}
		l.mu.Lock()
		for len(l.queue) == 0 {
			l.wake.Wait()
		}
		l.mu.Unlock()
		send(tao.EventNewEvents{Cause: tao.StartCauseWaitCancelled{}})
	}
}

func (l *fakeLoop) Run(tao.EventHandler)                            { panic("not used") }
func (l *fakeLoop) CreateProxy() tao.PlatformEventLoopProxy         { return fakeProxy{l} }
func (l *fakeLoop) WindowTarget() tao.PlatformEventLoopWindowTarget { return l }
func (l *fakeLoop) Close() {
	l.mu.Lock()
	l.closed = true
	l.mu.Unlock()
	l.system.add("close event loop")
}
func (l *fakeLoop) monitor(n int32) tao.PlatformMonitorHandle {
	if f := l.system.monitorFactory; f != nil {
		return f(n)
	}
	return loopMonitor{n}
}
func (l *fakeLoop) AvailableMonitors() []tao.PlatformMonitorHandle {
	return []tao.PlatformMonitorHandle{l.monitor(0), l.monitor(1)}
}
func (l *fakeLoop) PrimaryMonitor() (tao.MonitorHandle, bool) {
	return tao.NewMonitorHandle(l.monitor(0)), true
}
func (l *fakeLoop) MonitorFromPoint(x, _ float64) (tao.PlatformMonitorHandle, bool) {
	return loopMonitor{0}, x < 1920
}
func (l *fakeLoop) SetDeviceEventFilter(f tao.DeviceEventFilter) { l.system.add("device filter %d", f) }
func (l *fakeLoop) CursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	return dpi.PhysicalPositionF64{X: 5, Y: 6}, nil
}
func (l *fakeLoop) SetProgressBar(tao.ProgressBarState) {}
func (l *fakeLoop) SetTheme(theme *tao.Theme)           { l.system.add("loop theme %s", taoTheme(theme)) }

func taoTheme(t *tao.Theme) string {
	switch {
	case t == nil:
		return "system"
	case *t == tao.ThemeDark:
		return "dark"
	default:
		return "light"
	}
}

type fakeProxy struct{ l *fakeLoop }

func (p fakeProxy) Clone() tao.PlatformEventLoopProxy { return p }
func (p fakeProxy) SendEvent(event any) error         { return p.l.push(tao.EventUser{Event: event}) }

// loopMonitor 0 is 1920x1080 at the origin and 1 is 3840x2160 at its right, with a scale factor of 2.
type loopMonitor struct{ n int32 }

func (m loopMonitor) String() string       { return "monitor " + strconv.Itoa(int(m.n)) }
func (m loopMonitor) Name() (string, bool) { return m.String(), m.n == 0 }
func (m loopMonitor) Size() dpi.PhysicalSize {
	return dpi.PhysicalSize{Width: 1920 << m.n, Height: 1080 << m.n}
}
func (m loopMonitor) Position() dpi.PhysicalPosition { return dpi.PhysicalPosition{X: 1920 * m.n} }
func (m loopMonitor) ScaleFactor() float64           { return float64(1 + m.n) }
func (m loopMonitor) VideoModes() []tao.VideoMode    { return nil }
func (m loopMonitor) Equal(o tao.PlatformMonitorHandle) bool {
	return m == o
}
func (m loopMonitor) Compare(o tao.PlatformMonitorHandle) int {
	return cmp.Compare(m.n, o.(loopMonitor).n)
}

type fakeID int

func (i fakeID) Equal(o tao.PlatformWindowId) bool  { return i == o }
func (i fakeID) Compare(o tao.PlatformWindowId) int { return cmp.Compare(i, o.(fakeID)) }
func (i fakeID) String() string                     { return strconv.Itoa(int(i)) }

type fakeIcons struct{ s *fakeSystem }

func (f fakeIcons) IconFromRGBA(rgba []byte, width, height uint32) (tao.PlatformIcon, tao.BadIcon) {
	if _, err := tao.NewRgbaIconFromRGBA(rgba, width, height); err != nil {
		return nil, err
	}
	f.s.add("icon new")
	return fakeIcon{f.s}, nil
}

type fakeIcon struct{ s *fakeSystem }

func (fakeIcon) String() string { return "icon" }
func (i fakeIcon) Close()       { i.s.add("icon close") }

type fakeWindows struct{ s *fakeSystem }

func (f fakeWindows) NewWindow(_ tao.PlatformEventLoopWindowTarget, a tao.WindowAttributes, p tao.PlatformSpecificWindowBuilderAttributes) (tao.PlatformWindow, error) {
	if f.s.windowErr != nil {
		return nil, f.s.windowErr
	}
	w := &loopWindow{s: f.s, id: len(f.s.windows) + 100, attributes: a, platform: p.(PlatformAttributes), size: dpi.PhysicalSize{Width: 800, Height: 600}, scale: 2}
	if a.InnerSize != nil {
		w.size, _ = a.InnerSize.ToPhysicalU32(w.scale)
	}
	f.s.windows = append(f.s.windows, w)
	f.s.add("window %d new", w.id)
	return w, nil
}

// loopWindow embeds the interface so that a method that is missing here panics.
type loopWindow struct {
	tao.PlatformWindow
	s          *fakeSystem
	id         int
	attributes tao.WindowAttributes
	platform   PlatformAttributes
	size       dpi.PhysicalSize
	scale      float64
	disabled   bool
	redraws    int
	closes     int
	focused    bool
	minimized  bool
	fullscreen *tao.Fullscreen
	theme      *tao.Theme
	closed     bool
}

func (w *loopWindow) set(what string, value any) { w.s.add("window %d %s %v", w.id, what, value) }

// event queues an event of the window.
func (w *loopWindow) event(e tao.WindowEvent) {
	_ = w.s.loop.push(tao.EventWindow{WindowId: tao.NewWindowId(fakeID(w.id)), Event: e})
}

func (w *loopWindow) Close() {
	w.closed = true
	w.closes++
	w.set("close", "")
	w.event(tao.WindowEventDestroyed{})
}

func (w *loopWindow) Id() tao.PlatformWindowId { return fakeID(w.id) }
func (w *loopWindow) ScaleFactor() float64     { return w.scale }
func (w *loopWindow) RequestRedraw()           { w.redraws++ }
func (w *loopWindow) InnerPosition() (dpi.PhysicalPosition, error) {
	return dpi.PhysicalPosition{X: 1, Y: 2}, nil
}
func (w *loopWindow) OuterPosition() (dpi.PhysicalPosition, error) {
	return dpi.PhysicalPosition{}, fmt.Errorf("no outer position")
}
func (w *loopWindow) SetOuterPosition(p dpi.Position) { w.set("outer position", p) }
func (w *loopWindow) InnerSize() dpi.PhysicalSize     { return w.size }
func (w *loopWindow) SetInnerSize(size dpi.Size)      { w.set("inner size", size) }
func (w *loopWindow) OuterSize() dpi.PhysicalSize {
	return dpi.PhysicalSize{Width: w.size.Width + 2, Height: w.size.Height + 30}
}
func (w *loopWindow) SetMinInnerSize(size dpi.Size) { w.set("min size", size) }
func (w *loopWindow) SetMaxInnerSize(size dpi.Size) { w.set("max size", size) }
func (w *loopWindow) SetInnerSizeConstraints(c tao.WindowSizeConstraints) {
	w.set("constraints", fmt.Sprint(c.MinWidth, c.MinHeight, c.MaxWidth, c.MaxHeight))
}
func (w *loopWindow) SetTitle(title string) { w.attributes.Title = title; w.set("title", title) }
func (w *loopWindow) Title() string         { return w.attributes.Title }
func (w *loopWindow) SetVisible(b bool)     { w.attributes.Visible = b; w.set("visible", b) }
func (w *loopWindow) SetFocus()             { w.set("focus", "") }
func (w *loopWindow) SetFocusable(b bool)   { w.set("focusable", b) }
func (w *loopWindow) IsFocused() bool       { return w.focused }
func (w *loopWindow) IsAlwaysOnTop() bool   { return w.attributes.AlwaysOnTop }
func (w *loopWindow) SetResizable(b bool)   { w.attributes.Resizable = b; w.set("resizable", b) }
func (w *loopWindow) SetMinimizable(b bool) { w.set("minimizable", b) }
func (w *loopWindow) SetMaximizable(b bool) { w.set("maximizable", b) }
func (w *loopWindow) SetClosable(b bool)    { w.set("closable", b) }
func (w *loopWindow) SetMinimized(b bool)   { w.minimized = b; w.set("minimized", b) }
func (w *loopWindow) SetMaximized(b bool)   { w.attributes.Maximized = b; w.set("maximized", b) }
func (w *loopWindow) IsMaximized() bool     { return w.attributes.Maximized }
func (w *loopWindow) IsMinimized() bool     { return w.minimized }
func (w *loopWindow) IsVisible() bool       { return w.attributes.Visible }
func (w *loopWindow) IsResizable() bool     { return w.attributes.Resizable }
func (w *loopWindow) IsMinimizable() bool   { return w.attributes.Minimizable }
func (w *loopWindow) IsMaximizable() bool   { return w.attributes.Maximizable }
func (w *loopWindow) IsClosable() bool      { return w.attributes.Closable }
func (w *loopWindow) IsDecorated() bool     { return w.attributes.Decorations }
func (w *loopWindow) SetFullscreen(f *tao.Fullscreen) error {
	w.fullscreen = f
	switch {
	case f == nil:
		w.set("fullscreen", "off")
	case f.Monitor == nil:
		w.set("fullscreen", "on")
	default:
		w.set("fullscreen", f.Monitor)
	}
	return nil
}
func (w *loopWindow) Fullscreen() *tao.Fullscreen { return w.fullscreen }
func (w *loopWindow) SetDecorations(b bool) {
	w.attributes.Decorations = b
	w.set("decorations", b)
}
func (w *loopWindow) SetAlwaysOnBottom(b bool)     { w.set("always on bottom", b) }
func (w *loopWindow) SetAlwaysOnTop(b bool)        { w.set("always on top", b) }
func (w *loopWindow) SetWindowIcon(icon *tao.Icon) { w.set("icon", icon) }
func (w *loopWindow) SetProgressBar(p tao.ProgressBarState) {
	state, progress := "-", "-"
	if p.State != nil {
		state = fmt.Sprint(int(*p.State))
	}
	if p.Progress != nil {
		progress = fmt.Sprint(*p.Progress)
	}
	w.set("progress", state+" "+progress+" "+str(p.DesktopFilename))
}
func (w *loopWindow) RequestUserAttention(t *tao.UserAttentionType) {
	if t == nil {
		w.set("attention", "none")
	} else {
		w.set("attention", int(*t))
	}
}
func (w *loopWindow) Theme() tao.Theme {
	if w.theme != nil {
		return *w.theme
	}
	return tao.ThemeLight
}
func (w *loopWindow) SetTheme(t *tao.Theme)            { w.theme = t; w.set("theme", taoTheme(t)) }
func (w *loopWindow) SetContentProtection(b bool)      { w.set("content protection", b) }
func (w *loopWindow) SetVisibleOnAllWorkspaces(b bool) { w.set("all workspaces", b) }
func (w *loopWindow) SetBackgroundColor(c *tao.RGBA) {
	if c == nil {
		w.set("background", "none")
	} else {
		w.set("background", *c)
	}
}
func (w *loopWindow) SetCursorIcon(c tao.CursorIcon) { w.set("cursor", int(c)) }
func (w *loopWindow) SetCursorPosition(p dpi.Position) tao.ExternalError {
	w.set("cursor position", p)
	return nil
}
func (w *loopWindow) SetCursorGrab(b bool) tao.ExternalError {
	w.set("cursor grab", b)
	return nil
}
func (w *loopWindow) SetCursorVisible(b bool) { w.set("cursor visible", b) }
func (w *loopWindow) DragWindow() tao.ExternalError {
	w.set("drag", "")
	return nil
}
func (w *loopWindow) DragResizeWindow(d tao.ResizeDirection) tao.ExternalError {
	w.set("resize drag", int(d))
	return nil
}
func (w *loopWindow) SetIgnoreCursorEvents(b bool) tao.ExternalError {
	w.set("ignore cursor", b)
	return nil
}
func (w *loopWindow) CurrentMonitor() (tao.MonitorHandle, bool) {
	return tao.NewMonitorHandle(loopMonitor{1}), true
}
func (w *loopWindow) MonitorFromPoint(x, _ float64) (tao.MonitorHandle, bool) {
	return tao.NewMonitorHandle(loopMonitor{0}), x < 1920
}
func (w *loopWindow) AvailableMonitors() []tao.PlatformMonitorHandle {
	return w.s.loop.AvailableMonitors()
}
func (w *loopWindow) PrimaryMonitor() (tao.MonitorHandle, bool) { return w.s.loop.PrimaryMonitor() }

type fakeContexts struct{ s *fakeSystem }

type fakeContext struct {
	s    *fakeSystem
	name string
}

func (f fakeContexts) New(dir *string) wry.WebContextImpl {
	f.s.add("context new %s", str(dir))
	return fakeContext{f.s, str(dir)}
}
func (f fakeContexts) NewEphemeral() wry.WebContextImpl { return fakeContext{f.s, "ephemeral"} }
func (c fakeContext) SetAllowsAutomation(b bool)        { c.s.add("context %s automation %t", c.name, b) }

type fakeWebviews struct{ s *fakeSystem }

func (f fakeWebviews) WebViewVersion() (string, error) { return "1", f.s.versionErr }

func (f fakeWebviews) make(how string, parent any, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	id := ""
	if a.ID != nil {
		id = *a.ID
	}
	f.s.add("webview %s new %s in %d", id, how, parent.(*loopWindow).id)
	if f.s.webviewErr != nil {
		return nil, f.s.webviewErr
	}
	v := &fakeWebview{s: f.s, id: id, attributes: a, platform: p, bounds: a.Bounds}
	f.s.webviews = append(f.s.webviews, v)
	return v, nil
}

func (f fakeWebviews) New(w wry.HasWindowHandle, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	h, _ := w.WindowHandle()
	return f.make("content", h, a, p)
}
func (f fakeWebviews) NewAsChild(w wry.HasWindowHandle, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	h, _ := w.WindowHandle()
	return f.make("child", h, a, p)
}
func (f fakeWebviews) NewGTK(widget any, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return f.make("gtk", widget, a, p)
}
func (f fakeWebviews) FetchDataStoreIdentifiers(cb func([][16]byte)) error {
	cb([][16]byte{{7}})
	return nil
}
func (f fakeWebviews) RemoveDataStore(id [16]byte, cb func(error)) {
	if id[0] == 7 {
		cb(nil)
	} else {
		cb(fmt.Errorf("not found"))
	}
}

type fakeWebview struct {
	wry.InnerWebView
	s                   *fakeSystem
	id                  string
	attributes          *wry.WebViewAttributes
	platform            *wry.PlatformSpecificWebViewAttributes
	bounds              *wry.Rect
	devtools, closed    bool
	closes              int
	gotFocus, lostFocus func()
	fullscreenChanged   func(bool)
}

func (v *fakeWebview) do(what string, value any) error {
	v.s.add("webview %s %s %v", v.id, what, value)
	return nil
}

func (v *fakeWebview) ID() string           { return v.id }
func (v *fakeWebview) URL() (string, error) { return "https://example.com/", nil }
func (v *fakeWebview) Eval(js string, callback func(string)) error {
	_ = v.do("eval", js)
	if callback != nil {
		callback("result")
	}
	return nil
}
func (v *fakeWebview) Print() error { return v.do("print", "") }
func (v *fakeWebview) CookiesForURL(url string) ([]wry.Cookie, error) {
	return nil, v.do("cookies for", url)
}
func (v *fakeWebview) Cookies() ([]wry.Cookie, error)      { return nil, fmt.Errorf("no cookies") }
func (v *fakeWebview) SetCookie(*wry.Cookie) error         { return v.do("set cookie", "") }
func (v *fakeWebview) DeleteCookie(*wry.Cookie) error      { return v.do("delete cookie", "") }
func (v *fakeWebview) OpenDevtools()                       { v.devtools = true }
func (v *fakeWebview) CloseDevtools()                      { v.devtools = false }
func (v *fakeWebview) IsDevtoolsOpen() bool                { return v.devtools }
func (v *fakeWebview) Zoom(f float64) error                { return v.do("zoom", f) }
func (v *fakeWebview) SetBackgroundColor(c wry.RGBA) error { return v.do("background", c) }
func (v *fakeWebview) LoadURL(url string) error            { return v.do("load", url) }
func (v *fakeWebview) Reload() error                       { return v.do("reload", "") }
func (v *fakeWebview) ClearAllBrowsingData() error         { return v.do("clear data", "") }
func (v *fakeWebview) SetVisible(b bool) error             { return v.do("visible", b) }
func (v *fakeWebview) Focus() error                        { return v.do("focus", "") }
func (v *fakeWebview) Bounds() (wry.Rect, error) {
	if v.bounds == nil {
		return wry.DefaultRect(), nil
	}
	return *v.bounds, nil
}
func (v *fakeWebview) SetBounds(b wry.Rect) error {
	v.bounds = &b
	return v.do("bounds", b)
}
func (v *fakeWebview) Close() error {
	v.closed = true
	v.closes++
	return v.do("close", "")
}

// wantTail compares the end of the log.
func (s *fakeSystem) wantTail(t *testing.T, want ...string) {
	t.Helper()
	if got := s.take(); len(got) < len(want) || !slices.Equal(got[len(got)-len(want):], want) {
		t.Errorf("got %q, want the end %q", got, want)
	}
}
