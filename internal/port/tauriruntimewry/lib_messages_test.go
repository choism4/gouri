// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauriruntimewry

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
)

func ptr[T any](v T) *T { return &v }

// openWindow makes a runtime with one window, whose webview is its content, and empties the log.
func openWindow(t *testing.T, s *fakeSystem) (*Wry, tauriruntime.DetachedWindow) {
	t.Helper()
	r := newRuntime(t, s)
	w, err := r.CreateWindow(pendingWindow(t, s, "main", true), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	s.take()
	return r, w
}

// turn runs one iteration of the loop. The runtime itself does not do that on mobile. Except on macOS
// each iteration begins with another RunEventReady, which TestReadyOfEveryIteration checks and which is
// left out here.
func turn(t *testing.T, r *Wry, s *fakeSystem) {
	t.Helper()
	before := s.take()
	run(t, r, s)
	log := slices.DeleteFunc(s.take(), func(line string) bool { return line == readyLine })
	s.mu.Lock()
	s.log = append(before, log...)
	s.mu.Unlock()
}

const readyLine = "event tauriruntime.RunEventReady{}"

func run(t *testing.T, r *Wry, s *fakeSystem) {
	t.Helper()
	if !s.os.desktop() {
		s.loop.run(r.context.eventHandler(s.logged(nil), true))
		return
	}
	if err := r.RunIteration(s.logged(func(tauriruntime.RunEvent) {})); err != nil {
		t.Fatal(err)
	}
}

// tao resets its runner after each run on every system but macOS, so the application gets Init again.
func TestReadyOfEveryIteration(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r, _ := openWindow(t, s)
		run(t, r, s)
		if !slices.Contains(s.take(), readyLine) {
			t.Error("the first iteration is not ready")
		}
		run(t, r, s)
		if again := slices.Contains(s.take(), readyLine); again != (s.os != OSMacOS) {
			t.Errorf("ready again: %t", again)
		}
	})
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestWindowSetters(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	dark := tauriutils.ThemeDark
	icon := tauriruntime.Icon{RGBA: make([]byte, 4), Width: 1, Height: 1}
	type d = tauriruntime.WindowDispatch
	all := func(lines ...string) map[OS][]string {
		return map[OS][]string{OSMacOS: lines, OSWindows: lines, OSLinux: lines, OSIOS: lines, OSAndroid: lines}
	}
	for _, c := range []struct {
		call func(d) error
		want map[OS][]string
	}{
		{func(w d) error { return w.Center() }, all("center true")},
		{func(w d) error { return w.RequestUserAttention(nil) }, all("attention none")},
		{func(w d) error { return w.RequestUserAttention(ptr(tauriruntime.UserAttentionTypeInformational)) },
			all(fmt.Sprintf("attention %d", tao.UserAttentionTypeInformational))},
		{func(w d) error { return w.SetResizable(false) }, all("resizable false")},
		{func(w d) error { return w.SetEnabled(false) }, all("enabled false")},
		{func(w d) error { return w.SetMaximizable(false) }, all("maximizable false")},
		{func(w d) error { return w.SetMinimizable(false) }, all("minimizable false")},
		{func(w d) error { return w.SetClosable(false) }, all("closable false")},
		{func(w d) error { return w.SetTitle("t") }, all("title t")},
		{func(w d) error { return w.Maximize() }, all("maximized true")},
		{func(w d) error { return w.Unmaximize() }, all("maximized false")},
		{func(w d) error { return w.Minimize() }, all("minimized true")},
		{func(w d) error { return w.Unminimize() }, all("minimized false")},
		{func(w d) error { return w.Show() }, all("visible true")},
		{func(w d) error { return w.Hide() }, all("visible false")},
		{func(w d) error { return w.SetDecorations(false) }, all("decorations false")},
		{func(w d) error { return w.SetShadow(true) },
			map[OS][]string{OSMacOS: {"shadow true"}, OSWindows: {"shadow true"}}},
		{func(w d) error { return w.SetAlwaysOnBottom(true) }, all("always on bottom true")},
		{func(w d) error { return w.SetAlwaysOnTop(true) }, all("always on top true")},
		{func(w d) error { return w.SetVisibleOnAllWorkspaces(true) }, all("all workspaces true")},
		{func(w d) error { return w.SetContentProtected(true) }, all("content protection true")},
		{func(w d) error { return w.SetSize(dpi.LogicalSize{Width: 1, Height: 2}) }, all("inner size {1 2}")},
		{func(w d) error { return w.SetMinSize(nil) }, all("min size <nil>")},
		{func(w d) error { return w.SetMaxSize(dpi.PhysicalSize{Width: 3, Height: 4}) }, all("max size {3 4}")},
		{func(w d) error {
			return w.SetSizeConstraints(tauriruntime.WindowSizeConstraints{MaxHeight: dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 9}}})
		}, all("constraints <nil> <nil> <nil> {{9}}")},
		{func(w d) error { return w.SetPosition(dpi.PhysicalPosition{X: 5, Y: 6}) }, all("outer position {5 6}")},
		{func(w d) error { return w.SetFullscreen(true) }, all("fullscreen on")},
		{func(w d) error { return w.SetFullscreen(false) }, all("fullscreen off")},
		{func(w d) error { return w.SetFullscreenOnMonitor(dpi.PhysicalPositionF64{X: 1919.6}) },
			all("fullscreen " + fmt.Sprint(ptr(tao.NewMonitorHandle(loopMonitor{1}))))},
		{func(w d) error { return w.SetFullscreenOnMonitor(dpi.PhysicalPositionF64{X: 5000}) }, // not logical
			all("fullscreen " + fmt.Sprint(ptr(tao.NewMonitorHandle(loopMonitor{1}))))},
		{func(w d) error { return w.SetFullscreenOnMonitor(dpi.PhysicalPositionF64{X: -1}) }, all()},
		{func(w d) error { return w.SetSimpleFullscreen(true) }, map[OS][]string{OSMacOS: {"simple fullscreen true"}}},
		{func(w d) error { return w.SetFocus() }, all("focus ")},
		{func(w d) error { return w.SetFocusable(false) }, all("focusable false")},
		{func(w d) error { return w.SetSkipTaskbar(true) },
			map[OS][]string{OSWindows: {"skip taskbar true"}, OSLinux: {"skip taskbar true"}}},
		{func(w d) error { return w.SetCursorGrab(true) }, all("cursor grab true")},
		{func(w d) error { return w.SetCursorVisible(false) }, all("cursor visible false")},
		{func(w d) error { return w.SetCursorIcon(tauriruntime.CursorIconRowResize) }, all(fmt.Sprintf("cursor %d", tao.CursorIconRowResize))},
		{func(w d) error { return w.SetCursorPosition(dpi.LogicalPosition{X: 1, Y: 2}) }, all("cursor position {1 2}")},
		{func(w d) error { return w.SetIgnoreCursorEvents(true) }, all("ignore cursor true")},
		{func(w d) error { return w.StartDragging() }, all("drag ")},
		{func(w d) error { return w.StartResizeDragging(tauriruntime.ResizeDirectionSouthWest) },
			all(fmt.Sprintf("resize drag %d", tao.ResizeDirectionSouthWest))},
		{func(w d) error { return w.SetBadgeCount(ptr(int64(1<<40)), ptr("app.desktop")) }, map[OS][]string{
			OSMacOS: {"badge label 1099511627776"}, OSLinux: {"badge count 1099511627776 app.desktop"}, OSIOS: {"badge count 2147483647 -"}}},
		{func(w d) error { return w.SetBadgeCount(ptr(int64(-1<<40)), nil) }, map[OS][]string{
			OSMacOS: {"badge label -1099511627776"}, OSLinux: {"badge count -1099511627776 -"}, OSIOS: {"badge count -2147483648 -"}}},
		{func(w d) error { return w.SetBadgeCount(nil, nil) }, map[OS][]string{
			OSMacOS: {"badge label -"}, OSLinux: {"badge count none -"}, OSIOS: {"badge count 0 -"}}},
		{func(w d) error { return w.SetBadgeLabel(ptr("b")) }, map[OS][]string{OSMacOS: {"badge label b"}}},
		{func(w d) error { return w.SetOverlayIcon(nil) }, map[OS][]string{OSWindows: {"overlay icon false"}}},
		{func(w d) error {
			return w.SetProgressBar(tauriruntime.ProgressBarState{Status: ptr(tauriruntime.ProgressBarStatusPaused), Progress: ptr(uint64(40)), DesktopFilename: ptr("x")})
		}, all(fmt.Sprintf("progress %d 40 x", tao.ProgressStatePaused))},
		{func(w d) error { return w.SetTitleBarStyle(tauriutils.TitleBarStyleTransparent) },
			map[OS][]string{OSMacOS: {"titlebar transparent true", "fullsize content false"}}},
		{func(w d) error { return w.SetTrafficLightPosition(dpi.LogicalPosition{X: 7}) },
			map[OS][]string{OSMacOS: {"traffic light inset {7 0}"}}},
		{func(w d) error { return w.SetTheme(&dark) }, all("theme dark")},
		{func(w d) error { return w.SetBackgroundColor(&tauriutils.Color{R: 1, G: 2, B: 3, A: 4}) }, all("background {1 2 3 4}")},
		{func(w d) error { return w.SetBackgroundColor(nil) }, all("background none")},
	} {
		for os := OSMacOS; os <= OSAndroid; os++ {
			s := newFakeSystem(os)
			_, w := openWindow(t, s)
			if err := c.call(w.Dispatcher); err != nil {
				t.Errorf("%d: %v", os, err)
			}
			var want []string
			for _, line := range c.want[os] {
				want = append(want, "window 100 "+line)
			}
			s.want(t, want...)
		}
	}

	// The runtime gives back its reference to the icon.
	s := newFakeSystem(OSWindows)
	_, w := openWindow(t, s)
	if err := errors.Join(w.Dispatcher.SetIcon(icon), w.Dispatcher.SetOverlayIcon(&icon)); err != nil {
		t.Error(err)
	}
	s.want(t, "icon new", "window 100 icon icon", "icon close", "icon new", "window 100 overlay icon true", "icon close")
	var invalid tauriruntime.InvalidIconError
	if err := w.Dispatcher.SetIcon(tauriruntime.Icon{RGBA: make([]byte, 3)}); !errors.As(err, &invalid) {
		t.Error(err)
	}
}

// get turns a getter into its answer or its error.
func get[T any](v T, err error) any {
	if err != nil {
		return err
	}
	return v
}

func TestWindowGetters(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		s.stay = true
		r, w := openWindow(t, s)
		d := w.Dispatcher
		inner := dpi.PhysicalSize{Width: 800, Height: 600}
		if s.os == OSMacOS { // that of the webview
			inner = dpi.PhysicalSize{Width: 222, Height: 444}
		}
		m0 := tauriruntime.Monitor{Name: ptr("monitor 0"), Size: dpi.PhysicalSize{Width: 1920, Height: 1080}, ScaleFactor: 1,
			WorkArea: PhysicalRect{Position: dpi.PhysicalPosition{Y: 40}, Size: dpi.PhysicalSize{Width: 1920, Height: 1040}}}
		m1 := tauriruntime.Monitor{Position: dpi.PhysicalPosition{X: 1920}, Size: dpi.PhysicalSize{Width: 3840, Height: 2160}, ScaleFactor: 2,
			WorkArea: PhysicalRect{Position: dpi.PhysicalPosition{X: 1920, Y: 40}, Size: dpi.PhysicalSize{Width: 3840, Height: 2120}}}
		only := func(os OS, v any) any {
			if s.os == os {
				return v
			}
			return tauriruntime.UnsupportedError{}
		}
		check := func() {
			for i, c := range []struct{ got, want any }{
				{get(d.ScaleFactor()), 2.0},
				{get(d.InnerPosition()), dpi.PhysicalPosition{X: 1, Y: 2}},
				{get(d.OuterPosition()), tauriruntime.FailedToSendMessageError{}},
				{get(d.InnerSize()), inner},
				{get(d.OuterSize()), dpi.PhysicalSize{Width: 802, Height: 630}},
				{get(d.IsFullscreen()), false},
				{get(d.IsMinimized()), false},
				{get(d.IsMaximized()), false},
				{get(d.IsFocused()), false},
				{get(d.IsDecorated()), true},
				{get(d.IsResizable()), true},
				{get(d.IsMaximizable()), true},
				{get(d.IsMinimizable()), true},
				{get(d.IsClosable()), true},
				{get(d.IsVisible()), true},
				{get(d.IsEnabled()), true},
				{get(d.IsAlwaysOnTop()), false},
				{get(d.Title()), "Tauri App"},
				{get(d.CurrentMonitor()), &m1},
				{get(d.PrimaryMonitor()), &m0},
				{get(d.MonitorFromPoint(1, 1)), &m0},
				{get(d.MonitorFromPoint(1920, 1)), (*tauriruntime.Monitor)(nil)},
				{get(d.AvailableMonitors()), []tauriruntime.Monitor{m0, m1}},
				{get(d.Theme()), tauriutils.ThemeLight},
				{get(d.WindowHandle()), s.windows[0]},
				{get(d.GTKWindow()), only(OSLinux, s.windows[0])},
				{get(d.DefaultVBox()), only(OSLinux, s.windows[0])},
				{get(d.ActivityName()), only(OSAndroid, "activity")},
				{get(d.SceneIdentifier()), only(OSIOS, "scene")},
				{get(r.Handle().PrimaryMonitor()), &m0},
				{get(r.Handle().MonitorFromPoint(1, 1)), &m0},
				{get(r.Handle().AvailableMonitors()), []tauriruntime.Monitor{m0, m1}},
				{get(r.Handle().CursorPosition()), dpi.PhysicalPositionF64{X: 5, Y: 6}},
				{get(r.Handle().DisplayHandle()), "display"},
			} {
				if !reflect.DeepEqual(c.got, c.want) {
					t.Errorf("getter %d: %v, want %v", i, c.got, c.want)
				}
			}
		}
		check()
		// The same from another goroutine, while the loop runs.
		if _, err := r.RunReturn(func(event tauriruntime.RunEvent) {
			if _, ok := event.(tauriruntime.RunEventReady); ok {
				go func() {
					check()
					_ = r.Handle().RequestExit(0)
				}()
			}
		}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestWebviewMessages(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r, w := openWindow(t, s)
	d := w.Webview.Webview.Dispatcher
	bounds := tauriruntime.Rect{Position: dpi.PhysicalPosition{X: 2, Y: 4}, Size: dpi.LogicalSize{Width: 10, Height: 20}}
	must := func(errs ...error) {
		t.Helper()
		if err := errors.Join(errs...); err != nil {
			t.Error(err)
		}
	}
	must(d.EvalScript("a"), d.EvalScriptWithCallback("b", func(r string) { s.add("callback %s", r) }),
		d.Navigate(mustURL(t, "https://a.b/c")), d.Reload(), d.Hide(), d.Show(), d.Print(), d.SetFocus(),
		d.SetZoom(1.5), d.SetBackgroundColor(nil), d.SetBackgroundColor(&tauriutils.Color{R: 9}), d.ClearAllBrowsingData(),
		d.SetCookie(tauriruntime.Cookie{}), d.DeleteCookie(tauriruntime.Cookie{}), d.SetBounds(bounds),
		d.WithWebview(func(v any) { s.add("with %s", v.(*fakeWebview).id) }))
	s.want(t, "webview main eval a", "webview main eval b", "callback result",
		"webview main load https://a.b/c", "webview main reload ", "webview main visible false", "webview main visible true",
		"webview main print ", "webview main focus ", "webview main zoom 1.5",
		"webview main background {255 255 255 255}", "webview main background {9 0 0 0}", "webview main clear data ",
		"webview main set cookie ", "webview main delete cookie ", "webview main bounds {{2 4} {10 20}}",
		"with main", "release with_webview")
	for i, c := range []struct{ got, want any }{
		{get(d.URL()), "https://example.com/"},
		{get(d.Bounds()), bounds},
		{get(d.Position()), dpi.PhysicalPosition{X: 2, Y: 4}},
		{get(d.Size()), dpi.PhysicalSize{Width: 20, Height: 40}},
		{get(d.Cookies()), tauriruntime.FailedToSendMessageError{}},
		{get(d.IsDevtoolsOpen()), tauriruntime.UnsupportedError{}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("getter %d: %v, want %v", i, c.got, c.want)
		}
	}
	must(d.SetSize(dpi.PhysicalSize{Width: 6, Height: 8}), d.SetPosition(dpi.LogicalPosition{X: 1, Y: 1}))
	s.want(t, "webview main bounds {{2 4} {6 8}}", "webview main bounds {{1 1} {6 8}}")
	if _, err := d.CookiesForURL(mustURL(t, "https://a.b/")); err != nil {
		t.Error(err)
	}
	s.want(t, "webview main cookies for https://a.b/")

	// A close counts at once on the main thread.
	must(d.Close())
	s.want(t, "webview main close ")
	if _, err := d.URL(); err != (tauriruntime.FailedToReceiveMessageError{}) {
		t.Error(err)
	}
	must(d.Reload())
	s.want(t)
	if n := len(r.context.mainThread.WebContext.contexts); n != 0 {
		t.Errorf("%d web contexts are left", n)
	}
}

func TestMultiwebviewFirstViewIsAChild(t *testing.T) {
	guitest.Headless(t, "fakeSystem with no native windows")
	for _, os := range []OS{OSWindows, OSMacOS, OSLinux} {
		s := newFakeSystem(os)
		r := newRuntime(t, s)
		p := pendingWindow(t, s, "main", true)
		p.Multiwebview = true
		_, err := r.CreateWindow(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		log := s.take()
		kind := "child"
		if os == OSLinux {
			kind = "gtk"
		}
		if !slices.Contains(log, "webview main new "+kind+" in 100") || slices.Contains(log, "resize attach webview main") {
			t.Fatalf("initial child %v: %v", os, log)
		}
		v := s.webviews[0]
		if v.bounds == nil || v.bounds.Size != (wry.PhysicalSize{Width: 800, Height: 600}) {
			t.Fatalf("initial bounds on %v: %v", os, v.bounds)
		}
		s.windows[0].event(tao.WindowEventResized{Size: dpi.PhysicalSize{Width: 600, Height: 400}})
		turn(t, r, s)
		if v.bounds.Size != (wry.LogicalSize{Width: 300, Height: 200}) {
			t.Errorf("resized on %v at 2x: %v", os, v.bounds)
		}
		r.Close()
	}
}

// A webview that is a child resizes with its window if it was told to, and its events are its own.
func TestChildWebview(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSWindows)
	r, w := openWindow(t, s)
	p := pendingWebview(t, "child")
	p.WebviewAttributes.Bounds = &tauriruntime.Rect{Position: dpi.PhysicalPosition{X: 400}, Size: dpi.PhysicalSize{Width: 200, Height: 300}}
	p.WebviewAttributes = p.WebviewAttributes.WithAutoResize()
	child, err := r.CreateWebview(w.ID, p)
	if err != nil {
		t.Fatal(err)
	}
	child.Dispatcher.OnWebviewEvent(func(e tauriruntime.WebviewEvent) { s.add("webview listener %v", e) })
	s.want(t, "webview child new child in 100")
	w.Dispatcher.OnWindowEvent(func(tauriruntime.WindowEvent) { s.add("window listener") })
	turn(t, r, s)
	s.take()

	window, view := s.windows[0], s.webviews[1]
	window.size = dpi.PhysicalSize{Width: 1000, Height: 1000}
	window.event(tao.WindowEventResized{Size: dpi.PhysicalSize{Width: 1600, Height: 1200}})
	view.attributes.DragDropHandler(wry.DragDropOver{Position: [2]int32{3, 4}})
	s.webviews[0].attributes.DragDropHandler(wry.DragDropDrop{Paths: []string{"f"}, Position: [2]int32{5, 6}})
	turn(t, r, s)
	s.want(t,
		"event main tauriruntime.WindowEventResized{{1000 1000}}", "window listener",
		"webview child bounds {{400 0} {200 300}}",
		"event tauriruntime.RunEventWebviewEvent{child {{{3 4}}}}", "webview listener {{{3 4}}}",
		"event main tauriruntime.WindowEventDragDrop{{[f] {5 6}}}", "window listener",
		"event tauriruntime.RunEventExit{}")

	if err := child.Dispatcher.SetAutoResize(false); err != nil {
		t.Error(err)
	}
	window.event(tao.WindowEventResized{Size: dpi.PhysicalSize{Width: 1, Height: 1}})
	turn(t, r, s)
	s.want(t, "event main tauriruntime.WindowEventResized{{1000 1000}}", "window listener", "event tauriruntime.RunEventExit{}")

	// The rates follow the webview when it is moved.
	if err := errors.Join(child.Dispatcher.SetAutoResize(true), child.Dispatcher.SetSize(dpi.PhysicalSize{Width: 500, Height: 500}),
		child.Dispatcher.SetPosition(dpi.PhysicalPosition{X: 100, Y: 250})); err != nil {
		t.Error(err)
	}
	s.take()
	window.event(tao.WindowEventResized{Size: dpi.PhysicalSize{Width: 400, Height: 400}})
	turn(t, r, s)
	s.want(t, "event main tauriruntime.WindowEventResized{{1000 1000}}", "window listener",
		"webview child bounds {{20 50} {100 100}}", "event tauriruntime.RunEventExit{}")
}

func TestReparent(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r, a := openWindow(t, s)
	b, err := r.CreateWindow(pendingWindow(t, s, "b", false), nil)
	if err != nil {
		t.Fatal(err)
	}
	s.take()
	d := a.Webview.Webview.Dispatcher
	if err := d.Reparent(b.ID); err != nil {
		t.Fatal(err)
	}
	s.want(t, "webview main reparent to 101")
	if err := d.Reload(); err != nil { // the dispatcher follows
		t.Error(err)
	}
	s.want(t, "webview main reload ")

	// If it fails, the webview is lost.
	if err := d.Reparent(77); err != (tauriruntime.FailedToReceiveMessageError{}) {
		t.Error(err)
	}
	s.want(t, "webview main close ")
	if err := d.Reparent(a.ID); err != (tauriruntime.FailedToSendMessageError{}) {
		t.Error(err)
	}

	c, err := r.CreateWebview(a.ID, pendingWebview(t, "c"))
	if err != nil {
		t.Fatal(err)
	}
	s.take()
	s.reparentErr = errors.New("no")
	if err := c.Dispatcher.Reparent(b.ID); err != (tauriruntime.FailedToSendMessageError{}) {
		t.Error(err)
	}
	s.want(t, "webview c reparent to 101", "webview c close ")

	// The system closes the target while it moves the webview.
	c, err = r.CreateWebview(a.ID, pendingWebview(t, "c2"))
	if err != nil {
		t.Fatal(err)
	}
	s.take()
	s.reparentErr = nil
	s.onCall = func(call string) {
		if call == "webview c2 reparent to 101" {
			onWindowClose(b.ID, r.context.mainThread.windows)
		}
	}
	if err := c.Dispatcher.Reparent(b.ID); err != (tauriruntime.FailedToSendMessageError{}) {
		t.Error(err)
	}
	s.want(t, "webview c2 reparent to 101", "window 101 close ", "webview c2 close ")

	// Not on mobile, as upstream.
	s = newFakeSystem(OSIOS)
	_, a = openWindow(t, s)
	if err := a.Webview.Webview.Dispatcher.Reparent(a.ID); err != (tauriruntime.FailedToReceiveMessageError{}) {
		t.Error(err)
	}
	s.want(t)
}

// Two goroutines reparent a webview at the same time while its handlers use the window ID.
func TestReparentOffTheMainThread(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	s.stay = true
	r, a := openWindow(t, s)
	b, err := r.CreateWindow(pendingWindow(t, s, "b", false), nil)
	if err != nil {
		t.Fatal(err)
	}
	d := a.Webview.Webview.Dispatcher
	s.onCall = func(string) { _ = d.OnWebviewEvent(nil) }
	done := make(chan error, 2)
	if _, err := r.RunReturn(func(event tauriruntime.RunEvent) {
		if _, ok := event.(tauriruntime.RunEventReady); ok {
			go func() {
				go func() { done <- d.Reparent(b.ID) }()
				err := d.Reparent(a.ID)
				done <- errors.Join(err, <-done)
				_ = r.Handle().RequestExit(0)
			}()
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestFocusOnWindows(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSWindows)
	r, w := openWindow(t, s)
	isFocused := func(want bool) {
		t.Helper()
		if got, err := w.Dispatcher.IsFocused(); got != want || err != nil {
			t.Errorf("IsFocused %t, %v", got, err)
		}
	}
	step := func(want ...string) {
		t.Helper()
		turn(t, r, s)
		s.want(t, append(want, "event tauriruntime.RunEventExit{}")...)
	}
	turn(t, r, s)
	s.take()
	window, a := s.windows[0], s.webviews[0]
	gained, lost := "event main tauriruntime.WindowEventFocused{true}", "event main tauriruntime.WindowEventFocused{false}"

	// With one webview its listeners report the focus, and the window does not.
	window.event(tao.WindowEventFocused{Focused: true})
	step()
	a.gotFocus()
	a.gotFocus()
	step(gained)
	window.event(tao.WindowEventFocused{Focused: false})
	a.lostFocus()
	a.lostFocus()
	step(lost)
	isFocused(false) // that is what the window says

	if _, err := r.CreateWebview(w.ID, pendingWebview(t, "child")); err != nil {
		t.Fatal(err)
	}
	s.take()
	b := s.webviews[1]
	b.gotFocus()
	step(gained)
	isFocused(true)
	// From one webview to the other: the new one gets the focus first.
	a.gotFocus()
	b.lostFocus()
	step()
	a.lostFocus()
	step(lost)
	isFocused(false)
	window.event(tao.WindowEventFocused{Focused: false})
	step()
	// The window itself gets the focus, and the runtime gives it to the last webview.
	window.event(tao.WindowEventFocused{Focused: true})
	window.event(tao.WindowEventFocused{Focused: true})
	step("webview main focus ", gained)
	a.gotFocus()
	step()
	isFocused(true)

	// A window without a webview reports its own focus.
	if _, err := r.CreateWindow(pendingWindow(t, s, "raw", false), nil); err != nil {
		t.Fatal(err)
	}
	s.take()
	s.windows[1].event(tao.WindowEventFocused{Focused: false})
	step("event raw tauriruntime.WindowEventFocused{false}")

	// A page in fullscreen makes the window fullscreen.
	a.fullscreenChanged(true)
	step("window 100 fullscreen on")
	// The webviews follow the theme.
	window.event(tao.WindowEventThemeChanged{Theme: tao.ThemeDark})
	step("event main tauriruntime.WindowEventThemeChanged{dark}",
		fmt.Sprintf("webview main theme %d", wry.ThemeDark), fmt.Sprintf("webview child theme %d", wry.ThemeDark))
}

func TestWindowEvents(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r, _ := openWindow(t, s)
		turn(t, r, s)
		s.take()
		window := s.windows[0]
		size := dpi.PhysicalSize{Width: 7, Height: 8}
		window.event(tao.WindowEventMoved{Position: dpi.PhysicalPosition{X: 1, Y: 2}})
		window.event(tao.WindowEventScaleFactorChanged{ScaleFactor: 3, NewInnerSize: &size})
		window.event(tao.WindowEventSuspended{})
		window.event(tao.WindowEventResumed{})
		window.event(tao.WindowEventCursorLeft{})
		_ = s.loop.push(tao.EventWindow{WindowId: tao.NewWindowId(fakeID(5)), Event: tao.WindowEventFocused{}}) // unknown
		_ = s.loop.push(tao.EventNewEvents{Cause: tao.StartCausePoll{}})
		_ = s.loop.push(tao.EventReopen{HasVisibleWindows: true})
		_ = r.CreateProxy().SendEvent("mine")
		_ = s.loop.push(tao.EventUser{Event: "not ours"})
		turn(t, r, s)
		want := []string{"event main tauriruntime.WindowEventMoved{{1 2}}", "event main tauriruntime.WindowEventScaleFactorChanged{3 {7 8}}"}
		if !s.os.desktop() {
			want = append(want, "event main tauriruntime.WindowEventSuspended{}", "event main tauriruntime.WindowEventResumed{}")
		}
		want = append(want, "event tauriruntime.RunEventResumed{}")
		if s.os == OSMacOS {
			want = append(want, "event tauriruntime.RunEventReopen{true}")
		}
		s.want(t, append(want, "event tauriruntime.RunEventUserEvent{mine}", "event tauriruntime.RunEventExit{}")...)
	})
}

// A transparent window on Windows is drawn, and lets go of its surface when it closes.
func TestTransparentWindow(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSWindows)
	r := newRuntime(t, s)
	p, err := tauriruntime.NewPendingWindow(newWindowBuilder(s).Transparent(true).BackgroundColor(tauriutils.Color{A: 1}), "main")
	if err != nil {
		t.Fatal(err)
	}
	s.take()
	w, err := r.CreateWindow(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.loop.push(tao.EventRedrawRequested{WindowId: tao.NewWindowId(fakeID(100))})
	_ = w.Dispatcher.Destroy()
	run(t, r, s)
	s.want(t, "window 100 new", "surface new", "surface draw true", "event tauriruntime.RunEventReady{}", "surface draw true",
		"surface close", "window 100 close ", "event main tauriruntime.WindowEventDestroyed{}", "event ExitRequested none",
		"event tauriruntime.RunEventExit{}")
	r.Close()
}

func TestUndecoratedResizing(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSWindows)
	s.resize = fakeResize{s}
	r := newRuntime(t, s)
	p := pendingWindow(t, s, "main", true)
	p.WindowBuilder = p.WindowBuilder.Decorations(false)
	s.take()
	w, err := r.CreateWindow(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := w.Dispatcher
	if err := errors.Join(d.SetResizable(false), d.SetDecorations(true), d.SetResizable(true), d.SetDecorations(false), d.SetShadow(true)); err != nil {
		t.Error(err)
	}
	s.want(t, "window 100 new", "context new -", "context - automation false", "webview main new content in 100", "resize attach",
		"window 100 resizable false", "resize detach", "window 100 decorations true", "resize detach",
		"window 100 resizable true", "window 100 decorations false", "resize attach", "window 100 shadow true", "resize drag region true")
	// A window that cannot be resized gets no handler, nor does a child webview or a window with decorations.
	if err := errors.Join(d.SetResizable(false), d.SetDecorations(false)); err != nil {
		t.Error(err)
	}
	if _, err := r.CreateWebview(w.ID, pendingWebview(t, "child")); err != nil {
		t.Error(err)
	}
	if _, err := r.CreateWindow(pendingWindow(t, s, "decorated", true), nil); err != nil {
		t.Error(err)
	}
	if log := s.take(); slices.Contains(log, "resize attach") {
		t.Error(log)
	}
	r.Close()

	s = newFakeSystem(OSLinux)
	s.resize = fakeResize{s}
	r, _ = openWindow(t, s)
	if _, err := r.CreateWindow(pendingWindow(t, s, "x", true), nil); err != nil {
		t.Fatal(err)
	}
	if log := s.take(); log[len(log)-1] != "resize attach webview x" {
		t.Error(log)
	}
	if _, err := r.CreateWebview(1, pendingWebview(t, "child")); err != nil {
		t.Error(err)
	}
	if log := s.take(); slices.Contains(log, "resize attach webview child") {
		t.Error(log)
	}
	r.Close()
}

func TestRawWindow(t *testing.T) {
	s := newFakeSystem(OSMacOS)
	r := newRuntime(t, s)
	h := r.Handle().(WryHandle)
	weak, err := h.CreateTaoWindow(func() (string, TaoWindowBuilder) {
		b := NewTaoWindowBuilder()
		icon, err := taoIcon(s, tauriruntime.Icon{RGBA: make([]byte, 4), Width: 1, Height: 1})
		if err != nil {
			t.Error(err)
		}
		b.WindowBuilder = b.WithTitle("raw").WithWindowIcon(&icon)
		return "raw", b
	})
	if err != nil {
		t.Fatal(err)
	}
	if log := s.take(); !slices.Contains(log, "icon close") {
		t.Errorf("the icon is not released: %q", log)
	}
	window, release := weak.Upgrade()
	if window == nil || window.Title() != "raw" {
		t.Fatal("no window")
	}
	if id, ok := h.WindowID(window.Id()); id != 0 || !ok {
		t.Errorf("%d, %t", id, ok)
	}
	if _, ok := h.WindowID(tao.NewWindowId(fakeID(1))); ok {
		t.Error("an unknown window")
	}
	s.take()
	onWindowClose(0, r.context.mainThread.windows)
	s.want(t) // the reference keeps the window open
	release()
	release()
	s.want(t, "window 100 close ")
	if window, _ := weak.Upgrade(); window != nil {
		t.Error("the window is gone")
	}
	s.windowErr = errors.New("no")
	if _, err := h.CreateTaoWindow(func() (string, TaoWindowBuilder) { return "", NewTaoWindowBuilder() }); err != (tauriruntime.CreateWindowError{}) {
		t.Error(err)
	}
	r.Close()
}

func TestApplicationMessages(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	onEverySystem(t, func(t *testing.T, s *fakeSystem) {
		r, _ := openWindow(t, s)
		h := r.Handle()
		dark := tauriutils.ThemeDark
		if err := errors.Join(h.SetActivationPolicy(tauriruntime.ActivationPolicyAccessory), h.SetDockVisibility(true), h.Show(), h.Hide()); err != nil {
			t.Error(err)
		}
		r.SetActivationPolicy(tauriruntime.ActivationPolicyProhibited)
		r.SetActivateIgnoringOtherApps(true)
		r.SetDockVisibility(false)
		r.Show()
		r.Hide()
		mac := []string{"activation policy at runtime 1", "dock true", "show application", "hide application",
			"activation policy 2", "ignore other apps true", "dock at launch false", "show application", "hide application"}
		if s.os != OSMacOS {
			mac = nil
		}
		s.want(t, mac...)

		h.SetTheme(&dark)
		h.SetDeviceEventFilter(tauriruntime.DeviceEventFilterNever)
		want := []string{"loop theme dark", fmt.Sprintf("device filter %d", tao.DeviceEventFilterNever)}
		if s.os == OSMacOS { // each window has to know it there
			want = []string{want[0], "window 100 theme dark", want[1]}
		}
		s.want(t, want...)

		fetch := h.FetchDataStoreIdentifiers(func(ids [][16]byte) { s.add("stores %d", len(ids)) })
		remove := h.RemoveDataStore([16]byte{8}, func(err error) { s.add("removed %v", err) })
		if s.os == OSMacOS || s.os == OSIOS {
			if fetch != nil || remove != nil {
				t.Error(fetch, remove)
			}
			s.want(t, "stores 1", "removed failed to remove data store")
		} else if unsupported := (tauriruntime.UnsupportedError{}); fetch != unsupported || remove != unsupported {
			t.Error(fetch, remove)
		}

		class, err := h.FindClass(nil, nil, "c")
		h.RunOnAndroidContext(func(env, _, _ any) { s.add("context %v", env) })
		if s.os == OSAndroid {
			if class != "c" || err != nil {
				t.Error(class, err)
			}
			s.want(t, "context env")
		} else {
			if err != (tauriruntime.UnsupportedError{}) {
				t.Error(err)
			}
			s.want(t)
		}
	})
}

func TestIpcHandlerFollowsTheWebview(t *testing.T) {
	guitest.Headless(t, "a runtime on fakeSystem, which has no windows")
	s := newFakeSystem(OSMacOS)
	r := newRuntime(t, s)
	defer r.Close()
	p := pendingWindow(t, s, "main", true)
	p.Webview.IpcHandler = func(webview tauriruntime.DetachedWebview, request http.Request[string]) {
		s.add("ipc %s %s", webview.Label, request.Body)
		if err := webview.Dispatcher.EvalScript("answer"); err != nil {
			t.Error(err)
		}
	}
	if _, err := r.CreateWindow(p, nil); err != nil {
		t.Fatal(err)
	}
	s.take()
	req := http.NewRequest("hello")
	req.Extensions.Insert(wry.RequestSender{ThisWebView: true, MainFrame: true, URL: "tauri://localhost/"})
	s.webviews[0].attributes.IPCHandler(req)
	s.want(t, "ipc main hello", "webview main eval answer")
}
