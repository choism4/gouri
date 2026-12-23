// Tests written for the Go translation; upstream has none for these files.

package windows

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao"
)

const (
	testWindow  HWND   = 0x100
	retainMsg   uint32 = 0xC001
	leftMonitor        = MonitorHandle(1)
	sideMonitor        = MonitorHandle(2)
)

var monitors = map[MonitorHandle]RECT{
	leftMonitor: {0, 0, 1920, 1080},
	sideMonitor: {1920, 0, 5760, 2160},
}

// fakeUser32 records calls and answers the messages Windows would send back.
type fakeUser32 struct {
	win       *Window
	calls     []string
	rect      RECT
	placement WINDOWPLACEMENT
	iconic    bool
	active    HWND
	clip      RECT
	changeRes int32
}

func install(t *testing.T) *fakeUser32 {
	t.Helper()
	f := &fakeUser32{rect: RECT{100, 100, 900, 700}, clip: RECT{0, 0, 5760, 2160}}
	old := sys
	sys = f
	cursorHidden.Store(false)
	t.Cleanup(func() { sys = old })
	return f
}

func (f *fakeUser32) log(format string, args ...any) {
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
}

func (f *fakeUser32) take() []string {
	c := f.calls
	f.calls = nil
	return c
}

func (f *fakeUser32) ChangeDisplaySettingsEx(name []uint16, mode *DEVMODEW, _ uint32) int32 {
	f.log("ChangeDisplaySettingsEx(name=%d, mode=%v)", len(name), mode != nil)
	return f.changeRes
}
func (f *fakeUser32) ClientToScreen(_ HWND, p POINT) (POINT, bool) {
	return POINT{p.X + f.rect.Left, p.Y + f.rect.Top}, true
}
func (f *fakeUser32) ClipCursor(r *RECT) bool {
	if r == nil {
		f.log("ClipCursor(nil)")
		f.clip = getDesktopRect()
	} else {
		f.log("ClipCursor(%v)", *r)
		f.clip = *r
	}
	return true
}
func (f *fakeUser32) EnableMenuItem(_ uintptr, _, flags uint32) { f.log("EnableClose(%v)", flags == 0) }
func (f *fakeUser32) GetActiveWindow() HWND                     { return f.active }
func (f *fakeUser32) GetClientRect(HWND) (RECT, bool) {
	return RECT{0, 0, f.rect.Right - f.rect.Left, f.rect.Bottom - f.rect.Top}, true
}
func (f *fakeUser32) GetClipCursor() (RECT, bool) { return f.clip, true }
func (f *fakeUser32) GetMonitorInfo(m MonitorHandle) (MONITORINFOEXW, bool) {
	r, ok := monitors[m]
	info := MONITORINFOEXW{RcMonitor: r}
	copy(info.SzDevice[:], []uint16{'D', uint16('0' + m)})
	return info, ok
}
func (f *fakeUser32) GetSystemMenu(HWND) uintptr { return 7 }
func (f *fakeUser32) GetSystemMetrics(i int32) int32 {
	return map[int32]int32{SM_CXVIRTUALSCREEN: 5760, SM_CYVIRTUALSCREEN: 2160}[i]
}
func (f *fakeUser32) GetWindowPlacement(HWND) (WINDOWPLACEMENT, bool) { return f.placement, true }
func (f *fakeUser32) GetWindowRect(HWND) (RECT, bool)                 { return f.rect, true }
func (f *fakeUser32) InvalidateRgn(HWND)                              {}
func (f *fakeUser32) IsIconic(HWND) bool                              { return f.iconic }
func (f *fakeUser32) MonitorFromRect(r RECT, _ uint32) MonitorHandle {
	for m, mr := range monitors {
		if r.Left >= mr.Left && r.Left < mr.Right {
			return m
		}
	}
	return 0
}
func (f *fakeUser32) MonitorFromWindow(HWND, uint32) MonitorHandle {
	return f.MonitorFromRect(f.rect, 0)
}
func (f *fakeUser32) PeekMessageNoRemove()                {}
func (f *fakeUser32) RegisterWindowMessage(string) uint32 { return retainMsg }
func (f *fakeUser32) SendMessage(_ HWND, msg uint32, wParam, _ uintptr) {
	if msg == retainMsg {
		f.log("Retain(%d)", wParam)
		f.win.OnSetRetainStateOnSize(wParam)
	}
}
func (f *fakeUser32) SetWindowLong(_ HWND, index int32, v uint32) {
	f.log("%s(%#x)", map[int32]string{GWL_STYLE: "Style", GWL_EXSTYLE: "ExStyle"}[index], v)
}
func (f *fakeUser32) SetWindowPlacement(_ HWND, p WINDOWPLACEMENT) {
	f.log("SetWindowPlacement(show=%d)", p.ShowCmd)
	if p.ShowCmd == uint32(SW_MAXIMIZE) {
		f.win.OnSize(SIZE_MAXIMIZED)
	} else {
		f.win.OnSize(0)
	}
}
func (f *fakeUser32) SetWindowPos(_, after HWND, x, y, cx, cy int32, flags uint32) {
	p := WINDOWPOS{HwndInsertAfter: after, X: x, Y: y, Cx: cx, Cy: cy, Flags: flags}
	f.win.OnWindowPosChanging(&p)
	switch {
	case flags&SWP_FRAMECHANGED != 0:
		f.log("FrameChanged(activate=%v)", flags&SWP_NOACTIVATE == 0)
		// Windows sends WM_SIZE for the new client area. It must not reset MAXIMIZED.
		f.win.OnSize(0)
	case flags&SWP_NOZORDER == 0:
		f.log("ZOrder(%d)", int(p.HwndInsertAfter))
	default:
		f.rect = RECT{p.X, p.Y, p.X + p.Cx, p.Y + p.Cy}
		f.log("Bounds(%d,%d %dx%d)", p.X, p.Y, p.Cx, p.Cy)
	}
}
func (f *fakeUser32) ShowCursor(show bool) { f.log("ShowCursor(%v)", show) }
func (f *fakeUser32) ShowWindow(_ HWND, cmd int32) {
	name := map[int32]string{SW_HIDE: "Hide", SW_MAXIMIZE: "Maximize", SW_SHOWNOACTIVATE: "ShowNoActivate", SW_SHOW: "Show", SW_MINIMIZE: "Minimize", SW_RESTORE: "Restore"}[cmd]
	f.log("%s", name)
	switch cmd {
	case SW_MAXIMIZE:
		f.win.OnSize(SIZE_MAXIMIZED)
	case SW_MINIMIZE:
		f.iconic = true
		f.win.OnSize(1) // SIZE_MINIMIZED
	case SW_RESTORE:
		f.iconic = false
		f.win.OnSize(0)
	}
}

const (
	normalFlags = MarkerDecorations | Resizable | Minimizable | Maximizable | Closable | Focusable | OnTaskbar
	normalStyle = WS_OVERLAPPEDWINDOW | WS_CLIPSIBLINGS
	normalEx    = WS_EX_WINDOWEDGE | WS_EX_ACCEPTFILES | WS_EX_APPWINDOW
)

func newTestWindow(t *testing.T, flags WindowFlags) (*Window, *fakeUser32) {
	t.Helper()
	f := install(t)
	hooks := Hooks{
		ExecuteInThread:       func(fn func()) { fn() },
		TaskbarMarkFullscreen: func(_ HWND, on bool) { f.log("Taskbar(%v)", on) },
	}
	w := NewWindow(testWindow, flags, WS_CLIPCHILDREN, hooks, func(w *Window) { f.win = w })
	return w, f
}

func wantCalls(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got  %s\n want %s", what, strings.Join(got, " "), strings.Join(want, " "))
	}
}

func style(s uint32) string { return fmt.Sprintf("Style(%#x)", s|WS_CLIPCHILDREN) }
func ex(s uint32) string    { return fmt.Sprintf("ExStyle(%#x)", s) }

func TestToWindowStyles(t *testing.T) {
	for _, tc := range []struct {
		name      string
		flags     WindowFlags
		style, ex uint32
	}{
		{"normal", normalFlags, normalStyle, normalEx},
		{"undecorated keeps caption for snap and animations", normalFlags &^ MarkerDecorations, normalStyle, normalEx},
		{"undecorated child has no caption", (normalFlags | Child) &^ (MarkerDecorations | OnTaskbar), (normalStyle | WS_CHILD) &^ WS_CAPTION, WS_EX_ACCEPTFILES},
		{"visible maximized", normalFlags | Visible | Maximized, normalStyle | WS_VISIBLE | WS_MAXIMIZE, normalEx},
		{"borderless fullscreen", normalFlags | Visible | MarkerBorderlessFullscreen, WS_CLIPSIBLINGS | WS_VISIBLE, normalEx},
		{"not focusable, click through", (normalFlags | IgnoreCursorEvent) &^ Focusable, normalStyle, normalEx | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT | WS_EX_LAYERED},
		{"right to left, on top, no bitmap", normalFlags | RightToLeftLayout | AlwaysOnTop | NoBackBuffer, normalStyle, normalEx | WS_EX_LAYOUTRTL | WS_EX_RTLREADING | WS_EX_RIGHT | WS_EX_TOPMOST | WS_EX_NOREDIRECTIONBITMAP},
	} {
		if s, e := tc.flags.ToWindowStyles(); s != tc.style || e != tc.ex {
			t.Errorf("%s: %#x, %#x; want %#x, %#x", tc.name, s, e, tc.style, tc.ex)
		}
	}
	if s, _ := (normalFlags &^ MarkerDecorations).ToAdjustedWindowStyles(); s&(WS_CAPTION|WS_THICKFRAME) != 0 {
		t.Errorf("adjusted undecorated style keeps the frame: %#x", s)
	}
}

func TestCreateThenShow(t *testing.T) {
	w, f := newTestWindow(t, normalFlags)
	wantCalls(t, "create hidden", f.take(), "EnableClose(true)", "Hide", "Retain(1)", style(normalStyle), ex(normalEx), "FrameChanged(activate=false)", "Retain(0)")

	// WS_VISIBLE is left out so that the final ShowWindow has an effect.
	w.SetVisible(true)
	wantCalls(t, "show", f.take(), "EnableClose(true)", "Retain(1)", style(normalStyle), ex(normalEx), "FrameChanged(activate=false)", "Retain(0)", "Show")

	w.SetVisible(true)
	wantCalls(t, "show again", f.take())
}

func TestShowWithoutFocus(t *testing.T) {
	w, f := newTestWindow(t, normalFlags|MarkerDontFocus)
	f.take()
	w.SetVisible(true)
	if c := f.take(); c[len(c)-1] != "ShowNoActivate" {
		t.Errorf("last call = %s, want ShowNoActivate", c[len(c)-1])
	}
}

func TestFullscreenOnMaximizedWindowRestoresPlacement(t *testing.T) {
	w, f := newTestWindow(t, normalFlags)
	w.SetVisible(true)
	w.SetMaximized(true)
	if !w.IsMaximized() {
		t.Fatal("not maximized")
	}
	f.placement = WINDOWPLACEMENT{ShowCmd: uint32(SW_MAXIMIZE)}
	f.take()

	if err := w.SetFullscreen(&Fullscreen{}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, "enter", f.take(), "Maximize", "EnableClose(true)", "Retain(1)",
		style(WS_CLIPSIBLINGS|WS_VISIBLE|WS_MAXIMIZE), ex(normalEx), "FrameChanged(activate=true)", "Retain(0)", "Show",
		"Bounds(0,0 1920x1080)", "Taskbar(true)")
	if fs := w.Fullscreen(); fs == nil || fs.Monitor != leftMonitor {
		t.Errorf("fullscreen = %+v, want borderless on the current monitor", fs)
	}

	// Asking again for "the current monitor" is a no-op.
	if err := w.SetFullscreen(&Fullscreen{}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, "enter again", f.take())

	// A frame change made while fullscreen must not bring the frame back yet.
	w.SetResizable(false)
	for _, c := range f.take() {
		if strings.HasPrefix(c, "Style(") && c != style(WS_CLIPSIBLINGS|WS_VISIBLE|WS_MAXIMIZE) {
			t.Errorf("style changed while fullscreen: %s", c)
		}
	}

	if err := w.SetFullscreen(nil); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, "leave", f.take(), "Maximize", "EnableClose(true)", "Retain(1)",
		style((normalStyle&^WS_THICKFRAME)|WS_VISIBLE|WS_MAXIMIZE), ex(normalEx), "FrameChanged(activate=false)", "Retain(0)", "Show",
		fmt.Sprintf("SetWindowPlacement(show=%d)", SW_MAXIMIZE), "Taskbar(false)")
	if w.Fullscreen() != nil || !w.IsMaximized() {
		t.Errorf("after leaving: fullscreen %v, maximized %v; want none, true", w.Fullscreen(), w.IsMaximized())
	}
}

func TestFullscreenFollowsMonitor(t *testing.T) {
	w, f := newTestWindow(t, normalFlags|Visible)
	if err := w.SetFullscreen(&Fullscreen{Monitor: sideMonitor}); err != nil {
		t.Fatal(err)
	}
	if want := monitors[sideMonitor]; f.rect != want {
		t.Errorf("bounds = %v, want %v", f.rect, want)
	}

	// The system moves the window to the other monitor: the size follows.
	p := WINDOWPOS{X: 0, Y: 0, Flags: SWP_NOSIZE}
	w.OnWindowPosChanging(&p)
	if p.Cx != 1920 || p.Cy != 1080 || w.Fullscreen().Monitor != leftMonitor {
		t.Errorf("after move: %dx%d on %d, want 1920x1080 on %d", p.Cx, p.Cy, w.Fullscreen().Monitor, leftMonitor)
	}
}

func TestExclusiveFullscreen(t *testing.T) {
	w, f := newTestWindow(t, normalFlags|Visible)
	f.take()
	mode := &VideoMode{Size: tao.PhysicalSize{Width: 1920, Height: 1080}, Monitor: leftMonitor}

	f.changeRes = -2
	if err := w.SetFullscreen(&Fullscreen{Exclusive: mode}); err == nil {
		t.Fatal("no error for a refused display mode")
	}
	wantCalls(t, "refused", f.take(), "ChangeDisplaySettingsEx(name=3, mode=true)")
	if w.Fullscreen() != nil {
		t.Error("a refused display mode left the window marked fullscreen")
	}

	f.changeRes = DISP_CHANGE_SUCCESSFUL
	if err := w.SetFullscreen(&Fullscreen{Exclusive: mode}); err != nil {
		t.Fatal(err)
	}
	if c := f.take(); c[1] != "ZOrder(-1)" {
		t.Errorf("exclusive fullscreen is not topmost: %v", c)
	}
	if err := w.SetFullscreen(nil); err != nil {
		t.Fatal(err)
	}
	if c := f.take(); c[0] != "ChangeDisplaySettingsEx(name=0, mode=false)" || c[1] != "ZOrder(-2)" {
		t.Errorf("leaving exclusive fullscreen: %v", c)
	}
}

func TestMinimize(t *testing.T) {
	w, f := newTestWindow(t, normalFlags|Visible)
	f.take()
	w.SetMinimized(true)
	// Only MINIMIZED changed, so the style is not rewritten.
	wantCalls(t, "minimize", f.take(), "Minimize", "EnableClose(true)", "Show")
	w.SetMinimized(false)
	wantCalls(t, "restore", f.take(), "Restore", "EnableClose(true)", "Show")
}

func TestAlwaysOnBottom(t *testing.T) {
	w, f := newTestWindow(t, normalFlags|Visible)
	f.take()
	w.SetAlwaysOnBottom(true)
	if c := f.take(); c[0] != "ZOrder(1)" {
		t.Errorf("first call = %s, want ZOrder(1)", c[0])
	}
	p := WINDOWPOS{Flags: SWP_NOMOVE | SWP_NOSIZE}
	w.OnWindowPosChanging(&p)
	if p.HwndInsertAfter != HWND_BOTTOM {
		t.Errorf("insert after = %#x, want HWND_BOTTOM", p.HwndInsertAfter)
	}
}

func TestSysCommand(t *testing.T) {
	w, _ := newTestWindow(t, normalFlags|Visible)
	w.OnSysCommand(SC_MINIMIZE)
	if !w.State().WindowFlags().Contains(Minimized) {
		t.Error("SC_MINIMIZE did not set MINIMIZED")
	}
	w.OnSysCommand(SC_RESTORE)
	if w.State().WindowFlags().Contains(Minimized) {
		t.Error("SC_RESTORE did not clear MINIMIZED")
	}
	if w.OnSysCommand(SC_SCREENSAVE) {
		t.Error("screen saver blocked without fullscreen")
	}
	_ = w.SetFullscreen(&Fullscreen{})
	if !w.OnSysCommand(SC_SCREENSAVE) {
		t.Error("screen saver not blocked in fullscreen")
	}
}

func TestActiveFocusNeedsBoth(t *testing.T) {
	var s WindowState
	if s.SetActive(true) || !s.SetFocused(true) || !s.HasActiveFocus() || !s.SetActive(false) || s.SetFocused(false) {
		t.Error("active focus must change exactly when both states become or stop being true")
	}
}

func TestCursorFlags(t *testing.T) {
	f := install(t)
	f.active = testWindow
	var m MouseProperties
	set := func(flag CursorFlags, v bool) {
		t.Helper()
		if err := m.SetCursorFlags(testWindow, func(c *CursorFlags) { c.Set(flag, v) }); err != nil {
			t.Fatal(err)
		}
	}
	set(CursorGrabbed, true)
	wantCalls(t, "grab", f.take(), "ClipCursor({100 100 900 700})")
	set(CursorHidden, true)
	wantCalls(t, "hide outside the window", f.take())
	set(CursorInWindow, true)
	wantCalls(t, "enter", f.take(), "ShowCursor(false)")
	set(CursorGrabbed, false)
	wantCalls(t, "release", f.take(), "ClipCursor(nil)")
	set(CursorInWindow, false)
	wantCalls(t, "leave", f.take(), "ShowCursor(true)")
}

func TestStructSizes(t *testing.T) {
	for name, s := range map[string][2]uintptr{
		"WINDOWPLACEMENT": {unsafe.Sizeof(WINDOWPLACEMENT{}), 44},
		"WINDOWPOS":       {unsafe.Sizeof(WINDOWPOS{}), 2*unsafe.Sizeof(uintptr(0)) + 24},
		"MONITORINFOEXW":  {unsafe.Sizeof(MONITORINFOEXW{}), 104},
		"DEVMODEW":        {unsafe.Sizeof(DEVMODEW{}), 220},
	} {
		if s[0] != s[1] {
			t.Errorf("sizeof %s = %d, want %d", name, s[0], s[1])
		}
	}
}
