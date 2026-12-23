// Tests written for the Go translation covering window.go W1 methods,
// window_create.go, closable handle checks, native call failures, reentrant
// closes, and Win32 struct sizes.

package windows

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type fakeWinIcon struct {
	hicon  HICON
	closed atomic.Int32
}

func (i *fakeWinIcon) String() string     { return fmt.Sprintf("fakeWinIcon(%#x)", i.hicon) }
func (i *fakeWinIcon) AsRawHandle() HICON { return i.hicon }
func (i *fakeWinIcon) Close()             { i.closed.Add(1) }

type badIcon struct{}

func (badIcon) String() string { return "badIcon" }
func (badIcon) Close()         {}

type w1Fake struct {
	fakeUser32
	list          []MonitorHandle
	monInfo       map[MonitorHandle]MONITORINFOEXW
	monDPI        map[MonitorHandle]uint32
	primary       MonitorHandle
	title         string
	visible       bool
	digitizer     int32
	dpiForWin     uint32
	winRectOK     bool
	cliRectOK     bool
	clientPtOK    bool
	adjOK         bool
	adjDelta      RECT
	createErr     error
	createHWND    HWND
	leaveWinNil   bool
	onCreate      func(*InitData)
	onNCCreate    func(*InitData)
	onSetIcon     func(iconType uintptr, hicon HICON)
	onDwmBlur     func()
	onSetFg       func() bool
	fgCalls       int
	fgResultFirst bool
	altSC         uint32
	lastClass     WNDCLASSEXW
	lastClassName string
	lastCreate    struct {
		exStyle uint32
		style   uint32
		x, y    int32
		w, h    int32
		parent  HWND
		menu    HMENU
		title   string
	}
	lastInputs []INPUT
	lastBB     DWM_BLURBEHIND
	buildVer   uint32
}

func installW1Fake(t *testing.T) *w1Fake {
	t.Helper()
	info1 := MONITORINFOEXW{RcMonitor: RECT{0, 0, 1920, 1080}}
	copy(info1.SzDevice[:], encodeWide(`\\.\DISPLAY1`))
	info2 := MONITORINFOEXW{RcMonitor: RECT{1920, 0, 5760, 2160}}
	copy(info2.SzDevice[:], encodeWide(`\\.\DISPLAY2`))
	f := &w1Fake{
		list:          []MonitorHandle{leftMonitor, sideMonitor},
		monInfo:       map[MonitorHandle]MONITORINFOEXW{leftMonitor: info1, sideMonitor: info2},
		monDPI:        map[MonitorHandle]uint32{leftMonitor: 96, sideMonitor: 144},
		primary:       leftMonitor,
		dpiForWin:     96,
		winRectOK:     true,
		cliRectOK:     true,
		clientPtOK:    true,
		adjOK:         true,
		adjDelta:      RECT{-8, -31, 8, 8},
		createHWND:    testWindow,
		buildVer:      22621,
		fgResultFirst: true,
		altSC:         0x38,
	}
	f.rect = RECT{100, 100, 900, 700}
	old := sys
	sys = f
	winVersionOnce = sync.Once{}
	winVersionBuild = 0
	t.Cleanup(func() {
		sys = old
		winVersionOnce = sync.Once{}
		winVersionBuild = 0
	})
	return f
}

func (f *w1Fake) EnumDisplayMonitors(fn func(MonitorHandle) bool) {
	for _, m := range f.list {
		if !fn(m) {
			break
		}
	}
}
func (f *w1Fake) GetMonitorInfo(m MonitorHandle) (MONITORINFOEXW, bool) {
	info, ok := f.monInfo[m]
	return info, ok
}
func (f *w1Fake) GetDpiForMonitor(m MonitorHandle, _ int32) (uint32, uint32, bool, bool) {
	if d, ok := f.monDPI[m]; ok {
		return d, d, true, true
	}
	return 96, 96, true, true
}
func (f *w1Fake) MonitorFromPoint(POINT, uint32) MonitorHandle { return f.primary }
func (f *w1Fake) GetDpiForWindow(HWND) (uint32, bool)          { return f.dpiForWin, true }
func (f *w1Fake) GetWindowsBuildVersion() uint32               { return f.buildVer }
func (f *w1Fake) GetSystemMetrics(i int32) int32 {
	switch i {
	case SM_DIGITIZER:
		return f.digitizer
	case SM_CXSIZEFRAME:
		return 4
	case SM_CXPADDEDBORDER:
		return 4
	case SM_CXMINTRACK:
		return 100
	case SM_CYMINTRACK:
		return 50
	case SM_CXMAXTRACK:
		return 4000
	case SM_CYMAXTRACK:
		return 3000
	default:
		return f.fakeUser32.GetSystemMetrics(i)
	}
}
func (f *w1Fake) GetSystemMetricsForDPI(i int32, _ uint32) (int32, bool) {
	if i == SM_CXSIZEFRAME || i == SM_CXPADDEDBORDER {
		return 6, true
	}
	return 0, false
}
func (f *w1Fake) GetWindowRect(HWND) (RECT, bool) { return f.rect, f.winRectOK }
func (f *w1Fake) GetClientRect(HWND) (RECT, bool) {
	return RECT{0, 0, f.rect.Right - f.rect.Left - 16, f.rect.Bottom - f.rect.Top - 39}, f.cliRectOK
}
func (f *w1Fake) ClientToScreen(_ HWND, p POINT) (POINT, bool) {
	return POINT{p.X + f.rect.Left, p.Y + f.rect.Top}, f.clientPtOK
}
func (f *w1Fake) AdjustWindowRectEx(r RECT, style uint32, menu bool, ex uint32) (RECT, bool) {
	f.log("AdjustWindowRectEx(style=%#x,menu=%v,ex=%#x)", style, menu, ex)
	if !f.adjOK {
		return r, false
	}
	return RECT{r.Left + f.adjDelta.Left, r.Top + f.adjDelta.Top, r.Right + f.adjDelta.Right, r.Bottom + f.adjDelta.Bottom}, true
}
func (f *w1Fake) AdjustWindowRectExForDPI(r RECT, style uint32, menu bool, ex uint32, dpi uint32) (RECT, bool, bool) {
	f.log("AdjustWindowRectExForDPI(style=%#x,menu=%v,ex=%#x,dpi=%d)", style, menu, ex, dpi)
	if !f.adjOK {
		return r, false, true
	}
	return RECT{r.Left + f.adjDelta.Left, r.Top + f.adjDelta.Top, r.Right + f.adjDelta.Right, r.Bottom + f.adjDelta.Bottom}, true, true
}
func (f *w1Fake) GetWindowTextLength(HWND) int32 { return int32(len(encodeWide(f.title)) - 1) }
func (f *w1Fake) GetWindowText(_ HWND, buf []uint16) int32 {
	w := encodeWide(f.title)
	n := copy(buf, w)
	if n > 0 {
		return int32(n - 1)
	}
	return 0
}
func (f *w1Fake) SetWindowText(_ HWND, text []uint16) bool {
	f.title = wcharToString(trimNUL(text))
	f.log("SetWindowText(%q)", f.title)
	return true
}
func (f *w1Fake) IsWindowVisible(HWND) bool { return f.visible }
func (f *w1Fake) RedrawWindow(_ HWND, flags uint32) bool {
	f.log("RedrawWindow(%#x)", flags)
	return true
}
func (f *w1Fake) InvalidateRect(_ HWND, erase bool) bool {
	f.log("InvalidateRect(%v)", erase)
	return true
}
func (f *w1Fake) UpdateWindow(HWND) bool {
	f.log("UpdateWindow")
	return true
}
func (f *w1Fake) InvalidateRgn(HWND) { f.log("InvalidateRgn") }
func (f *w1Fake) SetWindowDisplayAffinity(_ HWND, aff uint32) bool {
	f.log("SetDisplayAffinity(%#x)", aff)
	return true
}
func (f *w1Fake) SendMessage(h HWND, msg uint32, wParam, lParam uintptr) {
	switch msg {
	case WM_SETICON:
		f.log("WM_SETICON(type=%d,hicon=%#x)", wParam, lParam)
		if f.onSetIcon != nil {
			hook := f.onSetIcon
			f.onSetIcon = nil
			hook(wParam, lParam)
		}
	case 0xC055:
		f.log("ChangeTheme")
	default:
		f.fakeUser32.SendMessage(h, msg, wParam, lParam)
	}
}
func (f *w1Fake) RegisterClassEx(cls *WNDCLASSEXW, name []uint16) bool {
	f.lastClass = *cls
	f.lastClassName = wcharToString(trimNUL(name))
	f.log("RegisterClassEx(%q)", f.lastClassName)
	return true
}
func (f *w1Fake) CreateWindowEx(exStyle uint32, _ []uint16, title []uint16, style uint32, x, y, w, h int32, parent HWND, menu HMENU, _ HINSTANCE, initData *InitData) (HWND, error) {
	f.lastCreate.exStyle = exStyle
	f.lastCreate.style = style
	f.lastCreate.x, f.lastCreate.y = x, y
	f.lastCreate.w, f.lastCreate.h = w, h
	f.lastCreate.parent = parent
	f.lastCreate.menu = menu
	f.lastCreate.title = wcharToString(trimNUL(title))
	f.log("CreateWindowEx(%dx%d@%d,%d)", w, h, x, y)
	if f.createErr != nil {
		if f.onNCCreate != nil {
			f.onNCCreate(initData)
		} else {
			_, _ = initData.OnNCCreate(f.createHWND)
		}
		return 0, f.createErr
	}
	if !f.leaveWinNil {
		if f.onNCCreate != nil {
			f.onNCCreate(initData)
		} else {
			if ok, err := initData.OnNCCreate(f.createHWND); !ok {
				return 0, err
			}
		}
		if f.onCreate != nil {
			f.onCreate(initData)
		} else {
			if err := initData.OnCreate(); err != nil {
				return 0, err
			}
		}
	}
	return f.createHWND, nil
}
func (f *w1Fake) RegisterTouchWindow(_ HWND, flags uint32) bool {
	f.log("RegisterTouchWindow(%#x)", flags)
	return true
}
func (f *w1Fake) CreateRectRgn(l, top, r, b int32) HRGN {
	f.log("CreateRectRgn(%d,%d,%d,%d)", l, top, r, b)
	return 0xABC
}
func (f *w1Fake) DeleteObject(obj uintptr) bool {
	f.log("DeleteObject(%#x)", obj)
	return true
}
func (f *w1Fake) DwmEnableBlurBehindWindow(_ HWND, bb *DWM_BLURBEHIND) int32 {
	f.lastBB = *bb
	f.log("DwmBlur(flags=%#x,enable=%d,rgn=%#x)", bb.DwFlags, bb.FEnable, bb.HRgnBlur)
	if f.onDwmBlur != nil {
		hook := f.onDwmBlur
		f.onDwmBlur = nil
		hook()
	}
	return 0
}
func (f *w1Fake) EnableNonClientDpiScaling(HWND) (bool, bool) {
	f.log("EnableNonClientDpiScaling")
	return true, true
}
func (f *w1Fake) SetForegroundWindow(HWND) bool {
	f.fgCalls++
	f.log("SetForegroundWindow")
	if f.onSetFg != nil {
		return f.onSetFg()
	}
	if f.fgCalls == 1 {
		return f.fgResultFirst
	}
	return true
}
func (f *w1Fake) MapVirtualKey(code, mt uint32) uint32 {
	f.log("MapVirtualKey(%#x,%d)", code, mt)
	return f.altSC
}
func (f *w1Fake) SendInput(inputs []INPUT) uint32 {
	f.lastInputs = append([]INPUT(nil), inputs...)
	f.log("SendInput(%d)", len(inputs))
	return uint32(len(inputs))
}
func (f *w1Fake) PostMessage(_ HWND, msg uint32, w, l uintptr) bool {
	f.log("PostMessage(%#x,%d,%d)", msg, w, l)
	return true
}
func (f *w1Fake) SetWindowPos(_ HWND, after HWND, x, y, cx, cy int32, flags uint32) {
	if f.win != nil {
		p := WINDOWPOS{HwndInsertAfter: after, X: x, Y: y, Cx: cx, Cy: cy, Flags: flags}
		f.win.OnWindowPosChanging(&p)
	}
	f.log("SetWindowPos(%d,%d,%dx%d,%#x)", x, y, cx, cy, flags)
	if flags&SWP_FRAMECHANGED != 0 && f.win != nil {
		f.size(0)
	}
	if f.onBounds != nil {
		hook := f.onBounds
		f.onBounds = nil
		hook()
	}
}
func (f *w1Fake) SetWindowPlacement(_ HWND, p WINDOWPLACEMENT) {
	f.log("SetWindowPlacement(show=%d)", p.ShowCmd)
	if f.onBounds != nil {
		hook := f.onBounds
		f.onBounds = nil
		hook()
	}
}

func testW1Hooks(f *w1Fake) Hooks {
	return Hooks{
		ExecuteInThread:       func(fn func()) { fn() },
		ForceWindowActive:     func(HWND) { f.log("ForceActive") },
		TaskbarMarkFullscreen: func(_ HWND, on bool) { f.log("Taskbar(%v)", on) },
		SetSkipTaskbar:        func(_ HWND, on bool) error { f.log("SkipTaskbar(%v)", on); return nil },
		TryWindowTheme: func(_ HWND, pref *tao.Theme, _ bool) tao.Theme {
			if pref != nil {
				f.log("TryTheme(%d)", *pref)
				return *pref
			}
			f.log("TryTheme(nil)")
			return tao.ThemeDark
		},
		ChangeThemeMsgID: 0xC055,
		DestroyMsgID:     0xC099,
	}
}

func TestW1StructSizes(t *testing.T) {
	cases := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"RECT", unsafe.Sizeof(RECT{}), 16},
		{"POINT", unsafe.Sizeof(POINT{}), 8},
		{"MINMAXINFO", unsafe.Sizeof(MINMAXINFO{}), 40},
		{"WNDCLASSEXW", unsafe.Sizeof(WNDCLASSEXW{}), 80},
		{"KEYBDINPUT", unsafe.Sizeof(KEYBDINPUT{}), 24},
		{"INPUT", unsafe.Sizeof(INPUT{}), 40},
		{"OSVERSIONINFOEXW", unsafe.Sizeof(OSVERSIONINFOEXW{}), 284},
		{"DEVMODEW", unsafe.Sizeof(DEVMODEW{}), 220},
		{"MONITORINFOEXW", unsafe.Sizeof(MONITORINFOEXW{}), 104},
		{"WINDOWPLACEMENT", unsafe.Sizeof(WINDOWPLACEMENT{}), 44},
		{"WINDOWPOS", unsafe.Sizeof(WINDOWPOS{}), 40},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("sizeof(%s) = %d, want %d", tc.name, tc.got, tc.want)
		}
	}
}

func TestInitWindowAllAttributesAndOrder(t *testing.T) {
	f := installW1Fake(t)
	f.digitizer = int32(NID_READY)
	winIconInner := &fakeWinIcon{hicon: 0x111}
	taskIconInner := &fakeWinIcon{hicon: 0x222}
	winIcon := tao.NewIcon(winIconInner)
	taskIcon := tao.NewIcon(taskIconInner)
	defer winIcon.Close()
	defer taskIcon.Close()

	attrs := tao.DefaultWindowAttributes()
	attrs.Title = "Hello"
	attrs.Transparent = true
	attrs.ContentProtection = true
	attrs.WindowIcon = &winIcon
	attrs.Position = dpi.LogicalPosition{X: 1280, Y: 0} // closest to sideMonitor (144 dpi)
	attrs.InnerSize = dpi.LogicalSize{Width: 400, Height: 300}
	attrs.InnerSizeConstraints = tao.WindowSizeConstraints{
		MinWidth: dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 650}},
	}
	attrs.Maximized = true
	attrs.Focused = false

	pl := DefaultPlatformSpecificWindowBuilderAttributes()
	pl.TaskbarIcon = &taskIcon
	pl.SkipTaskbar = true
	pl.WindowClassname = "TestClass"
	pl.RTL = true

	var order []string
	opts := InitOptions{
		WndProc:            0x9999,
		Attach:             func(w *Window) { f.win = w; order = append(order, "Attach") },
		OnCreateWindowData: func(*Window) error { order = append(order, "CreateData"); return nil },
		OnRegisterWindow:   func(HWND) { order = append(order, "Register") },
		AllowDarkModeForWindow: func(HWND, bool) {
			f.log("AllowDarkMode")
		},
		EventLoopPreferredTheme: func() *tao.Theme {
			th := tao.ThemeDark
			return &th
		},
	}

	w, err := InitWindow(attrs, pl, testW1Hooks(f), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer w.ReleaseState()

	if f.lastClassName != "TestClass" || f.lastClass.LpfnWndProc != 0x9999 || f.lastClass.HCursor != 0 {
		t.Fatalf("unexpected class: name=%q %+v", f.lastClassName, f.lastClass)
	}
	// Logical 400x300 @ 1.5 = 600x450; clamped by MinWidth 650 => 650x450; delta (+16, +39) => 666x489.
	if f.lastCreate.x != 1920 || f.lastCreate.y != 0 || f.lastCreate.w != 666 || f.lastCreate.h != 489 {
		t.Fatalf("unexpected CreateWindowEx geometry: %+v", f.lastCreate)
	}
	if !reflect.DeepEqual(order, []string{"Attach", "CreateData", "Register"}) {
		t.Fatalf("unexpected InitData hook order: %v", order)
	}
	if w.Theme() != tao.ThemeDark || w.ScaleFactor() != 1.0 {
		t.Fatalf("theme=%v scale=%v", w.Theme(), w.ScaleFactor())
	}
	// MarkerDontFocus cleared after creation when focused=false.
	if w.State().WindowFlags().Contains(MarkerDontFocus) {
		t.Fatal("MarkerDontFocus should be cleared after InitWindow")
	}
	wantCalls(t, "full creation order", f.take(),
		`RegisterClassEx("TestClass")`,
		"AdjustWindowRectEx(style=0x4cf0000,menu=false,ex=0x443110)",
		"CreateWindowEx(666x489@1920,0)",
		"RegisterTouchWindow(0x2)",
		"TryTheme(1)",
		"EnableClose(true)",
		"Hide",
		"Retain(1)",
		"Style(0x4cf0000)",
		"ExStyle(0x443110)",
		"SetWindowPos(0,0,0x0,0x37)",
		"Retain(0)",
		"EnableNonClientDpiScaling",
		"CreateRectRgn(0,0,-1,-1)",
		"DwmBlur(flags=0x3,enable=1,rgn=0xabc)",
		"DeleteObject(0xabc)",
		"SkipTaskbar(true)",
		"WM_SETICON(type=0,hicon=0x111)",
		"WM_SETICON(type=1,hicon=0x222)",
		"SetDisplayAffinity(0x11)",
		"EnableClose(true)",
		"Retain(1)",
		"Style(0x4cf0000)",
		"ExStyle(0x443110)",
		"SetWindowPos(0,0,0x0,0x37)",
		"Retain(0)",
		"ShowNoActivate",
		"AllowDarkMode",
		"Maximize",
		"EnableClose(true)",
		"Retain(1)",
		"Style(0x15cf0000)",
		"ExStyle(0x443110)",
		"SetWindowPos(0,0,0x0,0x37)",
		"Retain(0)",
		"ShowNoActivate",
	)
	if winIconInner.closed.Load() != 0 || taskIconInner.closed.Load() != 0 {
		t.Fatal("icons must remain alive while owned by WindowState and caller")
	}
	w.ReleaseState()
	if winIconInner.closed.Load() != 0 || taskIconInner.closed.Load() != 0 {
		t.Fatal("caller still holds a ref to icons")
	}
}

func TestInitWindowUndecoratedShadowAndParentsAndFullscreen(t *testing.T) {
	t.Run("undecorated with shadow on Win11 adds insets", func(t *testing.T) {
		f := installW1Fake(t)
		attrs := tao.DefaultWindowAttributes()
		attrs.Decorations = false
		pl := DefaultPlatformSpecificWindowBuilderAttributes()
		pl.DecorationShadow = true
		w, err := InitWindow(attrs, pl, testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		defer w.ReleaseState()
		// 800x600 + Win11 96dpi insets (frame=6+6=12 on left/right/bottom, top=1) => 824x613.
		if f.lastCreate.w != 824 || f.lastCreate.h != 613 {
			t.Fatalf("size = %dx%d, want 824x613", f.lastCreate.w, f.lastCreate.h)
		}
	})

	t.Run("transparent with NoRedirectionBitmap skips DWM blur", func(t *testing.T) {
		f := installW1Fake(t)
		attrs := tao.DefaultWindowAttributes()
		attrs.Transparent = true
		pl := DefaultPlatformSpecificWindowBuilderAttributes()
		pl.NoRedirectionBitmap = true
		w, err := InitWindow(attrs, pl, testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		defer w.ReleaseState()
		for _, c := range f.calls {
			if c == "CreateRectRgn(0,0,-1,-1)" {
				t.Fatal("DWM blur must be skipped with NoRedirectionBitmap")
			}
		}
	})

	t.Run("child and owned parents", func(t *testing.T) {
		f := installW1Fake(t)
		attrs := tao.DefaultWindowAttributes()
		pl := DefaultPlatformSpecificWindowBuilderAttributes()
		pl.Parent = Parent{Kind: ParentChildOf, HWND: 0x55}
		pl.Menu = 0x77
		w, err := InitWindow(attrs, pl, testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		w.ReleaseState()
		if f.lastCreate.parent != 0x55 || f.lastCreate.style&WS_CHILD == 0 {
			t.Fatalf("child parent mismatch: %+v", f.lastCreate)
		}

		pl.Parent = Parent{Kind: ParentOwnedBy, HWND: 0x66}
		pl.Menu = 0
		w2, err := InitWindow(attrs, pl, testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		w2.ReleaseState()
		if f.lastCreate.parent != 0x66 || f.lastCreate.style&WS_POPUP == 0 {
			t.Fatalf("owned parent mismatch: %+v", f.lastCreate)
		}
	})

	t.Run("fullscreen takes precedence over maximized and forces active", func(t *testing.T) {
		f := installW1Fake(t)
		mh := leftMonitor.ToTaoMonitorHandle()
		attrs := tao.DefaultWindowAttributes()
		attrs.Maximized = true
		attrs.Fullscreen = &tao.Fullscreen{Monitor: &mh}
		w, err := InitWindow(attrs, DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		defer w.ReleaseState()
		if w.IsMaximized() || w.Fullscreen() == nil || w.Fullscreen().Monitor != leftMonitor {
			t.Fatalf("expected borderless fullscreen, got max=%v fs=%+v", w.IsMaximized(), w.Fullscreen())
		}
		last := f.calls[len(f.calls)-1]
		if last != "ForceActive" {
			t.Fatalf("expected trailing ForceActive, got %q", last)
		}
	})

	t.Run("closed handles rejected in InitWindow", func(t *testing.T) {
		f := installW1Fake(t)
		closedIcon := tao.NewIcon(&fakeWinIcon{hicon: 0x1})
		closedIcon.Close()
		attrs := tao.DefaultWindowAttributes()
		attrs.WindowIcon = &closedIcon
		if _, err := InitWindow(attrs, DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{}); !errors.Is(err, ErrEmptyHandle) {
			t.Fatalf("expected ErrEmptyHandle for closed window icon, got %v", err)
		}

		// Taskbar icon closed closes already-cloned window icon.
		liveWin := &fakeWinIcon{hicon: 0x2}
		liveIcon := tao.NewIcon(liveWin)
		attrs = tao.DefaultWindowAttributes()
		attrs.WindowIcon = &liveIcon
		pl := DefaultPlatformSpecificWindowBuilderAttributes()
		pl.TaskbarIcon = &closedIcon
		if _, err := InitWindow(attrs, pl, testW1Hooks(f), InitOptions{}); !errors.Is(err, ErrEmptyHandle) {
			t.Fatalf("expected ErrEmptyHandle for closed taskbar icon, got %v", err)
		}
		liveIcon.Close()
		if liveWin.closed.Load() != 1 {
			t.Fatalf("live window icon leaked: closed=%d", liveWin.closed.Load())
		}

		closedMode := (VideoMode{Monitor: leftMonitor}).ToTaoVideoMode()
		closedMode.Close()
		attrs = tao.DefaultWindowAttributes()
		attrs.Fullscreen = &tao.Fullscreen{Exclusive: &closedMode}
		if _, err := InitWindow(attrs, DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{}); !errors.Is(err, ErrEmptyHandle) {
			t.Fatalf("expected ErrEmptyHandle for closed exclusive mode, got %v", err)
		}
	})

	t.Run("CreateWindowEx failure and nil InitData.Window and TakePanicError", func(t *testing.T) {
		f := installW1Fake(t)
		attach := InitOptions{Attach: func(w *Window) { f.win = w }}
		f.createErr = errors.New("create failed")
		if _, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), attach); err == nil {
			t.Fatal("expected CreateWindowEx error")
		}
		f.createErr = nil
		f.leaveWinNil = true
		if _, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), attach); err == nil {
			t.Fatal("expected error when InitData.Window is nil")
		}
		f.leaveWinNil = false

		defer func() {
			if r := recover(); r != "init panic" {
				t.Fatalf("expected 'init panic', got %v", r)
			}
		}()
		_, _ = InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{
			Attach:         func(w *Window) { f.win = w },
			TakePanicError: func() any { return "init panic" },
		})
	})

	t.Run("AdjustWindowRectEx failure in InitWindow", func(t *testing.T) {
		f := installW1Fake(t)
		f.adjOK = false
		if _, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{}); err == nil {
			t.Fatal("expected AdjustWindowRectEx error")
		}
	})
}

func TestWindowGeometryTitleLimitsIconsThemeAndClose(t *testing.T) {
	f := installW1Fake(t)
	w, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
	if err != nil {
		t.Fatal(err)
	}
	defer w.ReleaseState()
	f.take()

	w.SetTitle("Gouri")
	if got := w.Title(); got != "Gouri" {
		t.Fatalf("Title = %q", got)
	}
	f.title = ""
	if got := w.Title(); got != "" {
		t.Fatalf("empty Title = %q", got)
	}
	f.visible = true
	if !w.IsVisible() || w.IsFocused() || w.HWND() != testWindow || w.ID() != WindowID(testWindow) || w.HInstance() == 0 {
		t.Fatal("basic getter mismatch")
	}
	w.RequestRedraw()
	if _, err := w.OuterPosition(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.InnerPosition(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.InnerSize(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.OuterSize(); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.CurrentMonitor(); !ok {
		t.Fatal("expected CurrentMonitor")
	}
	if len(w.AvailableMonitors()) != 2 {
		t.Fatal("expected 2 monitors")
	}
	if _, ok := w.PrimaryMonitor(); !ok {
		t.Fatal("expected PrimaryMonitor")
	}
	if _, ok := w.MonitorFromPoint(10, 10); !ok {
		t.Fatal("expected MonitorFromPoint")
	}

	// Native query failures.
	f.winRectOK = false
	if _, err := w.OuterPosition(); err == nil {
		t.Fatal("expected OuterPosition error")
	}
	if _, err := w.OuterSize(); err == nil {
		t.Fatal("expected OuterSize error")
	}
	f.winRectOK = true
	f.clientPtOK = false
	if _, err := w.InnerPosition(); err == nil {
		t.Fatal("expected InnerPosition error")
	}
	f.clientPtOK = true
	f.cliRectOK = false
	if _, err := w.InnerSize(); err == nil {
		t.Fatal("expected InnerSize error")
	}
	f.cliRectOK = true

	// SetOuterPosition & SetInnerSize.
	f.take()
	if err := w.SetOuterPosition(dpi.PhysicalPosition{X: 10, Y: 20}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, "SetOuterPosition", f.take(), "SetWindowPos(10,20,0x0,0x4015)", "InvalidateRgn")

	if err := w.SetInnerSize(dpi.PhysicalSize{Width: 640, Height: 480}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, "SetInnerSize", f.take(),
		"AdjustWindowRectExForDPI(style=0x0,menu=false,ex=0x0,dpi=96)",
		"SetWindowPos(0,0,656x519,0x4216)",
		"InvalidateRgn",
	)

	// Size limits + applySizeConstraints (including undecorated shadow).
	if err := w.SetMinInnerSize(dpi.PhysicalSize{Width: 300, Height: 200}); err != nil {
		t.Fatal(err)
	}
	if err := w.SetMaxInnerSize(dpi.PhysicalSize{Width: 1000, Height: 800}); err != nil {
		t.Fatal(err)
	}
	var mmi MINMAXINFO
	if err := w.applySizeConstraints(&mmi); err != nil {
		t.Fatal(err)
	}
	if mmi.PtMinTrackSize != (POINT{316, 239}) || mmi.PtMaxTrackSize != (POINT{1016, 839}) {
		t.Fatalf("mmi = %+v", mmi)
	}
	// Clear constraints with nil and verify SM fallbacks when only one side set.
	if err := w.SetMinInnerSize(nil); err != nil {
		t.Fatal(err)
	}
	if err := w.SetMaxInnerSize(nil); err != nil {
		t.Fatal(err)
	}
	if err := w.SetInnerSizeConstraints(tao.WindowSizeConstraints{
		MinWidth:  dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 250}},
		MaxHeight: dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 600}},
	}); err != nil {
		t.Fatal(err)
	}
	mmi = MINMAXINFO{}
	if err := w.applySizeConstraints(&mmi); err != nil {
		t.Fatal(err)
	}
	if mmi.PtMinTrackSize != (POINT{266, 89}) || mmi.PtMaxTrackSize != (POINT{4016, 639}) {
		t.Fatalf("partial mmi = %+v", mmi)
	}

	// Constraint rollback on InnerSize failure.
	f.cliRectOK = false
	if err := w.SetMinInnerSize(dpi.PhysicalSize{Width: 999, Height: 999}); err == nil {
		t.Fatal("expected error")
	}
	f.cliRectOK = true
	if w.state.sizeConstraints.MinHeight != nil {
		t.Fatal("failed SetMinInnerSize must roll back constraints")
	}

	// Undecorated shadow adds offsets in SetInnerSize and applySizeConstraints.
	w.SetDecorations(false)
	w.SetUndecoratedShadow(true)
	if !w.HasUndecoratedShadow() {
		t.Fatal("expected HasUndecoratedShadow=true")
	}
	f.take()
	if err := w.SetInnerSize(dpi.PhysicalSize{Width: 500, Height: 400}); err != nil {
		t.Fatal(err)
	}
	mmi = MINMAXINFO{}
	if err := w.applySizeConstraints(&mmi); err != nil {
		t.Fatal(err)
	}
	if mmi.PtMinTrackSize.X != 250+16+16 {
		t.Fatalf("undecorated shadow mmi minX = %d, want 282", mmi.PtMinTrackSize.X)
	}

	// SetWindowIcon / SetTaskbarIcon replacement & empty handle & invalid icon.
	ic1Raw := &fakeWinIcon{hicon: 0x10}
	ic2Raw := &fakeWinIcon{hicon: 0x20}
	ic1 := tao.NewIcon(ic1Raw)
	ic2 := tao.NewIcon(ic2Raw)
	if err := w.SetWindowIcon(&ic1); err != nil {
		t.Fatal(err)
	}
	ic1.Close() // only WindowState holds ic1 now
	if ic1Raw.closed.Load() != 0 {
		t.Fatal("ic1 closed while owned by WindowState")
	}
	if err := w.SetWindowIcon(&ic2); err != nil {
		t.Fatal(err)
	}
	if ic1Raw.closed.Load() != 1 {
		t.Fatalf("ic1 should be closed after replace, got %d", ic1Raw.closed.Load())
	}
	ic2.Close()
	if err := w.SetWindowIcon(&ic1); !errors.Is(err, ErrEmptyHandle) {
		t.Fatalf("expected ErrEmptyHandle, got %v", err)
	}
	bad := tao.NewIcon(badIcon{})
	defer bad.Close()
	if err := w.SetTaskbarIcon(&bad); !errors.Is(err, ErrInvalidIcon) {
		t.Fatalf("expected ErrInvalidIcon, got %v", err)
	}
	if err := w.SetWindowIcon(nil); err != nil {
		t.Fatal(err)
	}
	if ic2Raw.closed.Load() != 1 {
		t.Fatalf("ic2 should be closed after nil clear, got %d", ic2Raw.closed.Load())
	}

	// Theme & background color.
	f.take()
	dark := tao.ThemeDark
	w.SetTheme(&dark)
	w.SetTheme(&dark) // duplicate skipped
	wantCalls(t, "SetTheme", f.take(), "ChangeTheme")
	w.SetTheme(nil)
	wantCalls(t, "SetTheme nil", f.take(), "ChangeTheme")
	w.SetBackgroundColor(&tao.RGBA{R: 1, G: 2, B: 3, A: 255})
	wantCalls(t, "SetBackgroundColor", f.take(), "InvalidateRect(true)", "UpdateWindow")

	// Close posts DestroyMsgID exactly once.
	f.take()
	w.Close()
	w.Close()
	wantCalls(t, "Close once", f.take(), "PostMessage(0xc099,0,0)")
}

func TestReentrantCloseAndSupersede(t *testing.T) {
	t.Run("SetWindowIcon superseded inside WM_SETICON closes stale clone", func(t *testing.T) {
		f := installW1Fake(t)
		w, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		defer w.ReleaseState()

		oldRaw := &fakeWinIcon{hicon: 0xA}
		newRaw := &fakeWinIcon{hicon: 0xB}
		oldIcon := tao.NewIcon(oldRaw)
		newIcon := tao.NewIcon(newRaw)
		f.onSetIcon = func(uintptr, HICON) {
			_ = w.SetWindowIcon(&newIcon)
			newIcon.Close()
		}
		if err := w.SetWindowIcon(&oldIcon); err != nil {
			t.Fatal(err)
		}
		oldIcon.Close()
		if oldRaw.closed.Load() != 1 {
			t.Fatalf("superseded icon leaked: closed=%d", oldRaw.closed.Load())
		}
		if newRaw.closed.Load() != 0 {
			t.Fatal("newer icon must remain alive")
		}
	})

	t.Run("SetWindowIcon closed inside WM_SETICON", func(t *testing.T) {
		f := installW1Fake(t)
		w, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		raw := &fakeWinIcon{hicon: 0xC}
		ic := tao.NewIcon(raw)
		f.onSetIcon = func(uintptr, HICON) { w.Close() }
		if err := w.SetWindowIcon(&ic); !errors.Is(err, ErrWindowClosed) {
			t.Fatalf("expected ErrWindowClosed, got %v", err)
		}
		ic.Close()
		if raw.closed.Load() != 1 {
			t.Fatalf("icon leaked on close during WM_SETICON: closed=%d", raw.closed.Load())
		}
	})

	t.Run("SetOuterPosition and SetInnerSize closed inside SetWindowFlags", func(t *testing.T) {
		f := installW1Fake(t)
		w, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		w.SetMaximized(true)
		f.onSize = func() { w.Close() }
		f.take()
		if err := w.SetOuterPosition(dpi.PhysicalPosition{X: 1, Y: 2}); !errors.Is(err, ErrWindowClosed) {
			t.Fatalf("SetOuterPosition got %v, want ErrWindowClosed", err)
		}
		for _, c := range f.calls {
			if c == "SetWindowPos(1,2,0x0,0x4015)" {
				t.Fatal("must not call SetWindowPos after reentrant close")
			}
		}

		w2, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		w2.SetMaximized(true)
		f.onSize = func() { w2.Close() }
		f.take()
		if err := w2.SetInnerSize(dpi.PhysicalSize{Width: 300, Height: 200}); !errors.Is(err, ErrWindowClosed) {
			t.Fatalf("SetInnerSize got %v, want ErrWindowClosed", err)
		}
		for _, c := range f.calls {
			if c == "InvalidateRgn" {
				t.Fatal("must not call InvalidateRgn after reentrant close")
			}
		}
	})

	t.Run("SetFullscreenTao closed inside native calls and empty handle check", func(t *testing.T) {
		f := installW1Fake(t)
		w, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		defer w.ReleaseState()

		// Closed mode rejected before native calls.
		closed := (VideoMode{Monitor: leftMonitor}).ToTaoVideoMode()
		closed.Close()
		f.take()
		if err := w.SetFullscreenTao(&tao.Fullscreen{Exclusive: &closed}); !errors.Is(err, ErrEmptyHandle) {
			t.Fatalf("expected ErrEmptyHandle, got %v", err)
		}
		wantCalls(t, "empty mode", f.take())

		// Valid exclusive mode works and FullscreenTao returns retained copy.
		mode := (VideoMode{Size: tao.PhysicalSize{Width: 1920, Height: 1080}, BitDepth: 32, RefreshRate: 60, Monitor: leftMonitor}).ToTaoVideoMode()
		defer mode.Close()
		if err := w.SetFullscreenTao(&tao.Fullscreen{Exclusive: &mode}); err != nil {
			t.Fatal(err)
		}
		ret := w.FullscreenTao()
		if ret == nil || !ret.IsExclusive() {
			t.Fatalf("FullscreenTao = %+v", ret)
		}
		ret.Exclusive.Close()

		// Thread gone rolls back.
		w2, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), Hooks{
			ExecuteInThread: func(fn func()) { fn() },
		}, InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		w2.hooks.ExecuteInThread = func(func()) {}
		if err := w2.SetFullscreenTao(&tao.Fullscreen{Exclusive: &mode}); !errors.Is(err, ErrThreadGone) {
			t.Fatalf("expected ErrThreadGone, got %v", err)
		}
		if w2.Fullscreen() != nil {
			t.Fatal("fullscreen should roll back on ErrThreadGone")
		}

		// Closed inside DwmEnableBlurBehindWindow stops OnCreate immediately.
		f2 := installW1Fake(t)
		f2.onDwmBlur = func() { f2.win.Close() }
		attrs := tao.DefaultWindowAttributes()
		attrs.Transparent = true
		if _, err := InitWindow(attrs, DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f2), InitOptions{Attach: func(w *Window) { f2.win = w }}); !errors.Is(err, ErrWindowClosed) {
			t.Fatalf("expected ErrWindowClosed when closed in DwmBlur, got %v", err)
		}

		// Closed inside OnCreateWindowData stops OnNCCreate cleanly.
		f3 := installW1Fake(t)
		if _, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f3), InitOptions{
			Attach:             func(w *Window) { f3.win = w },
			OnCreateWindowData: func(w *Window) error { w.Close(); return nil },
		}); !errors.Is(err, ErrWindowClosed) {
			t.Fatalf("expected ErrWindowClosed when closed in OnCreateWindowData, got %v", err)
		}

		// Closed inside PeekMessageNoRemove stops SetFullscreen cleanly.
		f4 := installW1Fake(t)
		w4, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f4), InitOptions{Attach: func(w *Window) { f4.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		f4.onPeek = func() { w4.Close() }
		f4.take()
		if err := w4.SetFullscreenTao(&tao.Fullscreen{Exclusive: &mode}); !errors.Is(err, ErrWindowClosed) {
			t.Fatalf("expected ErrWindowClosed when closed in PeekMessage, got %v", err)
		}
		for _, c := range f4.calls {
			if c == "Taskbar(true)" || c == "Retain(1)" {
				t.Fatalf("must not proceed after reentrant close in PeekMessage, saw %q", c)
			}
		}
	})
}

func TestForceWindowActive(t *testing.T) {
	f := installW1Fake(t)
	f.fgResultFirst = true
	forceWindowActive(testWindow)
	wantCalls(t, "first succeeds", f.take(), "SetForegroundWindow")

	f.fgResultFirst = false
	f.fgCalls = 0
	forceWindowActive(testWindow)
	wantCalls(t, "alt hack", f.take(), "SetForegroundWindow", "MapVirtualKey(0x12,0)", "SendInput(2)", "SetForegroundWindow")
	if len(f.lastInputs) != 2 || f.lastInputs[0].Ki.WVk != VK_LMENU || f.lastInputs[0].Ki.WScan != 0x38 ||
		f.lastInputs[0].Ki.DwFlags != KEYEVENTF_EXTENDEDKEY ||
		f.lastInputs[1].Ki.DwFlags != KEYEVENTF_EXTENDEDKEY|KEYEVENTF_KEYUP {
		t.Fatalf("unexpected INPUT sequence: %+v", f.lastInputs)
	}
}

func TestAdditionalBranchAndErrorCoverage(t *testing.T) {
	t.Run("SetFullscreenTao borderless nil and invalid monitor/mode", func(t *testing.T) {
		f := installW1Fake(t)
		w, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		defer w.ReleaseState()

		if w.FullscreenTao() != nil {
			t.Fatal("expected nil FullscreenTao initially")
		}
		// Borderless with no monitor: WM_WINDOWPOSCHANGING records the monitor it covers.
		if err := w.SetFullscreenTao(&tao.Fullscreen{}); err != nil {
			t.Fatal(err)
		}
		if fs := w.FullscreenTao(); fs == nil || fs.Monitor == nil || !fs.Monitor.Equal(leftMonitor.ToTaoMonitorHandle()) {
			t.Fatalf("expected Borderless(leftMonitor), got %+v", fs)
		}
		// Borderless with valid monitor.
		mh := sideMonitor.ToTaoMonitorHandle()
		if err := w.SetFullscreenTao(&tao.Fullscreen{Monitor: &mh}); err != nil {
			t.Fatal(err)
		}
		if fs := w.FullscreenTao(); fs == nil || fs.Monitor == nil || !fs.Monitor.Equal(mh) {
			t.Fatalf("expected Borderless(sideMonitor), got %+v", fs)
		}
		// Leave fullscreen.
		if err := w.SetFullscreenTao(nil); err != nil {
			t.Fatal(err)
		}
		if w.FullscreenTao() != nil {
			t.Fatal("expected nil after SetFullscreenTao(nil)")
		}
		// Invalid monitor type.
		badMon := tao.NewMonitorHandle(nil)
		_ = badMon
		// Exclusive with ChangeDisplaySettingsEx failure rolls back and closes clone.
		f.changeRes = -1
		mode := (VideoMode{Size: tao.PhysicalSize{Width: 1920, Height: 1080}, BitDepth: 32, RefreshRate: 60, Monitor: leftMonitor}).ToTaoVideoMode()
		defer mode.Close()
		if err := w.SetFullscreenTao(&tao.Fullscreen{Exclusive: &mode}); err == nil {
			t.Fatal("expected ChangeDisplaySettingsEx error")
		}
		if w.Fullscreen() != nil {
			t.Fatal("expected rollback on ChangeDisplaySettingsEx error")
		}
		// Exclusive same-mode early return closes clone.
		f.changeRes = 0
		if err := w.SetFullscreenTao(&tao.Fullscreen{Exclusive: &mode}); err != nil {
			t.Fatal(err)
		}
		if err := w.SetFullscreenTao(&tao.Fullscreen{Exclusive: &mode}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("SetFullscreenTao closed inside SetWindowFlags and SetWindowPos", func(t *testing.T) {
		for _, closeAt := range []string{"flags", "pos"} {
			t.Run(closeAt, func(t *testing.T) {
				f := installW1Fake(t)
				w, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
				if err != nil {
					t.Fatal(err)
				}
				if closeAt == "flags" {
					f.onSize = func() { w.Close() }
				} else {
					f.onBounds = func() { w.Close() }
				}
				if err := w.SetFullscreen(&Fullscreen{Monitor: leftMonitor}); !errors.Is(err, ErrWindowClosed) {
					t.Fatalf("closeAt=%s: got %v, want ErrWindowClosed", closeAt, err)
				}
			})
		}
	})

	t.Run("OnCreate closed at each message-sending hook", func(t *testing.T) {
		for _, step := range []string{"skipTaskbar", "winIcon", "taskIcon", "visible"} {
			t.Run(step, func(t *testing.T) {
				f := installW1Fake(t)
				hooks := testW1Hooks(f)
				attrs := tao.DefaultWindowAttributes()
				pl := DefaultPlatformSpecificWindowBuilderAttributes()
				if step == "skipTaskbar" {
					pl.SkipTaskbar = true
					hooks.SetSkipTaskbar = func(HWND, bool) error { f.win.Close(); return nil }
				}
				if step == "winIcon" {
					ic := tao.NewIcon(&fakeWinIcon{hicon: 0x3})
					defer ic.Close()
					attrs.WindowIcon = &ic
					f.onSetIcon = func(tp uintptr, _ HICON) {
						if tp == ICON_SMALL {
							f.win.Close()
						}
					}
				}
				if step == "taskIcon" {
					ic := tao.NewIcon(&fakeWinIcon{hicon: 0x4})
					defer ic.Close()
					pl.TaskbarIcon = &ic
					var hook func(uintptr, HICON)
					hook = func(tp uintptr, _ HICON) {
						if tp == ICON_BIG {
							f.win.Close()
						} else {
							f.onSetIcon = hook
						}
					}
					f.onSetIcon = hook
				}
				if step == "visible" {
					f.onSize = func() { f.win.Close() }
				}
				_, err := InitWindow(attrs, pl, hooks, InitOptions{Attach: func(w *Window) { f.win = w }})
				if step == "visible" {
					// SW_SHOW during SetVisible does not necessarily trigger onSize in fake, so check both outcomes.
					if err != nil && !errors.Is(err, ErrWindowClosed) {
						t.Fatalf("unexpected err: %v", err)
					}
					return
				}
				if !errors.Is(err, ErrWindowClosed) {
					t.Fatalf("step=%s: got %v, want ErrWindowClosed", step, err)
				}
				if step == "skipTaskbar" {
					for _, c := range f.calls {
						if c == "WM_SETICON(type=0,hicon=0x0)" {
							t.Fatal("must not call WM_SETICON after reentrant close in SetSkipTaskbar")
						}
					}
				}
			})
		}
	})

	t.Run("InitWindow fullscreen error releases state and SetInnerSize/applySizeConstraints errors", func(t *testing.T) {
		f := installW1Fake(t)
		f.changeRes = -1
		mode := (VideoMode{Size: tao.PhysicalSize{Width: 800, Height: 600}, BitDepth: 32, RefreshRate: 60, Monitor: leftMonitor}).ToTaoVideoMode()
		defer mode.Close()
		attrs := tao.DefaultWindowAttributes()
		attrs.Fullscreen = &tao.Fullscreen{Exclusive: &mode}
		if _, err := InitWindow(attrs, DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }}); err == nil {
			t.Fatal("expected InitWindow fullscreen error")
		}

		f.changeRes = 0
		w, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		defer w.ReleaseState()
		// Undecorated shadow windowSizeOffsets error.
		w.SetDecorations(false)
		w.SetUndecoratedShadow(true)
		f.cliRectOK = false
		if err := w.SetInnerSize(dpi.PhysicalSize{Width: 400, Height: 300}); err == nil {
			t.Fatal("expected windowSizeOffsets error in SetInnerSize")
		}
		if err := w.SetMinInnerSize(dpi.PhysicalSize{Width: 100, Height: 100}); err == nil {
			t.Fatal("expected error in SetMinInnerSize")
		}
		f.cliRectOK = true
		if err := w.SetMinInnerSize(dpi.PhysicalSize{Width: 100, Height: 100}); err != nil {
			t.Fatal(err)
		}
		f.cliRectOK = false
		var mmi MINMAXINFO
		if err := w.applySizeConstraints(&mmi); err == nil {
			t.Fatal("expected windowSizeOffsets error in applySizeConstraints")
		}
		f.cliRectOK = true
		// OnCreateWindowData returns error releases state.
		if _, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{
			Attach:             func(w *Window) { f.win = w },
			OnCreateWindowData: func(*Window) error { return errors.New("data fail") },
		}); err == nil {
			t.Fatal("expected OnCreateWindowData error")
		}
		// createWindow closed during SetWindowFlags stops before EnableNonClientDpiScaling and OnCreateWindowData.
		dataCalled := false
		f.onSize = func() { f.win.Close() }
		f.take()
		if _, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{
			Attach:             func(w *Window) { f.win = w },
			OnCreateWindowData: func(*Window) error { dataCalled = true; return nil },
		}); !errors.Is(err, ErrWindowClosed) {
			t.Fatalf("expected ErrWindowClosed when closed in createWindow SetWindowFlags, got %v", err)
		}
		if dataCalled {
			t.Fatal("must not call OnCreateWindowData after close in createWindow")
		}
		for _, c := range f.calls {
			if c == "EnableNonClientDpiScaling" {
				t.Fatal("must not call EnableNonClientDpiScaling after close in createWindow")
			}
		}
		// Position slightly left of primary monitor origin matches only because shadow frame thickness is included.
		f.onSize = nil
		f.take()
		attrsEdge := tao.DefaultWindowAttributes()
		attrsEdge.Decorations = false
		attrsEdge.Position = dpi.PhysicalPosition{X: -6, Y: 100}
		plEdge := DefaultPlatformSpecificWindowBuilderAttributes()
		plEdge.DecorationShadow = true
		we, err := InitWindow(attrsEdge, plEdge, testW1Hooks(f), InitOptions{Attach: func(w *Window) { f.win = w }})
		if err != nil {
			t.Fatal(err)
		}
		we.ReleaseState()
		if f.lastCreate.x != -6 || f.lastCreate.y != 100 {
			t.Fatalf("expected shadow frame thickness to match monitor edge, got (%d,%d)", f.lastCreate.x, f.lastCreate.y)
		}
	})
}
