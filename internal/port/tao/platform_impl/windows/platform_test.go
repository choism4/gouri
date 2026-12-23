// Tests for the Windows platform builder helpers (tao 0.37.3
// src/platform/windows.rs) and WinIcon::from_path / unset_for_window
// (src/platform_impl/windows/icon.rs).

package windows

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type iconFake struct {
	w1Fake
	loadInstance HINSTANCE
	loadName     string
	loadType     uint32
	loadCX       int32
	loadCY       int32
	loadFlags    uint32
	loadHandle   HICON
	loadErr      error
	destroyed    []HICON
	sent         []sentMsg
}

type sentMsg struct {
	hwnd   HWND
	msg    uint32
	wParam uintptr
	lParam uintptr
}

func (f *iconFake) LoadImage(instance HINSTANCE, name []uint16, imgType uint32, cx, cy int32, flags uint32) (HICON, error) {
	f.loadInstance = instance
	f.loadName = wcharToString(trimNUL(name))
	f.loadType = imgType
	f.loadCX = cx
	f.loadCY = cy
	f.loadFlags = flags
	if f.loadErr != nil {
		return 0, f.loadErr
	}
	return f.loadHandle, nil
}

func (f *iconFake) DestroyIcon(h HICON) bool {
	f.destroyed = append(f.destroyed, h)
	return true
}

func (f *iconFake) SendMessage(hwnd HWND, msg uint32, wParam, lParam uintptr) {
	f.sent = append(f.sent, sentMsg{hwnd: hwnd, msg: msg, wParam: wParam, lParam: lParam})
}

func TestWindowBuilderExtWindowsReachesCreateWindowEx(t *testing.T) {
	t.Run("parent window sets WS_CHILD and parent HWND", func(t *testing.T) {
		f := installW1Fake(t)
		attrs := tao.DefaultWindowAttributes()
		pl := DefaultPlatformSpecificWindowBuilderAttributes().WithParentWindow(0x1234)
		w, err := InitWindow(attrs, pl, testW1Hooks(f), f.options())
		if err != nil {
			t.Fatalf("InitWindow: %v", err)
		}
		defer f.destroy(w)
		if f.lastCreate.parent != 0x1234 {
			t.Fatalf("parent = %#x, want 0x1234", f.lastCreate.parent)
		}
		if f.lastCreate.style&WS_CHILD == 0 {
			t.Fatalf("style = %#x missing WS_CHILD", f.lastCreate.style)
		}
		if f.lastCreate.style&WS_POPUP != 0 {
			t.Fatalf("style = %#x unexpectedly has WS_POPUP", f.lastCreate.style)
		}
		if f.lastCreate.exStyle&WS_EX_APPWINDOW != 0 {
			t.Fatalf("exStyle = %#x unexpectedly has WS_EX_APPWINDOW", f.lastCreate.exStyle)
		}
	})

	t.Run("owner window sets WS_POPUP and owner HWND", func(t *testing.T) {
		f := installW1Fake(t)
		attrs := tao.DefaultWindowAttributes()
		pl := DefaultPlatformSpecificWindowBuilderAttributes().WithOwnerWindow(0x5678)
		w, err := InitWindow(attrs, pl, testW1Hooks(f), f.options())
		if err != nil {
			t.Fatalf("InitWindow: %v", err)
		}
		defer f.destroy(w)
		if f.lastCreate.parent != 0x5678 {
			t.Fatalf("parent = %#x, want 0x5678", f.lastCreate.parent)
		}
		if f.lastCreate.style&WS_POPUP == 0 {
			t.Fatalf("style = %#x missing WS_POPUP", f.lastCreate.style)
		}
		if f.lastCreate.style&WS_CHILD != 0 {
			t.Fatalf("style = %#x unexpectedly has WS_CHILD", f.lastCreate.style)
		}
	})

	t.Run("no redirection bitmap, custom classname, rtl, menu", func(t *testing.T) {
		f := installW1Fake(t)
		attrs := tao.DefaultWindowAttributes()
		pl := DefaultPlatformSpecificWindowBuilderAttributes().
			WithNoRedirectionBitmap(true).
			WithWindowClassname("CustomTestClass").
			WithRTL(true).
			WithMenu(0x99).
			WithDragAndDrop(false).
			WithSkipTaskbar(true).
			WithUndecoratedShadow(false)
		w, err := InitWindow(attrs, pl, testW1Hooks(f), f.options())
		if err != nil {
			t.Fatalf("InitWindow: %v", err)
		}
		defer f.destroy(w)
		if f.lastClassName != "CustomTestClass" {
			t.Fatalf("className = %q, want CustomTestClass", f.lastClassName)
		}
		if f.lastCreate.menu != 0x99 {
			t.Fatalf("menu = %#x, want 0x99", f.lastCreate.menu)
		}
		if f.lastCreate.exStyle&WS_EX_NOREDIRECTIONBITMAP == 0 {
			t.Fatalf("exStyle = %#x missing WS_EX_NOREDIRECTIONBITMAP", f.lastCreate.exStyle)
		}
		wantRTL := WS_EX_LAYOUTRTL | WS_EX_RTLREADING | WS_EX_RIGHT
		if f.lastCreate.exStyle&wantRTL != wantRTL {
			t.Fatalf("exStyle = %#x missing RTL bits %#x", f.lastCreate.exStyle, wantRTL)
		}
		if pl.DragAndDrop || !pl.SkipTaskbar || pl.DecorationShadow {
			t.Fatalf("unexpected builder flags: dnd=%v skip=%v shadow=%v", pl.DragAndDrop, pl.SkipTaskbar, pl.DecorationShadow)
		}
		if w.HasUndecoratedShadow() {
			t.Fatalf("expected HasUndecoratedShadow() = false")
		}
	})

	t.Run("taskbar icon passed to InitWindow", func(t *testing.T) {
		f := installW1Fake(t)
		ic := tao.NewIcon(&fakeWinIcon{hicon: 0xAA})
		attrs := tao.DefaultWindowAttributes()
		pl := DefaultPlatformSpecificWindowBuilderAttributes().WithTaskbarIcon(&ic)
		w, err := InitWindow(attrs, pl, testW1Hooks(f), f.options())
		if err != nil {
			t.Fatalf("InitWindow: %v", err)
		}
		defer f.destroy(w)
		if w.state.taskbarIcon.handle != 0xAA {
			t.Fatalf("taskbarIcon handle = %#x, want 0xAA", w.state.taskbarIcon.handle)
		}
	})
}

func TestEventLoopBuilderExtWindows(t *testing.T) {
	hookCalled := false
	theme := tao.ThemeDark
	attrs := DefaultPlatformSpecificEventLoopAttributes()
	attrs.ExitProcess = func(int) {}
	attrs.WithAnyThread(true).
		WithDpiAware(false).
		WithMsgHook(func(*MSG) bool { hookCalled = true; return true }).
		WithTheme(&theme)

	if !attrs.AnyThread {
		t.Fatal("AnyThread should be true")
	}
	if attrs.DpiAware {
		t.Fatal("DpiAware should be false")
	}
	if attrs.PreferredTheme == nil || *attrs.PreferredTheme != tao.ThemeDark {
		t.Fatalf("PreferredTheme = %v, want dark", attrs.PreferredTheme)
	}
	if attrs.MsgHook == nil || !attrs.MsgHook(&MSG{}) || !hookCalled {
		t.Fatal("MsgHook did not run")
	}

	// Off main thread: rejected when AnyThread=false, allowed when AnyThread=true.
	f := installLoopFake(t)
	f.mainThread = 99
	denied := DefaultPlatformSpecificEventLoopAttributes()
	denied.ExitProcess = func(int) {}
	if _, err := NewEventLoop(denied); !errors.Is(err, ErrNotMainThread) {
		t.Fatalf("NewEventLoop with AnyThread=false: got %v, want ErrNotMainThread", err)
	}
	loop, err := NewEventLoop(attrs)
	if err != nil {
		t.Fatalf("NewEventLoop with AnyThread=true: %v", err)
	}
	defer loop.Close()
	if got := loop.target.preferredTheme.Load(); got == nil || *got != tao.ThemeDark {
		t.Fatalf("loop preferredTheme = %v, want dark", got)
	}
	if loop.msgHook == nil {
		t.Fatal("loop msgHook is nil")
	}
}

func TestWinIconFromPathAndUnsetForWindow(t *testing.T) {
	orig := sys
	f := &iconFake{loadHandle: 0x4242}
	sys = f
	t.Cleanup(func() { sys = orig })

	icon, err := WinIconFromPath(`C:\icons\app.ico`, nil)
	if err != nil {
		t.Fatalf("WinIconFromPath nil size: %v", err)
	}
	if f.loadInstance != 0 || f.loadName != `C:\icons\app.ico` || f.loadType != IMAGE_ICON ||
		f.loadCX != 0 || f.loadCY != 0 || f.loadFlags != LR_DEFAULTSIZE|LR_LOADFROMFILE {
		t.Fatalf("unexpected LoadImage args: inst=%#x name=%q type=%d size=%dx%d flags=%#x",
			f.loadInstance, f.loadName, f.loadType, f.loadCX, f.loadCY, f.loadFlags)
	}
	if icon.AsRawHandle() != 0x4242 {
		t.Fatalf("AsRawHandle = %#x, want 0x4242", icon.AsRawHandle())
	}

	icon.SetForWindow(0x777, IconTypeSmall)
	UnsetForWindow(0x777, IconTypeBig)
	if len(f.sent) != 2 ||
		f.sent[0] != (sentMsg{hwnd: 0x777, msg: WM_SETICON, wParam: ICON_SMALL, lParam: 0x4242}) ||
		f.sent[1] != (sentMsg{hwnd: 0x777, msg: WM_SETICON, wParam: ICON_BIG, lParam: 0}) {
		t.Fatalf("unexpected SendMessage calls: %+v", f.sent)
	}

	icon.Close()
	icon.Close()
	if len(f.destroyed) != 1 || f.destroyed[0] != 0x4242 {
		t.Fatalf("destroyed = %+v, want [0x4242]", f.destroyed)
	}

	sz := dpi.PhysicalSize{Width: 32, Height: 48}
	if _, err := WinIconFromPath("sized.ico", &sz); err != nil {
		t.Fatalf("WinIconFromPath sized: %v", err)
	}
	if f.loadCX != 32 || f.loadCY != 48 {
		t.Fatalf("LoadImage size = %dx%d, want 32x48", f.loadCX, f.loadCY)
	}

	sentinel := errors.New("not found")
	f.loadErr = sentinel
	_, err = WinIconFromPath("missing.ico", nil)
	var bad tao.BadIconOsError
	if !errors.As(err, &bad) || !errors.Is(err, sentinel) {
		t.Fatalf("expected BadIconOsError wrapping sentinel, got %T %v", err, err)
	}
}
