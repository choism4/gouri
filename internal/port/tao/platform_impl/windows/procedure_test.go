// Tests written for the Go translation; upstream has none for its window procedure.

package windows

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// createWindow is CreateWindow by another name: internal/guitest demands an opt-in for tests
// that call something of that name, since it opens a window on the desktop. Here it either
// talks to a fake or makes a window that is never shown.
var createWindow = CreateWindow

// procFake is a loopFake with windows that belong to PublicWindowCallback. It records the
// calls and the events of the window in one list.
type procFake struct {
	*loopFake
	kbd  *stubKbdSys
	loop *EventLoop

	params    *InitData
	noParams  bool
	nextHWND  HWND
	live      map[HWND]bool
	during    func(call string) // what the application or Windows does in a call
	onEvent   func(event string, e tao.Event)
	style     uint32
	build     uint32
	maximized bool
	noDPI     bool
	noClient  bool
	noCursor  bool
	settings  map[uint32]uint32
	light     bool // the setting of the user
	autoHide  uint32
	monitorAt func(RECT) MonitorHandle

	oleResult, registerResult uint32
	target                    *FileDropHandler
	files                     []string
	hdropResult               uint32
	media                     int // the media that are not released
	generation                int // of windows, for a handle that is used again

	touches      []TOUCHINPUT
	noFrames     bool
	pointers     []POINTER_INFO
	pointerFail  int // which GetPointerFrameInfoHistory fails, counted from 1
	pointerCalls int
	noDevice     bool
	pressure     uint32
	noScreen     bool
	noOrigin     bool  // ClientToScreen fails
	noAdjust     bool  // AdjustWindowRectEx fails
	turnPaints   int   // paints asked for the window of the event loop
	pos          POINT // the cursor
}

func installProcFake(t *testing.T) *procFake {
	t.Helper()
	f := &procFake{
		loopFake: installLoopFake(t),
		kbd:      installStubKbd(t, &stubKbdSys{}),
		nextHWND: testWindow,
		live:     map[HWND]bool{},
		build:    22621,
		light:    true,
		settings: map[uint32]uint32{SPI_GETWHEELSCROLLLINES: 5, SPI_GETWHEELSCROLLCHARS: 2, SPI_GETDRAGFULLWINDOWS: 1},
	}
	f.rect, f.clip = RECT{100, 100, 900, 700}, RECT{0, 0, 5760, 2160}
	sys = f // the clean-up of loopFake puts the old one back
	cursorHidden.Store(false)
	clear(windowDatas)
	f.loop = newLoop(t, f.loopFake)
	f.loop.target.runner.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) {
		name := describe(e)
		f.record("%s", name)
		if f.onEvent != nil {
			f.onEvent(name, e)
		}
	})
	f.loop.target.runner.poll()
	f.take()
	return f
}

// describe shows what is in the event of a window.
func describe(e tao.Event) string {
	w, ok := e.(tao.EventWindow)
	if !ok {
		return "* " + eventName(e)
	}
	name := "* " + strings.TrimPrefix(fmt.Sprintf("%T", w.Event), "tao.WindowEvent")
	if hwndOf(w.WindowId) != testWindow {
		name = fmt.Sprintf("%#x ", hwndOf(w.WindowId)) + name
	}
	switch e := w.Event.(type) {
	case tao.WindowEventMoved:
		return fmt.Sprintf("%s(%d,%d)", name, e.Position.X, e.Position.Y)
	case tao.WindowEventResized:
		return fmt.Sprintf("%s(%dx%d)", name, e.Size.Width, e.Size.Height)
	case tao.WindowEventFocused:
		return fmt.Sprintf("%s(%v)", name, e.Focused)
	case tao.WindowEventModifiersChanged:
		return fmt.Sprintf("%s(%#x)", name, uint32(e.Modifiers))
	case tao.WindowEventCursorMoved:
		return fmt.Sprintf("%s(%v,%v mods %#x)", name, e.Position.X, e.Position.Y, uint32(e.Modifiers))
	case tao.WindowEventMouseWheel:
		d := e.Delta.(tao.MouseScrollDeltaLineDelta)
		return fmt.Sprintf("%s(%v,%v phase %d mods %#x)", name, d.X, d.Y, e.Phase, uint32(e.Modifiers))
	case tao.WindowEventMouseInput:
		return fmt.Sprintf("%s(%s pressed=%v mods %#x)", name, strings.TrimPrefix(fmt.Sprintf("%T%v", e.Button, e.Button), "tao.MouseButton"), e.State == tao.ElementStatePressed, uint32(e.Modifiers))
	case tao.WindowEventTouch:
		return fmt.Sprintf("%s(%d phase %d at %.2f,%.2f force %v)", name, e.Touch.Id, e.Touch.Phase, e.Touch.Location.X, e.Touch.Location.Y, e.Touch.Force)
	case tao.WindowEventKeyboardInput:
		return fmt.Sprintf("%s(synthetic=%v pressed=%v)", name, e.IsSynthetic, e.Event.State == tao.ElementStatePressed)
	case tao.WindowEventReceivedImeText:
		return fmt.Sprintf("%s(%s)", name, e.Text)
	case tao.WindowEventScaleFactorChanged:
		return fmt.Sprintf("%s(%v %dx%d)", name, e.ScaleFactor, e.NewInnerSize.Width, e.NewInnerSize.Height)
	case tao.WindowEventThemeChanged:
		return fmt.Sprintf("%s(%v)", name, e.Theme)
	case tao.WindowEventHoveredFile:
		return fmt.Sprintf("%s(%s)", name, e.Path)
	case tao.WindowEventDroppedFile:
		return fmt.Sprintf("%s(%s)", name, e.Path)
	}
	return name
}

// call records a call, checks that its window exists and lets something else happen in it.
func (f *procFake) call(h HWND, format string, args ...any) {
	name := fmt.Sprintf(format, args...)
	f.record("%s", name)
	if h != 0 && h != loopWindow && !f.live[h] {
		f.t.Errorf("%s for window %#x, which is gone", name, h)
	}
	if f.during != nil {
		f.during(name)
	}
}

func (f *procFake) PublicWindowProc() uintptr { return 0x5678 }
func (f *procFake) CreateParams(l uintptr) *InitData {
	if l != 0xC5 || f.noParams {
		return nil
	}
	return f.params
}

// send is SendMessage or DispatchMessage for a message to the window.
func (f *procFake) send(msg uint32, w, l uintptr) uintptr {
	return PublicWindowCallback(testWindow, msg, w, l)
}

func (f *procFake) CreateWindowEx(ex uint32, class, title []uint16, style uint32, x, y, cx, cy int32, p HWND, m HMENU, i HINSTANCE, d *InitData) (HWND, error) {
	if d == nil {
		return f.loopFake.CreateWindowEx(ex, class, title, style, x, y, cx, cy, p, m, i, d)
	}
	h := f.nextHWND
	f.record("CreateWindowEx(%#x)", h)
	if d.Options.WndProc != 0x5678 {
		f.t.Errorf("window procedure %#x", d.Options.WndProc)
	}
	f.params, f.live[h] = d, true
	f.generation++
	generation := f.generation
	f.windows[h] = func(m MSG) { PublicWindowCallback(m.Hwnd, m.Message, m.WParam, m.LParam) }
	defer func() { f.params = nil }()
	if got := PublicWindowCallback(h, 0x24, 0, 0); got != 0xDEF { // the first WM_GETMINMAXINFO
		f.t.Errorf("result %#x before WM_NCCREATE", got)
	}
	created := PublicWindowCallback(h, WM_NCCREATE, 0, 0xC5)
	if !f.live[h] || f.generation != generation {
		return 0, errFake // it ended, and so does CreateWindowEx
	}
	switch created {
	case 0:
		return f.failed(h)
	case ^uintptr(0):
		f.record("NCCREATE failed")
	}
	if PublicWindowCallback(h, WM_CREATE, 0, 0xC5) == ^uintptr(0) {
		return f.failed(h)
	}
	return h, nil
}
func (f *procFake) failed(h HWND) (HWND, error) {
	f.record("creation failed")
	f.end(h)
	return 0, errFake
}

// end is what Windows does to a window that goes away.
func (f *procFake) end(h HWND) {
	PublicWindowCallback(h, WM_DESTROY, 0, 0)
	PublicWindowCallback(h, WM_NCDESTROY, 0, 0)
	delete(f.live, h)
	delete(f.windows, h)
}
func (f *procFake) DestroyWindow(h HWND) bool {
	if h == loopWindow {
		return f.loopFake.DestroyWindow(h)
	}
	f.call(h, "DestroyWindow")
	if f.live[h] {
		f.end(h)
	}
	return true
}

func (f *procFake) DefWindowProc(h HWND, msg uint32, w, _ uintptr) uintptr {
	if msg == WM_NCACTIVATE {
		f.call(h, "DefWindowProc(NCACTIVATE,%d)", w)
	} else {
		f.call(h, "DefWindowProc(%#x)", msg)
	}
	return 0xDEF
}
func (f *procFake) RedrawWindow(h HWND, flags uint32) bool {
	if h == loopWindow {
		f.turnPaints++
	} else {
		f.call(h, "Redraw")
	}
	return true
}
func (f *procFake) SetWindowPos(h, _ HWND, x, y, cx, cy int32, flags uint32) {
	f.call(h, "SetWindowPos(%d,%d %dx%d,%#x)", x, y, cx, cy, flags)
}
func (f *procFake) SetWindowLong(h HWND, i int32, v uint32) {
	if h == loopWindow {
		f.loopFake.SetWindowLong(h, i, v)
	}
}
func (f *procFake) ShowWindow(h HWND, cmd int32)                 { f.call(h, "ShowWindow(%d)", cmd) }
func (f *procFake) SendMessage(h HWND, msg uint32, w, l uintptr) { f.windowMessage(h, msg, w, l) }
func (f *procFake) PostMessage(h HWND, msg uint32, w, l uintptr) bool {
	f.call(h, "PostMessage(%#x,%#x,%#x)", msg, w, l)
	return true
}
func (f *procFake) windowMessage(h HWND, msg uint32, w, l uintptr) {
	if f.live[h] {
		PublicWindowCallback(h, msg, w, l)
	}
}
func (f *procFake) GetWindowLong(HWND, int32) uint32 { return f.style }
func (f *procFake) GetWindowsBuildVersion() uint32   { return f.build }
func (f *procFake) GetDpiForWindow(HWND) (uint32, bool) {
	return 96, !f.noDPI
}
func (f *procFake) HasGetDpiForMonitor() bool { return !f.noDPI }
func (f *procFake) IsProcessDPIAware() bool   { return true }
func (f *procFake) GetDC(HWND) HDC            { return 0 }
func (f *procFake) GetWindowPlacement(HWND) (WINDOWPLACEMENT, bool) {
	p := WINDOWPLACEMENT{ShowCmd: 1}
	if f.maximized {
		p.ShowCmd = uint32(SW_MAXIMIZE)
	}
	return p, true
}
func (f *procFake) GetClientRect(h HWND) (RECT, bool) {
	r, _ := f.fakeUser32.GetClientRect(h)
	return r, !f.noClient
}
func (f *procFake) GetMonitorInfo(m MonitorHandle) (MONITORINFOEXW, bool) {
	info, ok := f.fakeUser32.GetMonitorInfo(m)
	info.RcWork = info.RcMonitor
	info.RcWork.Bottom -= 40
	return info, ok
}
func (f *procFake) MonitorFromRect(r RECT, flags uint32) MonitorHandle {
	if f.monitorAt != nil {
		return f.monitorAt(r)
	}
	return f.fakeUser32.MonitorFromRect(r, flags)
}

// AdjustWindowRectEx adds a frame of 8 and a caption of 31 to windows with one.
func (f *procFake) AdjustWindowRectEx(r RECT, style uint32, _ bool, _ uint32) (RECT, error) {
	if f.noAdjust {
		return RECT{}, errFake
	}
	if style&WS_CAPTION != 0 {
		return RECT{r.Left - 8, r.Top - 31, r.Right + 8, r.Bottom + 8}, nil
	}
	return r, nil
}
func (f *procFake) GetSystemMetricsForDPI(i int32, _ uint32) (int32, bool) {
	return map[int32]int32{SM_CXFRAME: 6, SM_CYFRAME: 5, SM_CXPADDEDBORDER: 0}[i], true
}
func (f *procFake) GetSystemMetrics(i int32) int32 {
	if i == SM_IMMENABLED {
		return int32(f.settings[1000])
	}
	return f.fakeUser32.GetSystemMetrics(i)
}
func (f *procFake) GetCursorPos() (POINT, error) { return f.pos, nil }
func (f *procFake) ClientToScreen(h HWND, p POINT) (POINT, bool) {
	p, _ = f.fakeUser32.ClientToScreen(h, p)
	return p, !f.noOrigin
}
func (f *procFake) SetCapture(h HWND)      { f.call(h, "SetCapture") }
func (f *procFake) ReleaseCapture()        { f.call(0, "ReleaseCapture") }
func (f *procFake) TrackMouseLeave(h HWND) { f.call(h, "TrackMouseLeave") }
func (f *procFake) LoadCursor(name uint16) uintptr {
	if f.noCursor {
		return 0
	}
	return uintptr(name)
}
func (f *procFake) SetCursor(c uintptr) { f.call(0, "SetCursor(%d)", c) }
func (f *procFake) SetCursorPos(x, y int32) error {
	f.call(0, "SetCursorPos(%d,%d)", x, y)
	return f.cursor
}
func (f *procFake) SystemParameter(action uint32) (uint32, bool) {
	v, ok := f.settings[action]
	return v, ok
}
func (f *procFake) ScreenToClient(h HWND, p POINT) (POINT, bool) {
	if !f.live[h] {
		f.t.Error("ScreenToClient for a window that is gone")
	}
	return POINT{p.X - f.rect.Left, p.Y - f.rect.Top}, !f.noScreen
}
func (f *procFake) FlashWindowEx(h HWND, flags, count uint32) {
	f.call(h, "Flash(%#x,%d)", flags, count)
}
func (f *procFake) CreateSolidBrush(c uint32) uintptr { return uintptr(c) }
func (f *procFake) FillRect(dc HDC, r RECT, brush uintptr) {
	f.call(0, "FillRect(%d,%v,%#x)", dc, r, brush)
}
func (f *procFake) DeleteObject(o uintptr) bool     { f.call(0, "DeleteObject(%#x)", o); return true }
func (f *procFake) HasAutoHideBar(edge uint32) bool { return f.autoHide&(1<<edge) != 0 }
func (f *procFake) RegGetCurrentUserDWORD(string, string) (uint32, bool) {
	return uint32(boolArg(f.light)), true
}
func (f *procFake) GetHighContrastFlags() (uint32, bool)     { return 0, true }
func (f *procFake) UxthemeAllowDarkModeForWindow(HWND, bool) {}
func (f *procFake) DwmSetWindowAttributeBool(h HWND, a uint32, v bool) {
	f.call(h, "DarkTitleBar(%v)", v)
}

func (f *procFake) GetTouchInputInfo(h uintptr, in []TOUCHINPUT) bool {
	return h == 0x70 && len(in) == len(f.touches) && copy(in, f.touches) > 0
}
func (f *procFake) CloseTouchInputHandle(h uintptr) { f.call(0, "CloseTouchInputHandle(%#x)", h) }
func (f *procFake) HasPointerFrames() bool          { return !f.noFrames }
func (f *procFake) GetPointerFrameInfoHistory(id uint32, entries, pointers *uint32, infos []POINTER_INFO) bool {
	if f.pointerCalls++; f.pointerCalls == f.pointerFail || id != 0x1234 {
		return false
	}
	*entries, *pointers = 1, uint32(len(f.pointers))
	copy(infos, f.pointers)
	return true
}
func (f *procFake) SkipPointerFrameMessages(id uint32) {
	f.call(0, "SkipPointerFrameMessages(%#x)", id)
}

// GetPointerDeviceRects is a digitizer with 10 units for a pixel of the left monitor.
func (f *procFake) GetPointerDeviceRects(uintptr) (RECT, RECT, bool) {
	return RECT{0, 0, 19200, 10800}, monitors[leftMonitor], !f.noDevice
}
func (f *procFake) GetPointerTouchInfo(uint32) (POINTER_TOUCH_INFO, bool) {
	return POINTER_TOUCH_INFO{Pressure: f.pressure}, f.pressure != 7
}
func (f *procFake) GetPointerPenInfo(uint32) (POINTER_PEN_INFO, bool) {
	return POINTER_PEN_INFO{Pressure: f.pressure / 2}, f.pressure != 7
}
func (f *procFake) ImmSetCompositionWindow(h HIMC, c COMPOSITIONFORM) {
	f.call(0, "Composition(%#x,%+v)", h, c)
}
func (f *procFake) ImmSetCandidateWindow(h HIMC, c CANDIDATEFORM) {
	f.call(0, "Candidate(%#x,%+v)", h, c)
}
func (f *procFake) MapVirtualKey(code, mapType uint32) uint32 { return code<<4 | mapType }
func (f *procFake) ToUnicode(vk, sc uint32, state *[256]byte, buf []uint16, flags uint32) int32 {
	f.call(0, "ToUnicode(%#x,%#x,%v,%d,%d)", vk, sc, *state == [256]byte{}, len(buf), flags)
	return 1
}

func (f *procFake) OleInitialize() uint32 { f.call(0, "OleInitialize"); return f.oleResult }
func (f *procFake) OleUninitialize()      { f.call(0, "OleUninitialize") }
func (f *procFake) RegisterDragDrop(h HWND, d *FileDropHandler) uint32 {
	f.call(h, "RegisterDragDrop")
	f.target = d
	return f.registerResult
}
func (f *procFake) RevokeDragDrop(h HWND) uint32 { f.call(h, "RevokeDragDrop"); return 0 }
func (f *procFake) ReleaseDropTarget(d *FileDropHandler) {
	f.call(0, "ReleaseDropTarget(%v)", d == f.target)
}
func (f *procFake) GetHDrop(o uintptr) (STGMEDIUM, uint32) {
	if o != 0xDA {
		f.t.Errorf("data object %#x", o)
	}
	if int32(f.hdropResult) >= 0 {
		f.media++
	}
	return STGMEDIUM{Tymed: 1, HGlobal: 0xD0, PUnkForRelease: 0xE0}, f.hdropResult
}
func (f *procFake) DragQueryFile(h uintptr, i uint32, buf []uint16) uint32 {
	if h != 0xD0 {
		f.t.Errorf("HDROP %#x", h)
	}
	if i == 0xFFFFFFFF {
		return uint32(len(f.files))
	}
	name := encodeWide(f.files[i])
	if f.files[i] == "?" {
		name[0] = 0xD800
	}
	copy(buf, name)
	return uint32(len(name) - 1)
}
func (f *procFake) ReleaseStgMedium(m *STGMEDIUM) {
	f.media--
	f.call(0, "ReleaseStgMedium(%d,%#x,%#x)", m.Tymed, m.HGlobal, m.PUnkForRelease)
}

// create makes the window of the test, with the calls of its creation left out.
func (f *procFake) create(change func(*tao.WindowAttributes, *PlatformSpecificWindowBuilderAttributes)) *Window {
	f.t.Helper()
	attrs, plAttrs := tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes()
	if change != nil {
		change(&attrs, &plAttrs)
	}
	w, err := createWindow(f.loop.target, attrs, plAttrs, f.hooks())
	if err != nil {
		f.t.Fatal(err)
	}
	f.take()
	return w
}

func (f *procFake) hooks() Hooks {
	return Hooks{SetSkipTaskbar: func(h HWND, skip bool) error { f.call(h, "SetSkipTaskbar(%v)", skip); return nil }}
}

func undecorated(shadow bool) func(*tao.WindowAttributes, *PlatformSpecificWindowBuilderAttributes) {
	return func(a *tao.WindowAttributes, p *PlatformSpecificWindowBuilderAttributes) {
		a.Decorations, p.DecorationShadow = false, shadow
	}
}

// expect sends a message and compares the result and everything that happens.
func (f *procFake) expect(msg uint32, w, l, result uintptr, want ...string) {
	f.t.Helper()
	f.turnPaints = 0
	got := f.send(msg, w, l)
	calls := f.take()
	if f.turnPaints == 0 {
		f.t.Errorf("message %#x does not ask for the paint that ends the turn", msg)
	}
	if result == 0xDEF {
		want = append(want, fmt.Sprintf("DefWindowProc(%#x)", msg))
		if msg == WM_NCACTIVATE {
			want[len(want)-1] = fmt.Sprintf("DefWindowProc(NCACTIVATE,%d)", w)
		}
	}
	if got != result || !slices.Equal(calls, want) {
		f.t.Errorf("message %#x(%#x,%#x): result %#x, want %#x\n got %q\nwant %q", msg, w, l, got, result, calls, want)
	}
}

// passed keeps what messages point to, which must neither move nor be freed.
var passed []any

func param[T any](p *T) uintptr {
	passed = append(passed, p)
	return uintptr(unsafe.Pointer(p))
}

func TestProcedureStructSizes(t *testing.T) {
	for name, got := range map[string][2]uintptr{
		"NCCALCSIZE_PARAMS":  {unsafe.Sizeof(NCCALCSIZE_PARAMS{}), 56},
		"TOUCHINPUT":         {unsafe.Sizeof(TOUCHINPUT{}), 48},
		"POINTER_INFO":       {unsafe.Sizeof(POINTER_INFO{}), 96},
		"POINTER_TOUCH_INFO": {unsafe.Sizeof(POINTER_TOUCH_INFO{}), 144},
		"POINTER_PEN_INFO":   {unsafe.Sizeof(POINTER_PEN_INFO{}), 120},
		"COMPOSITIONFORM":    {unsafe.Sizeof(COMPOSITIONFORM{}), 28},
		"CANDIDATEFORM":      {unsafe.Sizeof(CANDIDATEFORM{}), 32},
	} {
		if got[0] != got[1] {
			t.Errorf("%s has %d bytes, want %d", name, got[0], got[1])
		}
	}
}

func TestCreateAndDestroy(t *testing.T) {
	f := installProcFake(t)
	w, err := createWindow(f.loop.target, tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), f.hooks())
	if err != nil {
		t.Fatal(err)
	}
	calls := f.take()
	order := []string{"CreateWindowEx(0x100)", "DefWindowProc(0x24)", "DarkTitleBar(false)", "OleInitialize", "RegisterDragDrop", "DefWindowProc(0x81)", "DefWindowProc(0x1)"}
	at := 0
	for _, c := range calls {
		if at < len(order) && c == order[at] {
			at++
		}
	}
	if at != len(order) {
		t.Errorf("no %q in\n%q", order[at], calls)
	}
	runner := f.loop.target.runner
	if runner.ownedWindowsSet[testWindow] == nil || windowDataOf(testWindow) == nil {
		t.Fatal("the window is not registered")
	}

	w.Close()
	wantCalls(t, "close", f.take(), fmt.Sprintf("PostMessage(%#x,0x0,0x0)", destroyMsg))
	builder := windowDataOf(testWindow).keyEventBuilder
	f.expect(destroyMsg, 0, 0, 0,
		"DestroyWindow", "RevokeDragDrop", "* Destroyed", "ReleaseDropTarget(true)")
	if len(runner.ownedWindowsSet) != 0 || len(windowDatas) != 0 || !builder.closed.Load() {
		t.Error("something is left of the window")
	}
	delete(f.live, testWindow)
	f.live[testWindow] = true // another window with the handle
	if got := f.send(WM_CLOSE, 0, 0); got != 0xDEF {
		t.Errorf("result %#x of a message to a window without data", got)
	}
}

func TestDestroyDuringAnEvent(t *testing.T) {
	// The window ends while the outer message is handled: its data stays until then, and
	// nothing is done to its handle, which can be the one of another window by then.
	color := &tao.RGBA{R: 1}
	rect := RECT{100, 100, 1300, 900}
	for name, tc := range map[string]struct {
		msg  uint32
		w, l uintptr
		on   string
	}{
		"mouse":    {WM_MOUSEMOVE, 0, 0x50005, "* CursorEntered"},
		"moved":    {WM_MOUSEMOVE, 0, 0x50005, "* CursorMoved(5,5 mods 0x0)"},
		"position": {WM_WINDOWPOSCHANGED, 0, param(&WINDOWPOS{X: 1, Y: 2}), "* Moved(1,2)"},
		"dpi":      {WM_DPICHANGED, 144, param(&rect), "* ScaleFactorChanged(1.5 1200x900)"},
		"dpi flag": {WM_DPICHANGED, 144, param(&rect), "ShowWindow(9)"},
		"dpi size": {WM_DPICHANGED, 144, param(&rect), "* ScaleFactorChanged(1.5 1200x900)"},
		"touch":    {WM_TOUCH, 2, 0x70, "* Touch(1 phase 0 at 10.00,20.00 force <nil>)"},
		"pointer":  {WM_POINTERDOWN, 0x1234, 0, "* Touch(3 phase 0 at -90.00,-80.00 force <nil>)"},
		"paint":    {WM_PAINT, 0, 0, "* Redraw(0x100)"},
		"theme":    {themeMsg, 0, 0, "DefWindowProc(NCACTIVATE,1)"},
		"focus":    {WM_NCACTIVATE, 1, 0, "* Focused(true)"},
		"close":    {WM_CLOSE, 0, 0, "* CloseRequested"},
	} {
		for _, reused := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s reused=%v", name, reused), func(t *testing.T) {
				f := installProcFake(t)
				w := f.create(func(a *tao.WindowAttributes, _ *PlatformSpecificWindowBuilderAttributes) { a.BackgroundColor = color })
				w.state.SetFocused(true)
				if name == "dpi flag" {
					w.state.windowFlags.Set(Maximized|Visible, true)
				}
				f.touches = []TOUCHINPUT{{X: 11000, Y: 12000, DwID: 1, DwFlags: TOUCHEVENTF_DOWN}, {DwID: 2, DwFlags: TOUCHEVENTF_DOWN}}
				f.pointers = []POINTER_INFO{{PointerId: 4, PointerFlags: POINTER_FLAG_DOWN}, {PointerId: 3, PointerFlags: POINTER_FLAG_DOWN, PtHimetricLocation: POINT{100, 200}}}
				ended := false
				var second *Window
				first := f.target
				end := func(call string) {
					if call != tc.on || ended {
						return
					}
					ended = true
					f.DestroyWindow(testWindow)
					if !w.life.isDestroyed() || slices.Contains(f.take(), "ReleaseDropTarget(true)") {
						t.Error("the window data is gone too early")
					}
					if reused {
						second = f.create(nil)
						if second.hwnd != w.hwnd {
							t.Fatal("the handle is not reused")
						}
					}
					f.target = first // whose release is expected
				}
				f.during = end
				f.onEvent = func(event string, e tao.Event) {
					if s, ok := e.(tao.EventWindow); ok && name == "dpi size" {
						if s, ok := s.Event.(tao.WindowEventScaleFactorChanged); ok {
							*s.NewInnerSize = dpi.PhysicalSize{Width: 800, Height: 600} // as before
						}
					} else if ok && name == "dpi flag" {
						if s, ok := s.Event.(tao.WindowEventScaleFactorChanged); ok {
							s.NewInnerSize.Width++
						}
					}
					end(event)
				}
				f.send(tc.msg, tc.w, tc.l)
				calls := f.take()
				if !ended || !slices.Contains(calls, "ReleaseDropTarget(true)") {
					t.Errorf("ended %v, calls %q", ended, calls)
				}
				if name == "touch" && !slices.Contains(calls, "CloseTouchInputHandle(0x70)") {
					t.Error("the touch handle is not closed")
				}
				allowed := []string{
					"CloseTouchInputHandle(0x70)", "SkipPointerFrameMessages(0x1234)", "ReleaseDropTarget(true)",
					"* Destroyed", // of the first window, buffered while the handler ran
					"* RedrawEventsCleared",
					fmt.Sprintf("PostMessage(%#x,0x0,0x0)", newEventsMsg), // to the window of the loop
				}
				for _, c := range calls {
					if !slices.Contains(allowed, c) {
						t.Errorf("%s after the end", c)
					}
				}
				if !reused {
					return
				}
				data := windowDataOf(testWindow)
				if data == nil || data.window != second || f.loop.target.runner.ownedWindowsSet[testWindow] != second || second.isClosed() {
					t.Fatal("the end of the first window reached the second one")
				}
				w.SetCursorIcon(tao.CursorIconHand)
				w.DragWindow()
				w.Close()
				wantCalls(t, "the first window", f.take())
				if f.send(WM_CLOSE, 0, 0); !slices.Contains(f.take(), "* CloseRequested") {
					t.Error("no events for the second window")
				}
			})
		}
	}
}

// OLE stays open as long as the loop, also when the last window of its own has gone, and is closed as often as
// it was opened.
func TestOleEndsWithTheLoop(t *testing.T) {
	f := installProcFake(t)
	for _, result := range []uint32{0, 1, OLE_E_WRONGCOMPOBJ, RPC_E_CHANGED_MODE, 0x8007000E, 0} {
		f.oleResult = result
		if w, err := createWindow(f.loop.target, tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), f.hooks()); err == nil {
			f.DestroyWindow(w.hwnd)
		} else if int32(result) >= 0 {
			t.Fatal(err)
		}
	}
	f.create(func(_ *tao.WindowAttributes, p *PlatformSpecificWindowBuilderAttributes) { p.DragAndDrop = false })
	f.DestroyWindow(testWindow)
	if n := count(f.take(), "OleUninitialize"); n != 0 {
		t.Errorf("closed %d times while the loop exists", n)
	}
	f.loop.Close()
	calls := f.take()
	if n := count(calls, "OleUninitialize"); n != 3 || calls[len(calls)-1] != "OleUninitialize" {
		t.Errorf("closed %d times: %q", n, calls)
	}
}

func TestCreationFails(t *testing.T) {
	boom := errors.New("boom")
	for name, tc := range map[string]struct {
		change func(f *procFake)
		want   string
	}{
		"ole object":       {func(f *procFake) { f.oleResult = OLE_E_WRONGCOMPOBJ }, "OLE_E_WRONGCOMPOBJ"},
		"ole mode":         {func(f *procFake) { f.oleResult = RPC_E_CHANGED_MODE }, "RPC_E_CHANGED_MODE"},
		"register":         {func(f *procFake) { f.registerResult = 0x80040101 }, "0x80040101"},
		"no parameters":    {func(f *procFake) { f.noParams = true }, errFake.Error()},
		"closed in create": {nil, ErrWindowClosed.Error()},
		"panic":            {nil, ""},
		"runner panic":     {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := installProcFake(t)
			if tc.change != nil {
				tc.change(f)
			}
			hooks := f.hooks()
			plAttrs := DefaultPlatformSpecificWindowBuilderAttributes()
			plAttrs.SkipTaskbar = true
			switch name {
			case "closed in create":
				hooks.SetSkipTaskbar = func(h HWND, _ bool) error { windowDataOf(h).window.Close(); return nil }
			case "panic":
				hooks.SetSkipTaskbar = func(HWND, bool) error { panic(boom) }
			case "runner panic":
				f.loop.target.runner.catchUnwind(func() { panic(boom) })
			}
			var w *Window
			var err error
			func() {
				defer func() {
					if r := recover(); r != nil {
						if r != any(boom) || !strings.Contains(name, "panic") {
							t.Errorf("panic %v", r)
						}
					} else if strings.Contains(name, "panic") {
						t.Error("no panic")
					}
				}()
				w, err = createWindow(f.loop.target, tao.DefaultWindowAttributes(), plAttrs, hooks)
			}()
			if w != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("window %v, error %v", w, err)
			}
			calls := f.take()
			registered, released := slices.Contains(calls, "RegisterDragDrop"), slices.Contains(calls, "ReleaseDropTarget(true)")
			if registered != released || registered && !slices.Contains(calls, "RevokeDragDrop") {
				t.Errorf("the drop target is left: %q", calls)
			}
			if len(f.live)+len(windowDatas)+len(f.loop.target.runner.ownedWindowsSet) != 0 {
				t.Error("something is left of the window")
			}
			if f.loop.target.runner.panicError != nil {
				t.Error("the panic is raised twice")
			}
		})
	}

	f := installProcFake(t)
	for _, result := range []uint32{0, 1} { // S_FALSE: initialized before
		f.oleResult = result
		f.create(nil)
		f.DestroyWindow(testWindow)
	}
	f.take()
	f.create(func(_ *tao.WindowAttributes, p *PlatformSpecificWindowBuilderAttributes) { p.DragAndDrop = false })
	f.DestroyWindow(testWindow)
	wantCalls(t, "without drag and drop", f.take(), "DestroyWindow", "RevokeDragDrop", "* Destroyed")

	other := make(chan error)
	go func() {
		_, err := createWindow(f.loop.target, tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), Hooks{})
		other <- err
	}()
	if err := <-other; !errors.Is(err, ErrNotEventLoopThread) {
		t.Errorf("error %v", err)
	}
	// InitWindow with this procedure, but without an event loop.
	if (&InitData{}).createUserdata(testWindow) {
		t.Error("a window without an event loop")
	}
	// A failure of the creation reaches the caller. Before WM_NCCREATE there is no data.
	f.live[testWindow] = true
	if f.send(WM_CREATE, 0, 0xC5) != ^uintptr(0) {
		t.Error("WM_CREATE without WM_NCCREATE")
	}
}

func TestCreationUsesTheEventLoop(t *testing.T) {
	f := installProcFake(t)
	dark := tao.ThemeDark
	f.loop.target.SetTheme(&dark)
	w := f.create(nil)
	if w.Theme() != tao.ThemeDark {
		t.Error("the theme of the event loop is not used")
	}
	// The hook runs functions of other threads on the thread of the event loop.
	done := make(chan struct{})
	go func() { w.SetCursorIcon(tao.CursorIconHand); close(done) }()
	for {
		f.loop.target.thread.mu.Lock()
		queued := len(f.loop.target.thread.functions)
		f.loop.target.thread.mu.Unlock()
		if queued == 1 {
			break
		}
		runtime.Gosched()
	}
	if calls := f.take(); slices.Contains(calls, "SetCursor(32649)") {
		t.Errorf("not on the thread of the event loop: %q", calls)
	}
	f.loop.target.thread.mu.Lock()
	id := f.loop.target.thread.nextID
	f.loop.target.thread.mu.Unlock()
	ThreadEventTargetCallback(loopWindow, execMsg, id, 0)
	<-done
	wantCalls(t, "queued", f.take(), "SetCursor(32649)")
	// Without the event loop it does not run.
	f.loop.target.thread.close()
	result := make(chan error)
	go func() { result <- w.SetCursorGrab(true) }()
	if err := <-result; !errors.Is(err, ErrThreadGone) {
		t.Errorf("error %v, want ErrThreadGone", err)
	}
}

func TestPanicWaitsWhileTheWindowEnds(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	boom := errors.New("boom")
	f.onEvent = func(event string, _ tao.Event) {
		if event == "* CloseRequested" {
			panic(boom)
		}
	}
	f.expect(WM_CLOSE, 0, 0, ^uintptr(0), "* CloseRequested")
	f.expect(WM_CLOSE, 0, 0, ^uintptr(0))
	f.expect(WM_DESTROY, 0, 0, ^uintptr(0))
	f.expect(WM_NCDESTROY, 0, 0, ^uintptr(0), "RevokeDragDrop", "ReleaseDropTarget(true)")
	if !w.life.isDestroyed() || len(windowDatas)+len(f.loop.target.runner.ownedWindowsSet) != 0 {
		t.Error("something is left of the window")
	}
	if p := f.loop.target.runner.takePanicError(); p == nil || p.value != any(boom) {
		t.Errorf("panic %v", p)
	}
}

func TestSimpleMessages(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	const def = 0xDEF
	xy := uintptr(0x0014_FFF6) // -10, 20

	f.expect(WM_CLOSE, 0, 0, 0, "* CloseRequested")
	f.expect(0x9999, 0, 0, def)
	f.expect(WM_NCLBUTTONDOWN, uintptr(HTCAPTION), xy, def, "PostMessage(0x200,0x0,0x14fff6)", "* DecorationsClick")
	f.expect(WM_NCLBUTTONDOWN, uintptr(HTLEFT), xy, def, "* DecorationsClick")

	f.expect(WM_ENTERSIZEMOVE, 0, 0, 0)
	if !w.hasFlag(MarkerInSizeMove) {
		t.Error("no MarkerInSizeMove")
	}
	f.expect(WM_EXITSIZEMOVE, 0, xy, 0)
	if w.hasFlag(MarkerInSizeMove) {
		t.Error("MarkerInSizeMove stays")
	}

	f.expect(WM_WINDOWPOSCHANGED, 0, param(&WINDOWPOS{X: 3, Y: -4}), def, "* Moved(3,-4)")
	f.expect(WM_WINDOWPOSCHANGED, 0, param(&WINDOWPOS{Flags: SWP_NOMOVE}), def)
	f.expect(WM_SIZE, SIZE_MAXIMIZED, 600<<16|0xFFFF, 0, "* Resized(65535x600)")
	if !w.IsMaximized() {
		t.Error("not maximized")
	}
	f.expect(WM_SIZE, 0, 0, 0, "* Resized(0x0)")
	if w.IsMaximized() {
		t.Error("still maximized")
	}

	f.expect(WM_SYSCOMMAND, SC_MINIMIZE, 0, def)
	if !w.hasFlag(Minimized) {
		t.Error("not minimized")
	}
	f.expect(WM_SYSCOMMAND, SC_RESTORE, 0, def)
	f.expect(WM_SYSCOMMAND, SC_SCREENSAVE, 0, def)
	w.state.fullscreen = &Fullscreen{Monitor: leftMonitor}
	f.expect(WM_SYSCOMMAND, SC_SCREENSAVE, 0, 0)

	pos := WINDOWPOS{X: 2000, Y: 10, Cx: 100, Cy: 100}
	f.expect(WM_WINDOWPOSCHANGING, 0, param(&pos), 0)
	if pos.X != 1920 || pos.Cx != 3840 {
		t.Errorf("fullscreen window moves to %+v", pos)
	}
	w.state.fullscreen = nil

	f.expect(WM_SYSCHAR, ' ', 0, def)
	f.expect(retainMsg, 1, 0, 0)
	if !w.hasFlag(MarkerRetainStateOnSize) {
		t.Error("no MarkerRetainStateOnSize")
	}
	f.expect(retainMsg, 0, 0, 0)
	f.expect(taskbarMsg, 0, 0, def)
	w.state.skipTaskbar = true
	f.expect(taskbarMsg, 0, 0, def, "SetSkipTaskbar(true)")
	w.hooks.SetSkipTaskbar = nil
	f.expect(taskbarMsg, 0, 0, def)

	// Messages without the structure they must have.
	if got := f.send(WM_CREATE, 0, 0); got != ^uintptr(0) {
		t.Errorf("result %#x of WM_CREATE", got)
	}
	f.expect(WM_WINDOWPOSCHANGING, 0, 0, 0)
	f.expect(WM_WINDOWPOSCHANGED, 0, 0, def)
	f.expect(WM_GETMINMAXINFO, 0, 0, 0)
	f.expect(WM_DPICHANGED, 144, 0, 0)
	f.expect(WM_DPICHANGED, 0, param(&RECT{}), 0)
	if w.ScaleFactor() != 1 {
		t.Errorf("scale factor %v", w.ScaleFactor())
	}
}

func TestPaint(t *testing.T) {
	f := installProcFake(t)
	f.create(nil)
	runner := f.loop.target.runner
	runner.controlFlow = tao.ControlFlowPoll{}
	f.expect(WM_PAINT, 0, 0, 0xDEF, "* MainEventsCleared", "* Redraw(0x100)", "* RedrawEventsCleared",
		fmt.Sprintf("PostMessage(%#x,0x0,0x0)", newEventsMsg))
	if runner.handlingEvents() {
		t.Error("the redraw events are not cleared")
	}

	// Another one flushes the redraw events.
	runner.moveStateTo(stateHandlingRedrawEvents)
	f.take()
	f.expect(WM_PAINT, 0, 0, 0xDEF, "* Redraw(0x100)")

	// In the handler, WM_PAINT comes again later.
	runner.poll()
	f.take()
	f.onEvent = func(event string, _ tao.Event) {
		if event == "* CloseRequested" {
			f.send(WM_PAINT, 0, 0)
		}
	}
	f.expect(WM_CLOSE, 0, 0, 0, "* CloseRequested", "Redraw", "DefWindowProc(0xf)")
}

func TestEraseBackground(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	f.expect(WM_ERASEBKGND, 5, 0, 0xDEF)
	w.state.backgroundColor = &tao.RGBA{R: 1, G: 2, B: 3, A: 4}
	f.expect(WM_ERASEBKGND, 5, 0, 1, "FillRect(5,{0 0 800 600},0x30201)", "DeleteObject(0x30201)")
	f.noClient = true
	f.expect(WM_ERASEBKGND, 5, 0, 0xDEF)
}

func TestMouse(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	xy := uintptr(0x0014_FFF6) // -10, 20

	f.expect(WM_MOUSEMOVE, 0, xy, 0, "* CursorEntered", "TrackMouseLeave", "* CursorMoved(-10,20 mods 0x0)")
	f.expect(WM_MOUSEMOVE, 0, xy, 0)
	f.kbd.keyState[VK_SHIFT] = -32768
	f.expect(WM_MOUSEMOVE, 0, 0, 0, "* ModifiersChanged(0x4)", "* CursorMoved(0,0 mods 0x4)")
	f.expect(WM_MOUSELEAVE, 0, 0, 0, "* CursorLeft")
	f.expect(WM_MOUSEMOVE, 0, 0, 0, "* CursorEntered", "TrackMouseLeave")

	f.expect(WM_MOUSEWHEEL, uintptr(uint32(0xFF88)<<16), 0, 0, "* MouseWheel(0,-5 phase 1 mods 0x4)")
	f.expect(WM_MOUSEHWHEEL, 60<<16, 0, 0, "* MouseWheel(1,0 phase 1 mods 0x4)")
	f.settings[SPI_GETWHEELSCROLLLINES] = WHEEL_PAGESCROLL
	f.expect(WM_MOUSEWHEEL, 120<<16, 0, 0, "* MouseWheel(0,3 phase 1 mods 0x4)")
	delete(f.settings, SPI_GETWHEELSCROLLLINES)
	delete(f.settings, SPI_GETWHEELSCROLLCHARS)
	f.expect(WM_MOUSEWHEEL, 120<<16, 0, 0, "* MouseWheel(0,3 phase 1 mods 0x4)")
	f.expect(WM_MOUSEHWHEEL, 120<<16, 0, 0, "* MouseWheel(3,0 phase 1 mods 0x4)")

	for _, b := range []struct {
		down, up uint32
		w        uintptr
		name     string
	}{
		{WM_LBUTTONDOWN, WM_LBUTTONUP, 0, "Left{}"},
		{WM_RBUTTONDOWN, WM_RBUTTONUP, 0, "Right{}"},
		{WM_MBUTTONDOWN, WM_MBUTTONUP, 0, "Middle{}"},
		{WM_XBUTTONDOWN, WM_XBUTTONUP, 2<<16 | 0x40, "Other{2}"},
	} {
		f.expect(b.down, b.w, 0, 0, "SetCapture", "* MouseInput("+b.name+" pressed=true mods 0x4)")
		f.expect(b.up, b.w, 0, 0, "ReleaseCapture", "* MouseInput("+b.name+" pressed=false mods 0x4)")
	}
	// The capture lasts until the last button is up.
	f.send(WM_LBUTTONDOWN, 0, 0)
	f.send(WM_RBUTTONDOWN, 0, 0)
	f.take()
	f.expect(WM_LBUTTONUP, 0, 0, 0, "* MouseInput(Left{} pressed=false mods 0x4)")
	f.expect(WM_CAPTURECHANGED, 0, testWindow, 0)
	if w.state.mouse.CaptureCount != 1 {
		t.Errorf("capture count %d", w.state.mouse.CaptureCount)
	}
	f.expect(WM_CAPTURECHANGED, 0, 0x777, 0)
	if w.state.mouse.CaptureCount != 0 {
		t.Errorf("capture count %d after another window has it", w.state.mouse.CaptureCount)
	}
	f.expect(WM_RBUTTONUP, 0, 0, 0, "ReleaseCapture", "* MouseInput(Right{} pressed=false mods 0x4)")
	if w.state.mouse.CaptureCount != 0 {
		t.Errorf("capture count %d", w.state.mouse.CaptureCount)
	}
}

func TestKeysAndFocus(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)

	// Modifiers come before the key.
	f.kbd.keyState[VK_CONTROL] = -32768
	lparam := makeKeyLParam(0x1D, false, false, false)
	f.expect(WM_KEYDOWN, uintptr(VK_CONTROL), lparam, 0, "* ModifiersChanged(0x20)", "* KeyboardInput(synthetic=false pressed=true)")
	f.kbd.keyState[VK_CONTROL] = 0
	f.expect(WM_KEYUP, uintptr(VK_CONTROL), lparam|3<<30, 0, "* ModifiersChanged(0x0)", "* KeyboardInput(synthetic=false pressed=false)")
	// Alt+F4 is for Windows, F4 is not.
	f.expect(WM_KEYDOWN, uintptr(VK_F4), makeKeyLParam(0x3E, false, false, false), 0, "* KeyboardInput(synthetic=false pressed=true)")
	f.expect(WM_SYSKEYDOWN, uintptr(VK_F4), makeKeyLParam(0x3E, false, false, false), 0xDEF)
	f.kbd.keyState[VK_MENU] = -32768
	f.expect(WM_SYSKEYDOWN, uintptr(VK_MENU), makeKeyLParam(0x38, false, false, false), 0xDEF, "* ModifiersChanged(0x100)", "* KeyboardInput(synthetic=false pressed=true)")
	f.send(WM_SYSKEYUP, uintptr(VK_MENU), makeKeyLParam(0x38, false, true, true))
	f.take()

	// Focused needs both messages.
	f.expect(WM_NCACTIVATE, 1, 0, 0xDEF)
	f.expect(WM_SETFOCUS, 0, 0, 0, "* Focused(true)")
	f.expect(WM_SETFOCUS, 0, 0, 0)
	f.expect(WM_KILLFOCUS, 0, 0, 0, "* ModifiersChanged(0x0)", "* Focused(false)")
	f.expect(WM_KILLFOCUS, 0, 0, 0)
	f.expect(WM_SETFOCUS, 0, 0, 0, "* ModifiersChanged(0x100)", "* Focused(true)")
	f.expect(WM_NCACTIVATE, 0, 0, 0xDEF, "* ModifiersChanged(0x0)", "* Focused(false)")
	if w.IsFocused() {
		t.Error("still focused")
	}
	f.expect(WM_KILLFOCUS, 0, 0, 0)
	f.kbd.keyState[VK_MENU] = 0
	f.send(WM_SETFOCUS, 0, 0)
	f.take()
	f.expect(WM_NCACTIVATE, 1, 0, 0xDEF, "* Focused(true)")
}

func TestComposition(t *testing.T) {
	f := installProcFake(t)
	f.create(nil)
	f.kbd.imeHimc = 0x77
	f.kbd.imeData = encodeUTF16LE("한")
	f.onEvent = func(string, tao.Event) {
		if f.kbd.imeReleases != 0 {
			t.Error("the context is released before the event")
		}
	}
	f.expect(WM_IME_ENDCOMPOSITION, 0, 0, 0xDEF, "* ReceivedImeText(한)")
	f.kbd.imeSizeErr = true
	f.expect(WM_IME_ENDCOMPOSITION, 0, 0, 0xDEF)
	if f.kbd.imeReleases != 2 {
		t.Errorf("%d contexts released", f.kbd.imeReleases)
	}
}

func TestTouch(t *testing.T) {
	f := installProcFake(t)
	f.create(nil)
	f.touches = []TOUCHINPUT{
		{X: 11050, Y: 12025, DwID: 1, DwFlags: TOUCHEVENTF_DOWN | TOUCHEVENTF_MOVE},
		{X: 11000, Y: 12000, DwID: 2, DwFlags: TOUCHEVENTF_UP | TOUCHEVENTF_MOVE},
		{X: 11000, Y: 12000, DwID: 3, DwFlags: TOUCHEVENTF_MOVE},
		{X: 11000, Y: 12000, DwID: 4},
		{X: -50, Y: -150, DwID: 5, DwFlags: TOUCHEVENTF_DOWN},
	}
	f.expect(WM_TOUCH, 5, 0x70, 0,
		"* Touch(1 phase 0 at 10.50,20.25 force <nil>)",
		"* Touch(2 phase 2 at 10.00,20.00 force <nil>)",
		"* Touch(3 phase 1 at 10.00,20.00 force <nil>)",
		"* Touch(5 phase 0 at -100.50,-101.50 force <nil>)",
		"CloseTouchInputHandle(0x70)")
	f.noScreen = true
	f.expect(WM_TOUCH, 5, 0x70, 0, "CloseTouchInputHandle(0x70)")
	f.expect(WM_TOUCH, 5, 0x71, 0, "CloseTouchInputHandle(0x71)")
}

func TestPointer(t *testing.T) {
	f := installProcFake(t)
	f.create(nil)
	at := POINT{X: 1105, Y: 2002}
	f.pointers = []POINTER_INFO{ // the newest first
		{PointerId: 1, PointerFlags: POINTER_FLAG_UP | POINTER_FLAG_UPDATE, PtHimetricLocation: at, PointerType: 4},
		{PointerId: 1, PointerFlags: POINTER_FLAG_UPDATE, PtHimetricLocation: at, PointerType: PT_PEN},
		{PointerId: 1, PtHimetricLocation: at},
		{PointerId: 1, PointerFlags: POINTER_FLAG_DOWN | POINTER_FLAG_UPDATE, PtHimetricLocation: at, PointerType: PT_TOUCH},
	}
	f.pressure = 512
	want := []string{
		"* Touch(1 phase 0 at 10.50,100.20 force {0.5})",
		"* Touch(1 phase 1 at 10.50,100.20 force {0.25})",
		"* Touch(1 phase 2 at 10.50,100.20 force <nil>)",
		"SkipPointerFrameMessages(0x1234)",
	}
	for _, msg := range []uint32{WM_POINTERDOWN, WM_POINTERUPDATE, WM_POINTERUP} {
		f.expect(msg, 0xAB1234, 0, 0, want...)
	}
	f.pressure = 7 // no information
	f.expect(WM_POINTERDOWN, 0x1234, 0, 0,
		"* Touch(1 phase 0 at 10.50,100.20 force <nil>)",
		"* Touch(1 phase 1 at 10.50,100.20 force <nil>)", want[2], want[3])
	f.noScreen = true
	f.expect(WM_POINTERDOWN, 0x1234, 0, 0, want[3])
	f.noDevice, f.noScreen = true, false
	f.expect(WM_POINTERDOWN, 0x1234, 0, 0, want[3])
	f.pointers = nil
	f.expect(WM_POINTERDOWN, 0x1234, 0, 0, want[3])
	for fail := 1; fail <= 2; fail++ {
		f.pointerCalls, f.pointerFail = 0, fail
		f.expect(WM_POINTERDOWN, 0x1234, 0, 0)
	}
	f.noFrames, f.pointerCalls = true, 0
	f.expect(WM_POINTERDOWN, 0x1234, 0, 0)
	if f.pointerCalls != 0 {
		t.Error("pointer functions used that are not there")
	}
	for pressure, want := range map[uint32]tao.Force{0: nil, 1: tao.ForceNormalized{Force: 1.0 / 1024}, 1024: tao.ForceNormalized{Force: 1}, 1025: nil} {
		if got := normalizePointerPressure(pressure); got != want {
			t.Errorf("pressure %d: %v, want %v", pressure, got, want)
		}
	}
}

func TestCursorMessages(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	f.expect(WM_SETCURSOR, 0, uintptr(HTCLIENT), 0, "SetCursor(32512)")
	f.expect(WM_SETCURSOR, 0, uintptr(HTLEFT), 0xDEF)
	w.SetCursorIcon(tao.CursorIconWait)
	wantCalls(t, "icon", f.take(), "SetCursor(32514)")
	f.expect(WM_SETCURSOR, 0, 0x0200_0000|uintptr(HTCLIENT), 0, "SetCursor(32514)")
	f.noCursor = true
	f.expect(WM_SETCURSOR, 0, uintptr(HTCLIENT), 0)
	w.SetCursorIcon(tao.CursorIconWait)
	wantCalls(t, "no such cursor", f.take(), "SetCursor(0)")

	var got []uint16
	for c := tao.CursorIconDefault; c <= tao.CursorIconRowResize; c++ {
		got = append(got, toWindowsCursor(c)-32500)
	}
	want := []uint16{12, 15, 149, 12, 146, 13, 14, 151, 150, 148, 12, 12, 13, 12, 12, 148, 146, 146, 146, 12, 12, 144, 145, 143, 142, 145, 142, 143, 144, 144, 145, 143, 142, 144, 145}
	if !slices.Equal(got, want) {
		t.Errorf("cursors\n got %v\nwant %v", got, want)
	}
}

func TestSizeLimits(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	w.state.sizeConstraints = tao.WindowSizeConstraints{
		MinWidth: dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 300}}, MinHeight: dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 200}},
	}
	var mmi MINMAXINFO
	f.expect(WM_GETMINMAXINFO, 0, param(&mmi), 0)
	if mmi.PtMinTrackSize.X < 300 || mmi.PtMinTrackSize.Y < 200 || mmi.PtMaxTrackSize != (POINT{}) {
		t.Errorf("limits %+v", mmi)
	}
	w.state.scaleFactor = -1
	w.state.sizeConstraints.MinWidth = dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 300}}
	f.expect(WM_GETMINMAXINFO, 0, param(&mmi), 0xDEF)
}

func TestDPIChanged(t *testing.T) {
	const flags = "0x14" // SWP_NOZORDER | SWP_NOACTIVATE
	suggested := RECT{200, 100, 1400, 1000}
	type result struct{ event, pos string }
	onSide := func(r RECT) MonitorHandle {
		if r.Left >= 1920 {
			return sideMonitor
		}
		return leftMonitor
	}
	for name, tc := range map[string]struct {
		change func(f *procFake, w *Window)
		dpi    uintptr
		want   result
	}{
		"11":         {nil, 144, result{"1.5 1200x900", "200,100 1200x900"}},
		"two values": {nil, 96<<16 | 144, result{"1.5 1200x900", "200,100 1200x900"}},
		// The first build of Windows 11.
		"22000":      {func(f *procFake, _ *Window) { f.build = 22000 }, 144, result{"1.5 1200x900", "200,100 1200x900"}},
		"21999":      {func(f *procFake, _ *Window) { f.build = 21999 }, 144, result{"1.5 1200x900", "200,100 1216x939"}},
		"same":       {nil, 96, result{}},
		"fullscreen": {func(_ *procFake, w *Window) { w.state.fullscreen = &Fullscreen{} }, 144, result{"1.5 800x600", "200,100 1200x900"}},
		"maximized":  {func(_ *procFake, w *Window) { w.state.windowFlags.Set(Maximized, true) }, 144, result{"1.5 800x600", "200,100 1200x900"}},
		"no drag": {func(f *procFake, _ *Window) { f.settings[SPI_GETDRAGFULLWINDOWS] = 0 }, 144,
			result{"1.5 800x600", "200,100 1200x900"}},
		"setting unknown": {func(f *procFake, _ *Window) { delete(f.settings, SPI_GETDRAGFULLWINDOWS) }, 144,
			result{"1.5 800x600", "200,100 1200x900"}},
		// The client area starts at the suggested corner plus the frame, so the frame of
		// the new size is where the suggested one was.
		"10": {func(f *procFake, _ *Window) { f.build = 19045 }, 144, result{"1.5 1200x900", "200,100 1216x939"}},
		"10 no frame known": {func(f *procFake, _ *Window) { f.build = 19045; f.noAdjust = true }, 144,
			result{"1.5 1200x900", "200,100 1200x900"}},
		"10 undecorated": {func(f *procFake, w *Window) { f.build = 19045; w.state.windowFlags.Set(MarkerDecorations, false) }, 144,
			result{"1.5 1200x900", "200,100 1200x900"}},
		// The cursor is at 500, a quarter into the suggested width. It stays there in 1216.
		"10 dragged": {func(f *procFake, w *Window) { f.build = 19045; w.state.windowFlags.Set(MarkerInSizeMove, true) }, 144,
			result{"1.5 1200x900", "196,100 1216x939"}},
		"10 other monitor": {func(f *procFake, _ *Window) { f.build = 19045; f.rect = RECT{2000, 0, 2800, 600}; f.monitorAt = onSide }, 144,
			result{"1.5 1200x900", "1920,100 1216x939"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := installProcFake(t)
			winVersionOnce, winVersionBuild = sync.Once{}, 0
			f.cursor = nil
			w := f.create(nil)
			f.style = WS_CAPTION | WS_SIZEBOX | WS_VISIBLE
			if tc.change != nil {
				tc.change(f, w)
			}
			winVersionOnce, winVersionBuild = sync.Once{}, 0
			f.pos = POINT{500, 110}
			var want []string
			if tc.want.event != "" {
				want = []string{"* ScaleFactorChanged(" + tc.want.event + ")", "SetWindowPos(" + tc.want.pos + "," + flags + ")"}
			}
			f.expect(WM_DPICHANGED, tc.dpi, param(&suggested), 0, want...)
			if got := w.ScaleFactor(); got != float64(tc.dpi&0xFFFF)/96 {
				t.Errorf("scale factor %v", got)
			}
		})
	}
	winVersionOnce, winVersionBuild = sync.Once{}, 0

	// A size the application chooses ends the maximized state.
	f := installProcFake(t)
	w := f.create(nil)
	w.state.windowFlags.Set(Maximized, true)
	f.onEvent = func(_ string, e tao.Event) {
		e.(tao.EventWindow).Event.(tao.WindowEventScaleFactorChanged).NewInnerSize.Width = 801
	}
	f.send(WM_DPICHANGED, 144, param(&suggested))
	if w.IsMaximized() {
		t.Error("still maximized")
	}
	// Sizes that cannot be converted stay as they are.
	size := dpi.PhysicalSize{Width: 5, Height: 6}
	if rescale(size, 0, 1) != size || rescale(size, 1, 0) != size {
		t.Error("an invalid scale factor changes the size")
	}
}

func TestMoveToMonitor(t *testing.T) {
	f := installProcFake(t)
	f.monitorAt = func(r RECT) MonitorHandle {
		if r.Left >= 0 && r.Left < 1920 && r.Top >= 0 && r.Top < 1080 {
			return leftMonitor
		}
		return sideMonitor
	}
	old := monitors[sideMonitor]
	defer func() { monitors[sideMonitor] = old }()
	for _, tc := range []struct {
		side, rect, want RECT
	}{
		{RECT{1920, 0, 3840, 1080}, RECT{1925, 5, 1930, 9}, RECT{1919, 5, 1924, 9}},
		{RECT{-1920, 0, 0, 1080}, RECT{-3, 5, 7, 9}, RECT{0, 5, 10, 9}},
		{RECT{0, 1080, 1920, 2000}, RECT{5, 1085, 9, 1090}, RECT{5, 1079, 9, 1084}},
		{RECT{0, -900, 1920, 0}, RECT{5, -2, 9, 1}, RECT{5, 0, 9, 3}},
		{RECT{5000, 5000, 6000, 6000}, RECT{5, -2, 9, 1}, RECT{5, -2, 9, 1}},        // no common edge
		{RECT{1920, 0, 3840, 1080}, RECT{5, 5, 9, 9}, RECT{5, 5, 9, 9}},             // there already
		{RECT{1920, 0, 3840, 1080}, RECT{9000, 5, 9001, 9}, RECT{6000, 5, 6001, 9}}, // gives up
	} {
		monitors[sideMonitor] = tc.side
		if got := moveToMonitor(tc.rect, leftMonitor); got != tc.want {
			t.Errorf("%v next to %v: %v, want %v", tc.rect, tc.side, got, tc.want)
		}
	}
}

func TestNCCalcSize(t *testing.T) {
	f := installProcFake(t)
	w := f.create(undecorated(false))
	rect := RECT{10, 20, 510, 420}
	calc := func(form uintptr) RECT {
		t.Helper()
		if form == 0 {
			r := rect
			f.expect(WM_NCCALCSIZE, 0, param(&r), 0)
			return r
		}
		p := NCCALCSIZE_PARAMS{Rgrc: [3]RECT{rect}}
		f.expect(WM_NCCALCSIZE, 1, param(&p), 0)
		return p.Rgrc[0]
	}
	for form := range uintptr(2) {
		w.state.windowFlags.Set(MarkerUndecoratedShadow, false)
		f.maximized, f.autoHide = false, 0
		if got := calc(form); got != rect {
			t.Errorf("borderless %v", got)
		}
		w.state.windowFlags.Set(MarkerUndecoratedShadow, true)
		insets, _ := calculateWindowInsets(testWindow)
		if insets.Left == 0 || insets.Bottom == 0 {
			t.Fatalf("insets %v", insets)
		}
		if got := calc(form); got != (RECT{10 + insets.Left, 20 + insets.Top, 510 - insets.Right, 420 - insets.Bottom}) {
			t.Errorf("with a shadow %v", got)
		}
		f.maximized = true
		if got := calc(form); got != (RECT{0, 0, 1920, 1040}) {
			t.Errorf("maximized %v", got)
		}
		for edge, want := range map[uint32]RECT{
			ABE_LEFT: {1, 0, 1920, 1040}, ABE_TOP: {0, 1, 1920, 1040}, ABE_RIGHT: {0, 0, 1919, 1040}, ABE_BOTTOM: {0, 0, 1920, 1039},
		} {
			f.autoHide = 1 << edge
			if got := calc(form); got != want {
				t.Errorf("hidden taskbar %d: %v, want %v", edge, got, want)
			}
		}
	}
	f.monitorAt = func(RECT) MonitorHandle { return 0 }
	if got := calc(1); got != rect {
		t.Errorf("maximized nowhere %v", got)
	}
	f.maximized, f.noDPI = false, true
	f.expect(WM_NCCALCSIZE, 0, param(&rect), 0xDEF)
	f.expect(WM_NCCALCSIZE, 0, 0, 0)
	w.state.fullscreen = &Fullscreen{}
	f.expect(WM_NCCALCSIZE, 0, param(&rect), 0)
	w.state.windowFlags.Set(MarkerDecorations, true)
	f.expect(WM_NCCALCSIZE, 0, param(&rect), 0xDEF)
}

func TestNCHitTest(t *testing.T) {
	f := installProcFake(t)
	w := f.create(undecorated(false))
	at := func(x, y int16) uintptr { return makeLParam(x, y) }
	for _, tc := range []struct {
		x, y int16
		want uintptr
	}{
		{105, 400, uintptr(HTLEFT)}, {106, 400, 0xDEF}, {895, 104, uintptr(HTTOPRIGHT)}, {500, 105, 0xDEF}, {500, 104, uintptr(HTTOP)},
		{894, 400, uintptr(HTRIGHT)}, {100, 100, uintptr(HTTOPLEFT)}, {100, 699, uintptr(HTBOTTOMLEFT)}, {899, 699, uintptr(HTBOTTOMRIGHT)}, {500, 695, uintptr(HTBOTTOM)},
	} {
		f.expect(WM_NCHITTEST, 0, at(tc.x, tc.y), tc.want)
	}
	// With a shadow, Windows has the other edges.
	w.state.windowFlags.Set(MarkerUndecoratedShadow, true)
	for _, tc := range []struct {
		x, y int16
		want uintptr
	}{
		{500, 100, uintptr(HTTOP)}, {500, 105, uintptr(HTTOP)}, {500, 106, 0xDEF}, {500, 99, 0xDEF},
		{100, 102, uintptr(HTTOP)}, {99, 102, 0xDEF}, {900, 102, uintptr(HTTOP)}, {901, 102, 0xDEF},
	} {
		f.expect(WM_NCHITTEST, 0, at(tc.x, tc.y), tc.want)
	}
	f.noScreen = true
	f.expect(WM_NCHITTEST, 0, at(500, 100), 0xDEF)
	f.noScreen, f.noClient = false, true
	f.expect(WM_NCHITTEST, 0, at(500, 100), 0xDEF)
	f.noClient = false

	for name, change := range map[string]func(on bool){
		"decorated":   func(on bool) { w.state.windowFlags.Set(MarkerDecorations, on) },
		"fixed":       func(on bool) { w.state.windowFlags.Set(Resizable, !on) },
		"maximized":   func(on bool) { f.maximized = on },
		"no DPI":      func(on bool) { f.noDPI = on },
		"no window":   func(on bool) { f.noRect = on; w.state.windowFlags.Set(MarkerUndecoratedShadow, !on) },
		"full screen": func(on bool) { w.state.fullscreen = map[bool]*Fullscreen{true: {}}[on] },
	} {
		change(true)
		if got := f.send(WM_NCHITTEST, 0, at(500, 100)); got != 0xDEF {
			t.Errorf("%s: result %#x", name, got)
		}
		change(false)
		f.take()
	}
	f.expect(WM_NCHITTEST, 0, at(500, 100), uintptr(HTTOP))
}

func TestThemes(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	dark, light := tao.ThemeDark, tao.ThemeLight

	f.expect(WM_SETTINGCHANGE, 0, 0, 0xDEF, "DarkTitleBar(false)")
	f.light = false
	f.expect(WM_SETTINGCHANGE, 0, 0, 0xDEF, "DarkTitleBar(true)", fmt.Sprintf("* ThemeChanged(%v)", dark))
	redraw := []string{"DefWindowProc(NCACTIVATE,1)", "DefWindowProc(NCACTIVATE,0)"}

	w.SetTheme(&light)
	wantCalls(t, "theme of the window", f.take(), "DarkTitleBar(false)", redraw[0], redraw[1], fmt.Sprintf("* ThemeChanged(%v)", light))
	f.expect(WM_SETTINGCHANGE, 0, 0, 0xDEF)
	f.loop.target.SetTheme(&dark)
	wantCalls(t, "the window has its own", f.take(), "DarkTitleBar(false)", redraw[0], redraw[1])
	w.SetTheme(nil)
	wantCalls(t, "theme of the event loop", f.take(), "DarkTitleBar(true)", redraw[0], redraw[1], fmt.Sprintf("* ThemeChanged(%v)", dark))
	f.expect(WM_SETTINGCHANGE, 0, 0, 0xDEF)
	if w.Theme() != dark {
		t.Error("theme")
	}
}

func TestDragging(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	f.pos = POINT{-3, 4}
	packed := fmt.Sprintf("%#x", makeLParam(-3, 4))
	checkDragPost := func(label string, calls []string, wantHit uint32) {
		t.Helper()
		if len(calls) != 2 || calls[0] != "ReleaseCapture" {
			t.Fatalf("%s: calls = %q, want [ReleaseCapture PostMessage(...)]", label, calls)
		}
		prefix := fmt.Sprintf("PostMessage(0xa1,%#x,", wantHit)
		if !strings.HasPrefix(calls[1], prefix) || !strings.HasSuffix(calls[1], ")") {
			t.Fatalf("%s: call[1] = %q, want prefix %q", label, calls[1], prefix)
		}
		lparam := strings.TrimSuffix(strings.TrimPrefix(calls[1], prefix), ")")
		if lparam == "0x0" || lparam == packed {
			t.Fatalf("%s: lparam = %s, want non-zero &points address (not packed %s)", label, lparam, packed)
		}
	}
	w.DragWindow()
	checkDragPost("drag", f.take(), HTCAPTION)
	w.DragWindow()
	wantCalls(t, "second drag", f.take())
	f.expect(WM_EXITSIZEMOVE, 0, 0x30004, 0, "PostMessage(0x202,0x0,0x30004)")
	f.expect(WM_EXITSIZEMOVE, 0, 0x30004, 0)

	for direction, want := range map[tao.ResizeDirection]uint32{
		tao.ResizeDirectionEast: HTRIGHT, tao.ResizeDirectionNorth: HTTOP, tao.ResizeDirectionNorthEast: HTTOPRIGHT,
		tao.ResizeDirectionNorthWest: HTTOPLEFT, tao.ResizeDirectionSouth: HTBOTTOM, tao.ResizeDirectionSouthEast: HTBOTTOMRIGHT,
		tao.ResizeDirectionSouthWest: HTBOTTOMLEFT, tao.ResizeDirectionWest: HTLEFT,
	} {
		w.DragResizeWindow(direction)
		checkDragPost("resize", f.take(), want)
		f.send(WM_EXITSIZEMOVE, 0, 0)
		f.take()
	}
	w.BeginResizeDrag(uintptr(HTLEFT), WM_NCLBUTTONDOWN, 7, -1)
	wantCalls(t, "begin_resize_drag", f.take(), "ReleaseCapture", "PostMessage(0xa1,0xa,0xffff0007)")
}

func TestCursorImeAndAttention(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	f.active = testWindow
	if err := w.SetCursorGrab(true); err != nil {
		t.Error(err)
	}
	wantCalls(t, "grab", f.take(), "ClipCursor({100 100 900 700})")
	if err := w.SetCursorGrab(false); err != nil {
		t.Error(err)
	}
	wantCalls(t, "let go", f.take(), "ClipCursor(nil)")
	f.send(WM_MOUSEMOVE, 0, 0)
	f.take()
	w.SetCursorVisible(false)
	wantCalls(t, "hide", f.take(), "ShowCursor(false)")
	f.expect(WM_MOUSELEAVE, 0, 0, 0, "ShowCursor(true)", "* CursorLeft")
	w.SetCursorVisible(true)
	f.noClient = true
	if err := w.SetCursorGrab(true); err == nil {
		t.Error("no error")
	}
	f.noClient = false
	f.take()

	f.pos = POINT{3, -4}
	if p, err := w.CursorPosition(); err != nil || p.X != 3 || p.Y != -4 {
		t.Errorf("cursor at %v, %v", p, err)
	}
	w.state.scaleFactor = 2
	if err := w.SetCursorPosition(dpi.LogicalPosition{X: 10, Y: 20}); err != nil {
		t.Error(err)
	}
	wantCalls(t, "cursor position", f.take(), "SetCursorPos(120,140)")
	f.cursor = errFake
	if err := w.SetCursorPosition(dpi.PhysicalPosition{X: 1, Y: 2}); !errors.Is(err, errFake) {
		t.Errorf("error %v", err)
	}
	f.take()
	f.noOrigin = true
	if err := w.SetCursorPosition(dpi.PhysicalPosition{}); err == nil {
		t.Error("no error")
	}
	f.noOrigin = false

	if err := w.SetImePosition(dpi.LogicalPosition{X: 1, Y: 2}); err != nil {
		t.Error(err)
	}
	wantCalls(t, "no input method", f.take())
	f.settings[1000] = 1
	f.kbd.imeHimc = 0x77
	if err := w.SetImePosition(dpi.LogicalPosition{X: 1, Y: 2}); err != nil {
		t.Error(err)
	}
	wantCalls(t, "input method", f.take(),
		"Composition(0x77,{DwStyle:2 PtCurrentPos:{X:2 Y:4} RcArea:{Left:0 Top:0 Right:0 Bottom:0}})",
		"Candidate(0x77,{DwIndex:0 DwStyle:64 PtCurrentPos:{X:2 Y:4} RcArea:{Left:0 Top:0 Right:0 Bottom:0}})")
	if f.kbd.imeReleases != 1 {
		t.Errorf("%d contexts released", f.kbd.imeReleases)
	}
	w.ResetDeadKeys()
	wantCalls(t, "dead keys", f.take(), "ToUnicode(0x20,0x200,true,8,0)")

	critical, informational := tao.UserAttentionTypeCritical, tao.UserAttentionTypeInformational
	w.RequestUserAttention(&critical)
	wantCalls(t, "active window", f.take())
	w.state.windowFlags.Set(Minimized, true)
	w.RequestUserAttention(&critical)
	wantCalls(t, "minimized window", f.take(), "Flash(0xf,4294967295)")
	w.state.windowFlags.Set(Minimized, false)
	f.active = 0
	w.RequestUserAttention(&informational)
	w.RequestUserAttention(nil)
	wantCalls(t, "other window", f.take(), "Flash(0x2,4)", "Flash(0x0,0)")

	w.state.scaleFactor = -1
	if w.SetImePosition(dpi.LogicalPosition{}) == nil || w.SetCursorPosition(dpi.LogicalPosition{}) == nil {
		t.Error("invalid scale factor accepted")
	}
}

func TestNewMethodsAfterAClose(t *testing.T) {
	methods := func(w *Window) map[string]func() error {
		critical := tao.UserAttentionTypeCritical
		return map[string]func() error{
			"icon":      func() error { w.SetCursorIcon(tao.CursorIconHand); return ErrWindowClosed },
			"grab":      func() error { return w.SetCursorGrab(true) },
			"visible":   func() error { w.SetCursorVisible(false); return ErrWindowClosed },
			"cursor":    func() error { return w.SetCursorPosition(dpi.PhysicalPosition{}) },
			"drag":      func() error { w.DragWindow(); return ErrWindowClosed },
			"begin":     func() error { w.BeginResizeDrag(1, 2, 3, 4); return ErrWindowClosed },
			"ime":       func() error { return w.SetImePosition(dpi.PhysicalPosition{}) },
			"attention": func() error { w.RequestUserAttention(&critical); return ErrWindowClosed },
		}
	}
	f := installProcFake(t)
	w := f.create(nil)
	f.settings[1000] = 1
	w.Close()
	f.take()
	for name, method := range methods(w) {
		if err := method(); !errors.Is(err, ErrWindowClosed) {
			t.Errorf("%s: error %v", name, err)
		}
		wantCalls(t, name, f.take())
	}

	// Closed while the function is queued, or by what a call sends.
	for name := range methods(w) {
		if name == "cursor" || name == "ime" || name == "icon" {
			continue // these have nothing after a call that sends messages
		}
		f := installProcFake(t)
		w := f.create(nil)
		w.hooks.ExecuteInThread = func(run func()) error { w.Close(); run(); return nil }
		w.hooks.PostToThread = w.hooks.ExecuteInThread
		f.during = func(call string) {
			if call == "ReleaseCapture" {
				w.Close()
			}
		}
		if err := methods(w)[name](); !errors.Is(err, ErrWindowClosed) {
			t.Errorf("%s: error %v", name, err)
		}
		calls := f.take()
		if n := len(calls); n == 0 || calls[n-1] != fmt.Sprintf("PostMessage(%#x,0x0,0x0)", destroyMsg) || n > 2 || n == 2 && calls[0] != "ReleaseCapture" {
			t.Errorf("%s: calls %q", name, calls)
		}
	}
	// The same between ReleaseCapture and the message.
	f = installProcFake(t)
	w = f.create(nil)
	f.during = func(call string) {
		if call == "ReleaseCapture" {
			w.Close()
		}
	}
	w.DragWindow()
	wantCalls(t, "drag", f.take(), "ReleaseCapture", fmt.Sprintf("PostMessage(%#x,0x0,0x0)", destroyMsg))
}

const releaseMedium = "ReleaseStgMedium(1,0xd0,0xe0)"

func TestDropTarget(t *testing.T) {
	f := installProcFake(t)
	f.create(nil)
	h := f.target
	if h.DragOver() != DROPEFFECT_NONE {
		t.Error("effect before a drag")
	}
	h.DragLeave()
	wantCalls(t, "leave without files", f.take())

	f.files = []string{`C:\a.txt`, "?", `C:\한😀`, ""}
	if h.DragEnter(0xDA) != DROPEFFECT_COPY || h.DragOver() != DROPEFFECT_COPY {
		t.Error("effect")
	}
	wantCalls(t, "enter", f.take(), `* HoveredFile(C:\a.txt)`, "* HoveredFile(\xed\xa0\x80)", `* HoveredFile(C:\한😀)`, "* HoveredFile()", releaseMedium)
	h.DragLeave()
	wantCalls(t, "leave", f.take(), "* HoveredFileCancelled")
	f.files = f.files[:1]
	h.Drop(0xDA)
	wantCalls(t, "drop", f.take(), `* DroppedFile(C:\a.txt)`, releaseMedium)

	for _, hr := range []uint32{DV_E_FORMATETC, 0x80004005} {
		f.hdropResult = hr
		if h.DragEnter(0xDA) != DROPEFFECT_NONE || h.DragOver() != DROPEFFECT_NONE {
			t.Error("effect of something else")
		}
		h.DragLeave()
		h.Drop(0xDA)
	}
	f.hdropResult = 0
	if h.DragEnter(0) != DROPEFFECT_NONE {
		t.Error("effect of nothing")
	}
	h.Drop(0)
	wantCalls(t, "no files", f.take())

	if got := osStringFromWide([]uint16{0xD83D, 0xDE00, 0xD83D, 'a', 0xDE00, 0}); got != "😀\xed\xa0\xbda\xed\xb8\x80\x00" {
		t.Errorf("name %q", got)
	}
}

type quitFake struct {
	*procFake
	posted HWND
}

func (f *quitFake) PostMessage(h HWND, msg uint32, w, l uintptr) bool {
	if msg == DestroyMsgID() {
		f.posted = h
	}
	return f.procFake.PostMessage(h, msg, w, l)
}

func (f *quitFake) PeekMessage(m *MSG, h HWND, lo, hi, remove uint32) bool {
	if h == f.posted && lo == DestroyMsgID() && hi == lo && remove == PM_REMOVE {
		*m = MSG{Hwnd: h, Message: lo}
		f.posted = 0
		return true
	}
	return f.procFake.PeekMessage(m, h, lo, hi, remove)
}

func TestCloseAfterPump(t *testing.T) {
	f := &quitFake{procFake: installProcFake(t)}
	sys = f
	w := f.create(nil)
	f.loop.target.runner.resetRunner()
	w.Close()
	if !f.live[w.hwnd] {
		t.Fatal("Close was synchronous")
	}
	f.loop.Close()
	if f.posted != 0 {
		t.Fatal("destroy message left in the queue")
	}
	if f.live[w.hwnd] || windowDataOf(w.hwnd) != nil {
		t.Fatal("HWND still alive after loop.Close")
	}
}
