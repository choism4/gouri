// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauri/event"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

type fakeGTKRelease struct {
	id       string
	released bool
}

func (g *fakeGTKRelease) Release() { g.released = true }

type fakeContextMenu struct {
	ContextMenu // the methods that a popup does not need

	popupWin   *Window
	popupAtWin *Window
	popupAtPos dpi.Position
	popupErr   error
	popupAtErr error
	popupCalls int
	atCalls    int
}

func (m *fakeContextMenu) HPopupMenu() (uintptr, error) { return 0, errors.ErrUnsupported }

func (m *fakeContextMenu) Popup(w *Window) error {
	m.popupCalls++
	m.popupWin = w
	return m.popupErr
}

func (m *fakeContextMenu) PopupAt(w *Window, pos dpi.Position) error {
	m.atCalls++
	m.popupAtWin = w
	m.popupAtPos = pos
	return m.popupAtErr
}

func (m *fakeContextMenu) popupInner(w *Window, pos dpi.Position) error { return m.PopupAt(w, pos) }

func (m *fakeContextMenu) innerContextOwned() (muda.ContextMenu, error) {
	return nil, errors.ErrUnsupported
}

func assertSingleBuilderCall(t *testing.T, b *fakeRTBuilder, want string) {
	t.Helper()
	b.mu.Lock()
	got := append([]string(nil), b.calls...)
	b.mu.Unlock()
	if !slices.Equal(got, []string{want}) {
		t.Fatalf("builder calls = %q, want [%q]", got, want)
	}
}

func TestWindowBuilderOptionsIsolated(t *testing.T) {
	t.Run("prevent_overflow", func(t *testing.T) {
		app, _, _, rtType, _ := newTestWindowEnv(t, "main")
		b := NewWindowBuilder(app, "child").PreventOverflow()
		defer b.Close()
		assertSingleBuilderCall(t, rtType.lastBuilder, "PreventOverflow")
	})

	t.Run("prevent_overflow_with_margin", func(t *testing.T) {
		app, _, _, rtType, _ := newTestWindowEnv(t, "main")
		margin := dpi.LogicalSize{Width: 11.5, Height: 22.25}
		b := NewWindowBuilder(app, "child").PreventOverflowWithMargin(margin)
		defer b.Close()
		assertSingleBuilderCall(t, rtType.lastBuilder, fmt.Sprintf("PreventOverflowWithMargin(%#v)", margin))
	})

	for _, v := range []bool{false, true} {
		t.Run(fmt.Sprintf("maximizable_%v", v), func(t *testing.T) {
			app, _, _, rtType, _ := newTestWindowEnv(t, "main")
			b := NewWindowBuilder(app, "child").Maximizable(v)
			defer b.Close()
			assertSingleBuilderCall(t, rtType.lastBuilder, fmt.Sprintf("Maximizable(%v)", v))
		})
		t.Run(fmt.Sprintf("closable_%v", v), func(t *testing.T) {
			app, _, _, rtType, _ := newTestWindowEnv(t, "main")
			b := NewWindowBuilder(app, "child").Closable(v)
			defer b.Close()
			assertSingleBuilderCall(t, rtType.lastBuilder, fmt.Sprintf("Closable(%v)", v))
		})
		t.Run(fmt.Sprintf("no_redirection_bitmap_%v", v), func(t *testing.T) {
			app, _, _, rtType, _ := newTestWindowEnv(t, "main")
			b := NewWindowBuilder(app, "child").NoRedirectionBitmap(v)
			defer b.Close()
			assertSingleBuilderCall(t, rtType.lastBuilder, fmt.Sprintf("NoRedirectionBitmap(%v)", v))
		})
		t.Run(fmt.Sprintf("drag_and_drop_%v", v), func(t *testing.T) {
			app, _, _, rtType, _ := newTestWindowEnv(t, "main")
			b := NewWindowBuilder(app, "child").DragAndDrop(v)
			defer b.Close()
			assertSingleBuilderCall(t, rtType.lastBuilder, fmt.Sprintf("DragAndDrop(%v)", v))
		})
		t.Run(fmt.Sprintf("hidden_title_%v", v), func(t *testing.T) {
			app, _, _, rtType, _ := newTestWindowEnv(t, "main")
			b := NewWindowBuilder(app, "child").HiddenTitle(v)
			defer b.Close()
			assertSingleBuilderCall(t, rtType.lastBuilder, fmt.Sprintf("HiddenTitle(%v)", v))
		})
	}

	t.Run("window_classname", func(t *testing.T) {
		app, _, _, rtType, _ := newTestWindowEnv(t, "main")
		b := NewWindowBuilder(app, "child").WindowClassname("CustomWndClass")
		defer b.Close()
		assertSingleBuilderCall(t, rtType.lastBuilder, `WindowClassname("CustomWndClass")`)
	})

	t.Run("owner_windows", func(t *testing.T) {
		saveWindowGOOS(t, "windows")
		app, parent, disp, rtType, _ := newTestWindowEnv(t, "main")
		disp.handle = fakeWin32Handle{hwnd: 0xbeef}
		b, err := NewWindowBuilder(app, "child").Owner(parent)
		if err != nil {
			t.Fatalf("Owner: %v", err)
		}
		defer b.Close()
		assertSingleBuilderCall(t, rtType.lastBuilder, fmt.Sprintf("Owner(%d)", uintptr(0xbeef)))
	})

	t.Run("owner_nil", func(t *testing.T) {
		saveWindowGOOS(t, "windows")
		app, _, _, _, _ := newTestWindowEnv(t, "main")
		_, err := NewWindowBuilder(app, "child").Owner(nil)
		var te *Error
		if !errors.As(err, &te) || te.Kind != ErrKindWindowNotFound {
			t.Fatalf("Owner(nil) err = %v, want ErrKindWindowNotFound", err)
		}
	})

	t.Run("transient_for_linux", func(t *testing.T) {
		saveWindowGOOS(t, "linux")
		app, parent, disp, rtType, _ := newTestWindowEnv(t, "main")
		gtkWin := &fakeGTKRelease{id: "gtk-42"}
		disp.gtkWin = gtkWin
		b, err := NewWindowBuilder(app, "child").TransientFor(parent)
		if err != nil {
			t.Fatalf("TransientFor: %v", err)
		}
		defer b.Close()
		assertSingleBuilderCall(t, rtType.lastBuilder, "TransientFor(&{gtk-42 false})")
		if !gtkWin.released {
			t.Fatalf("TransientFor did not release owned GTK handle after borrowing it")
		}
	})

	t.Run("transient_for_raw", func(t *testing.T) {
		app, _, _, rtType, _ := newTestWindowEnv(t, "main")
		b := NewWindowBuilder(app, "child").TransientForRaw("raw-gtk-99")
		defer b.Close()
		assertSingleBuilderCall(t, rtType.lastBuilder, "TransientFor(raw-gtk-99)")
	})

	t.Run("title_bar_style", func(t *testing.T) {
		for _, style := range []tauriutils.TitleBarStyle{tauriutils.TitleBarStyleOverlay, tauriutils.TitleBarStyleTransparent} {
			app, _, _, rtType, _ := newTestWindowEnv(t, "main")
			b := NewWindowBuilder(app, "child").TitleBarStyle(style)
			defer b.Close()
			assertSingleBuilderCall(t, rtType.lastBuilder, fmt.Sprintf("TitleBarStyle(%s)", style))
		}
	})

	t.Run("tabbing_identifier", func(t *testing.T) {
		app, _, _, rtType, _ := newTestWindowEnv(t, "main")
		b := NewWindowBuilder(app, "child").TabbingIdentifier("tab-group-7")
		defer b.Close()
		assertSingleBuilderCall(t, rtType.lastBuilder, `TabbingIdentifier("tab-group-7")`)
	})

	t.Run("inner_size_constraints", func(t *testing.T) {
		app, _, _, rtType, _ := newTestWindowEnv(t, "main")
		c := rt.WindowSizeConstraints{
			MinWidth:  dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 120}},
			MinHeight: dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: 240}},
			MaxWidth:  dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 1024}},
			MaxHeight: dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: 768}},
		}
		b := NewWindowBuilder(app, "child").InnerSizeConstraints(c)
		defer b.Close()
		assertSingleBuilderCall(t, rtType.lastBuilder, fmt.Sprintf("InnerSizeConstraints(%#v)", c))
	})

	t.Run("theme", func(t *testing.T) {
		app, _, _, rtType, _ := newTestWindowEnv(t, "main")
		dark := tauriutils.ThemeDark
		b := NewWindowBuilder(app, "child").Theme(&dark)
		defer b.Close()
		assertSingleBuilderCall(t, rtType.lastBuilder, "Theme(dark)")
		if got := rtType.lastBuilder.GetTheme(); got == nil || *got != tauriutils.ThemeDark {
			t.Fatalf("GetTheme() = %v, want dark", got)
		}

		app2, _, _, rtType2, _ := newTestWindowEnv(t, "main")
		b2 := NewWindowBuilder(app2, "child").Theme(nil)
		defer b2.Close()
		assertSingleBuilderCall(t, rtType2.lastBuilder, "Theme(nil)")
		if got := rtType2.lastBuilder.GetTheme(); got != nil {
			t.Fatalf("GetTheme() = %v, want nil", got)
		}
	})

	t.Run("background_color", func(t *testing.T) {
		app, _, _, rtType, _ := newTestWindowEnv(t, "main")
		color := Color{R: 12, G: 34, B: 56, A: 78}
		b := NewWindowBuilder(app, "child").BackgroundColor(color)
		defer b.Close()
		assertSingleBuilderCall(t, rtType.lastBuilder, "BackgroundColor(12,34,56,78)")
	})

	t.Run("activity_name", func(t *testing.T) {
		saveWindowGOOS(t, "android")
		app, _, _, rtType, _ := newTestWindowEnv(t, "main")
		b := NewWindowBuilder(app, "child").ActivityName("com.example.MainActivity")
		defer b.Close()
		assertSingleBuilderCall(t, rtType.lastBuilder, `ActivityName("com.example.MainActivity")`)
	})
}

func TestMonitorFromRuntimeFields(t *testing.T) {
	in := rt.Monitor{
		Name:        ptr("HDMI-1"),
		Size:        dpi.PhysicalSize{Width: 2560, Height: 1440},
		Position:    dpi.PhysicalPosition{X: -1920, Y: 120},
		WorkArea:    rt.PhysicalRect{Position: dpi.PhysicalPosition{X: 10, Y: 24}, Size: dpi.PhysicalSize{Width: 2540, Height: 1396}},
		ScaleFactor: 1.75,
	}
	got := MonitorFromRuntime(in)
	if got.Name == nil || *got.Name != "HDMI-1" {
		t.Fatalf("Name = %v, want HDMI-1", got.Name)
	}
	if got.Size != in.Size {
		t.Fatalf("Size = %+v, want %+v", got.Size, in.Size)
	}
	if got.Position != in.Position {
		t.Fatalf("Position = %+v, want %+v", got.Position, in.Position)
	}
	if got.WorkArea != in.WorkArea {
		t.Fatalf("WorkArea = %+v, want %+v", got.WorkArea, in.WorkArea)
	}
	if got.ScaleFactor != 1.75 {
		t.Fatalf("ScaleFactor = %v, want 1.75", got.ScaleFactor)
	}

	in.Name = nil
	if m := MonitorFromRuntime(in); m.Name != nil {
		t.Fatalf("nil Name = %v, want nil", m.Name)
	}
}

func TestWindowStringAndIsWebviewWindow(t *testing.T) {
	var nilWin *Window
	if got := nilWin.String(); got != "Window(nil)" {
		t.Fatalf("(*Window)(nil).String() = %q, want Window(nil)", got)
	}

	app, win, _, _, _ := newTestWindowEnv(t, "editor")
	wantStr := fmt.Sprintf("Window { label: %q, id: %d }", "editor", win.detached.ID)
	if got := win.String(); got != wantStr {
		t.Fatalf("Window.String() = %q, want %q", got, wantStr)
	}

	if !win.isWebviewWindow() {
		t.Fatalf("window with no webviews reported isWebviewWindow=false, want true")
	}
	mainWV, err := newWebview(win, rt.DetachedWebview{Label: "editor", Dispatcher: &viewDispatch{}}, false)
	if err != nil {
		t.Fatalf("newWebview(editor): %v", err)
	}
	app.core.webviews["editor"] = mainWV
	if !win.isWebviewWindow() {
		t.Fatalf("window with matching webview label reported isWebviewWindow=false, want true")
	}
	childWV, err := newWebview(win, rt.DetachedWebview{Label: "child-wv", Dispatcher: &viewDispatch{}}, false)
	if err != nil {
		t.Fatalf("newWebview(child-wv): %v", err)
	}
	app.core.webviews["child-wv"] = childWV
	if win.isWebviewWindow() {
		t.Fatalf("window with different webview label reported isWebviewWindow=true, want false")
	}
}

func TestWindowMenuLockConcurrency(t *testing.T) {
	app, win, _, _, _ := newTestWindowEnv(t, "main")
	defer app.core.Menu.clear()
	m := newTestMenu(t, "m-lock")
	defer m.Close()
	if old, err := win.SetMenu(m); err != nil || old != nil {
		t.Fatalf("SetMenu: old=%v err=%v", old, err)
	}
	win.markAppWideMenu()
	if !win.hasAppWideMenu() {
		t.Fatalf("hasAppWideMenu = false, want true")
	}
	if !win.isMenuInUse("m-lock") || win.isMenuInUse("other") {
		t.Fatalf("isMenuInUse mismatch")
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				if got := win.Menu(); got != nil {
					if got.ID() != "m-lock" {
						t.Errorf("Menu().ID() = %q, want m-lock", got.ID())
					}
					got.Close()
				}
				_ = win.hasAppWideMenu()
				_ = win.isMenuInUse("m-lock")
				_ = win.isClosed()
			}
		}()
	}
	wg.Wait()

	win.releaseMenu()
	if !win.isClosed() || win.Menu() != nil {
		t.Fatalf("after releaseMenu: closed=%v menu=%v", win.isClosed(), win.Menu())
	}
	app.core.Menu.clear()
	wantMenus(t, "m-lock", 1) // caller's handle only
}

func TestWindowPopupMenuAndPopupMenuAt(t *testing.T) {
	_, win, _, _, _ := newTestWindowEnv(t, "main")
	if err := win.PopupMenu(nil); err == nil {
		t.Fatalf("PopupMenu(nil) = nil, want error")
	}
	pos := dpi.LogicalPosition{X: 13.5, Y: 29.25}
	if err := win.PopupMenuAt(nil, pos); err == nil {
		t.Fatalf("PopupMenuAt(nil) = nil, want error")
	}

	cm := &fakeContextMenu{}
	if err := win.PopupMenu(cm); err != nil {
		t.Fatalf("PopupMenu: %v", err)
	}
	if cm.popupCalls != 1 || cm.popupWin != win || cm.atCalls != 0 {
		t.Fatalf("PopupMenu calls: popup=%d win=%p at=%d", cm.popupCalls, cm.popupWin, cm.atCalls)
	}

	if err := win.PopupMenuAt(cm, pos); err != nil {
		t.Fatalf("PopupMenuAt: %v", err)
	}
	if cm.atCalls != 1 || cm.popupAtWin != win || cm.popupAtPos != pos || cm.popupCalls != 1 {
		t.Fatalf("PopupMenuAt calls: at=%d win=%p pos=%+v popup=%d", cm.atCalls, cm.popupAtWin, cm.popupAtPos, cm.popupCalls)
	}
}

func TestManagerRefUnlisten(t *testing.T) {
	app, win, _, _, _ := newTestWindowEnv(t, "main")
	var fired1, fired2 int
	id1, err := win.Listen("ping", func(event.Event) { fired1++ })
	if err != nil {
		t.Fatalf("Listen 1: %v", err)
	}
	_, err = win.Listen("ping", func(event.Event) { fired2++ })
	if err != nil {
		t.Fatalf("Listen 2: %v", err)
	}
	win.Unlisten(id1)
	win.Unlisten(id1) // idempotent
	if err := app.Emit("ping", "hello"); err != nil {
		t.Fatalf("Emit: %v", err)
	}
	if fired1 != 0 || fired2 != 1 {
		t.Fatalf("fired1=%d fired2=%d, want 0 and 1", fired1, fired2)
	}
}
