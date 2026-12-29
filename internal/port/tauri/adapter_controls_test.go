// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The optional interfaces of pkg/core and pkg/plugin and the native accessors on
// internal/desktopadapter, with the native half in memory.

package tauri_test

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopcontract"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

// What an application of each system must offer to a type assertion, and what it must not.
var (
	_ core.NativeWindowProvider   = (*desktopadapter.NativeWindow)(nil)
	_ core.WindowReloader         = (*desktopadapter.NativeWindow)(nil)
	_ core.NativeWindowController = (*desktopadapter.App)(nil)
	_ core.MainThreadDispatcher   = (*desktopadapter.App)(nil)
	_ core.MonitorProvider        = (*desktopadapter.App)(nil)

	_ plugin.WindowController              = (*desktopadapter.App)(nil)
	_ plugin.WindowDragController          = (*desktopadapter.App)(nil)
	_ plugin.WindowListController          = (*desktopadapter.App)(nil)
	_ plugin.WindowFocusController         = (*desktopadapter.App)(nil)
	_ plugin.WindowVisibilityController    = (*desktopadapter.App)(nil)
	_ plugin.WindowGeometryController      = (*desktopadapter.App)(nil)
	_ plugin.WindowTitleController         = (*desktopadapter.App)(nil)
	_ plugin.CursorPositionController      = (*desktopadapter.App)(nil)
	_ plugin.WindowStateController         = (*desktopadapter.App)(nil)
	_ plugin.WindowMetricsController       = (*desktopadapter.App)(nil)
	_ plugin.WindowOuterPositionController = (*desktopadapter.App)(nil)
	_ plugin.WindowThemeController         = (*desktopadapter.App)(nil)
	_ plugin.WindowChromeController        = (*desktopadapter.App)(nil)
	_ plugin.WindowFlagsController         = (*desktopadapter.App)(nil)

	_ core.NativeChildHost         = desktopadapter.DarwinApp{}
	_ core.NativeChildHost         = desktopadapter.WindowsApp{}
	_ plugin.WebviewZoomController = desktopadapter.DarwinApp{}
)

func TestAdapterPlatformSurface(t *testing.T) {
	guitest.Headless(t, "type assertions")
	if _, ok := any(desktopadapter.LinuxApp{}).(core.NativeChildHost); ok {
		t.Error("GTK has no child views")
	}
	for _, app := range []any{desktopadapter.LinuxApp{}, desktopadapter.WindowsApp{}, new(desktopadapter.App)} {
		if _, ok := app.(plugin.WebviewZoomController); ok {
			t.Errorf("%T: only the backend of macOS has a zoom", app)
		}
	}
}

// did notes a native call and checks its thread.
func (w *pane) did(format string, args ...any) {
	w.s.onOwner(format)
	w.log = append(w.log, fmt.Sprintf(format, args...))
}

func (w *pane) on(flag string) bool {
	v, ok := w.flags[flag]
	return v || !ok && flag != "alwaysOnTop" && flag != "maximized" && flag != "minimized"
}
func (w *pane) set(flag string, v bool) {
	w.did("%s %t", flag, v)
	if w.flags == nil {
		w.flags = map[string]bool{}
	}
	w.flags[flag] = v
}

func (w *pane) OuterSize() dpi.PhysicalSize {
	return dpi.PhysicalSize{Width: w.size.Width + 2, Height: w.size.Height + 30}
}
func (w *pane) InnerPosition() (dpi.PhysicalPosition, error) {
	return dpi.PhysicalPosition{X: w.x + 1, Y: w.y + 29}, nil
}
func (w *pane) OuterPosition() (dpi.PhysicalPosition, error) {
	return dpi.PhysicalPosition{X: w.x, Y: w.y}, nil
}
func (w *pane) SetOuterPosition(p dpi.Position) {
	at, _ := p.ToPhysicalI32(w.scale)
	w.x, w.y = at.X, at.Y
	w.did("position %d %d", at.X, at.Y)
}
func (w *pane) SetMinInnerSize(s dpi.Size) {
	size, _ := s.ToPhysicalU32(w.scale)
	w.did("minimum %d %d", size.Width, size.Height)
}
func (w *pane) SetFocus()                        { w.did("focus"); w.focused = true }
func (w *pane) IsFocused() bool                  { return w.focused }
func (w *pane) SetResizable(v bool)              { w.set("resizable", v) }
func (w *pane) IsResizable() bool                { return w.on("resizable") }
func (w *pane) SetDecorations(v bool)            { w.set("decorated", v) }
func (w *pane) IsDecorated() bool                { return w.on("decorated") }
func (w *pane) SetAlwaysOnTop(v bool)            { w.set("alwaysOnTop", v) }
func (w *pane) IsAlwaysOnTop() bool              { return w.on("alwaysOnTop") }
func (w *pane) SetMaximizable(v bool)            { w.set("maximizable", v) }
func (w *pane) IsMaximizable() bool              { return w.g.os == wryrt.OSLinux || w.on("maximizable") }
func (w *pane) SetMinimizable(v bool)            { w.set("minimizable", v) }
func (w *pane) IsMinimizable() bool              { return w.g.os == wryrt.OSLinux || w.on("minimizable") }
func (w *pane) SetClosable(v bool)               { w.set("closable", v) }
func (w *pane) IsClosable() bool                 { return w.on("closable") }
func (w *pane) SetMaximized(v bool)              { w.set("maximized", v) }
func (w *pane) IsMaximized() bool                { return w.on("maximized") }
func (w *pane) SetMinimized(v bool)              { w.set("minimized", v) }
func (w *pane) IsMinimized() bool                { return w.on("minimized") }
func (w *pane) SetFocusable(v bool)              { w.did("focusable %t", v) }
func (w *pane) SetAlwaysOnBottom(v bool)         { w.did("alwaysOnBottom %t", v) }
func (w *pane) SetContentProtection(v bool)      { w.did("contentProtected %t", v) }
func (w *pane) SetVisibleOnAllWorkspaces(v bool) { w.did("visibleOnAllWorkspaces %t", v) }
func (w *pane) SetIgnoreCursorEvents(v bool) tao.ExternalError {
	w.did("ignoreCursorEvents %t", v)
	return nil
}
func (w *pane) DragWindow() tao.ExternalError { w.did("drag"); return nil }
func (w *pane) SetFullscreen(f *tao.Fullscreen) error {
	w.did("fullscreen %t", f != nil)
	w.fullscreen = f
	return nil
}
func (w *pane) Fullscreen() *tao.Fullscreen { return w.fullscreen }
func (w *pane) SetTheme(v *tao.Theme) {
	if v == nil {
		w.did("theme of the system")
		return
	}
	w.did("theme dark %t", *v == tao.ThemeDark)
}
func (w *pane) SetBackgroundColor(c *tao.RGBA) { w.did("background %v", *c) }
func (w *pane) SetWindowIcon(i *tao.Icon)      { w.did("icon %s", i.Inner()) }
func (w *pane) CurrentMonitor() (m tao.MonitorHandle, ok bool) {
	if len(w.g.monitors) == 0 || w.g.lost {
		return m, false
	}
	return tao.NewMonitorHandle(w.g.monitors[len(w.g.monitors)-1]), true
}

func (p *page) Reload() error { p.g.onOwner("Reload"); p.log = append(p.log, "reload"); return nil }
func (p *page) Focus() error  { p.log = append(p.log, "focus"); return nil }
func (p *page) Zoom(f float64) error {
	p.log = append(p.log, fmt.Sprint("zoom ", f))
	return nil
}
func (p *page) SetBackgroundColor(c wry.RGBA) error {
	p.log = append(p.log, fmt.Sprint("background ", c))
	return nil
}

type screen struct {
	tao.PlatformMonitorHandle
	name  string
	x, y  int32
	scale float64
}

func (m screen) Name() (string, bool)           { return m.name, m.name != "" }
func (m screen) Position() dpi.PhysicalPosition { return dpi.PhysicalPosition{X: m.x, Y: m.y} }
func (m screen) Size() dpi.PhysicalSize         { return dpi.PhysicalSize{Width: 1000, Height: 500} }
func (m screen) ScaleFactor() float64           { return m.scale }

type drawing string

func (d drawing) String() string { return string(d) }
func (d drawing) Close()         {}

func (g *glass) IconFromRGBA(rgba []byte, width, height uint32) (tao.PlatformIcon, tao.BadIcon) {
	return drawing(fmt.Sprintf("%dx%d %v", width, height, rgba)), nil
}
func (g *glass) Icons() tao.IconBackend { return g }

func (g *glass) PrimaryMonitor() (m tao.MonitorHandle, ok bool) {
	if len(g.monitors) == 0 || g.lost {
		return m, false
	}
	return tao.NewMonitorHandle(g.monitors[0]), true
}
func (g *glass) AvailableMonitors() (all []tao.PlatformMonitorHandle) {
	for _, m := range g.monitors {
		all = append(all, m)
	}
	return all
}
func (g *glass) MonitorFromPoint(x, y float64) (tao.PlatformMonitorHandle, bool) {
	for _, m := range g.monitors {
		p, size := m.Position(), m.Size()
		dx, dy := x-float64(p.X), y-float64(p.Y)
		if dx >= 0 && dy >= 0 && dx < float64(size.Width) && dy < float64(size.Height) {
			return m, true
		}
	}
	return nil, false
}

func (g *glass) WorkArea(m tao.MonitorHandle, _ wryrt.MonitorLayout) wryrt.PhysicalRect {
	p, s := m.Position(), m.Size()
	return wryrt.PhysicalRect{Position: dpi.PhysicalPosition{X: p.X, Y: p.Y + 25}, Size: dpi.PhysicalSize{Width: s.Width, Height: s.Height - 25}}
}
func (g *glass) CursorPosition() (p dpi.PhysicalPositionF64, err tao.ExternalError) {
	g.onOwner("CursorPosition")
	return dpi.PhysicalPositionF64{X: -12.5, Y: 40}, nil
}

func paneOf(w *tao.Window) *pane                             { return w.Inner().(*pane) }
func (g *glass) Center(w *tao.Window, _ wryrt.MonitorLayout) { paneOf(w).did("center") }
func (g *glass) SetEnabled(w *tao.Window, v bool)            { paneOf(w).set("enabled", v) }
func (g *glass) IsEnabled(w *tao.Window) bool                { return paneOf(w).on("enabled") }
func (g *glass) SetSkipTaskbar(w *tao.Window, v bool) error {
	paneOf(w).did("skipTaskbar %t", v)
	return nil
}
func (g *glass) SetTitlebarTransparent(w *tao.Window, v bool) { paneOf(w).did("transparent bar %t", v) }
func (g *glass) SetFullsizeContentView(w *tao.Window, v bool) { paneOf(w).did("full size %t", v) }
func (g *glass) SetTrafficLightInset(w *tao.Window, p dpi.Position) {
	paneOf(w).did("lights %v", p)
}
func (g *glass) SetActivationPolicyAtRuntime(_ tao.EventLoopWindowTarget, p tauriruntime.ActivationPolicy) {
	g.onOwner("SetActivationPolicyAtRuntime")
	g.policy = int(p)
}

func (g *glass) SetActivationPolicy(_ tao.EventLoop, p tauriruntime.ActivationPolicy) {
	g.onOwner("SetActivationPolicy")
	g.launch, g.policy = int(p), int(p)
}

// The handles of window n are 100n+1 and so on.
func (g *glass) handle(w *tao.Window, part uintptr) uintptr {
	return 100*uintptr(slices.Index(g.panes, paneOf(w))+1) + part
}
func (g *glass) WindowHandle(w *tao.Window) (any, error) {
	switch g.os {
	case wryrt.OSMacOS:
		return wryrt.WindowHandleMacOS{View: g.handle(w, 1), Window: g.handle(w, 2)}, nil
	case wryrt.OSWindows:
		return g.handle(w, 2), nil
	}
	return nil, errors.New("not used")
}

type ownedGTK struct {
	ptr   uintptr
	unref func(uintptr)
}

func (r *ownedGTK) Get() uintptr { return r.ptr }
func (r *ownedGTK) Release() {
	if r.ptr != 0 {
		p := r.ptr
		r.ptr = 0
		r.unref(p)
	}
}

func (g *glass) GTKWindow(w *tao.Window) any {
	g.onOwner("GTKWindow")
	g.gtkRefs++
	return &ownedGTK{ptr: g.handle(w, 2), unref: func(uintptr) {
		g.onOwner("GTKWindow.Release")
		g.gtkUnrefs++
	}}
}
func (g *glass) Webview(w *tao.Window, _ *wry.WebView) (any, func()) {
	if g.os == wryrt.OSMacOS {
		return wryrt.WebviewMacOS{Webview: g.handle(w, 3), Manager: 7, NSWindow: g.handle(w, 2)}, nil
	}
	type webkit uintptr
	return webkit(g.handle(w, 3)), nil
}

// controls runs test on each system with a fake of what the port lacks.
func controls(t *testing.T, change func(*desktopadapter.Options), test func(d *desk, g *glass, goos string)) {
	var goos string
	onGlass(t, func(d *desk, o *desktopadapter.Options) {
		goos = map[wryrt.OS]string{wryrt.OSMacOS: "darwin", wryrt.OSWindows: "windows", wryrt.OSLinux: "linux"}[d.system.os]
		o.Settings.GOOS = goos
		note := func(format string, args ...any) { d.system.onOwner(format); d.note(format, args...) }
		o.Native = desktopadapter.Native{}
		n := &o.Native
		if goos != "linux" {
			n.AttachChild = func(window, webview, child uintptr, order core.NativeZOrder) error {
				note("attach %d %d %d %d", window, webview, child, order)
				return nil
			}
			n.DetachChild = func(child uintptr) error { note("detach %d", child); return nil }
		}
		switch goos {
		case "darwin":
			n.SetDockIcon = func(b []byte) error { note("dock icon %q", b); return nil }
			n.ActivationPolicy = func() int { return o.Runtime.(wryrt.Type).System.(*glass).policy }
		case "windows":
			n.WebviewHWND = func(window uintptr) uintptr {
				note("find in %d", window)
				if window == 202 { // has no webview yet
					return 0
				}
				return window + 2
			}
			n.ClearIcon = func(window uintptr) error { note("clear icon %d", window); return nil }
		case "linux":
			n.XID = func(window uintptr) uintptr {
				note("xid of %d", window)
				if window == 202 { // Wayland
					return 0
				}
				return window + 3
			}
			n.WebviewOffset = func(window, webview uintptr) (int, int) { note("offset %d %d", window, webview); return 3, 27 }
			n.SetButtons = func(window uintptr, maximize, minimize, closable bool) error {
				note("buttons %d %t %t %t", window, maximize, minimize, closable)
				if window == 202 && !(maximize && minimize) {
					return fmt.Errorf("Wayland: %w", errors.ErrUnsupported)
				}
				return nil
			}
			n.ClearIcon = func(window uintptr) error { note("clear icon %d", window); return nil }
		}
		if change != nil {
			change(o)
		}
	}, func(d *desk, g *glass) {
		g.monitors = []screen{{name: "one", scale: 1}, {x: -1000, y: -20, scale: 1.5}}
		test(d, g, goos)
		if goos == "linux" && g.gtkRefs != g.gtkUnrefs {
			t.Errorf("GTKWindow ref leak: refs=%d unrefs=%d", g.gtkRefs, g.gtkUnrefs)
		}
	})
}

// The check that the current backends pass in the desktop jobs.
func TestAdapterWindowControlsContract(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	controls(t, nil, func(d *desk, _ *glass, goos string) {
		d.create("other")
		check := func() {
			app := contractApp{port: d.App}
			err := desktopcontract.CheckWindowControls(controlsApp{app, portApp{d.App}}, goos)
			switch goos {
			case "darwin":
				err = errors.Join(err, desktopcontract.CheckChildView(childApp{app, desktopadapter.DarwinApp{App: d.App}}, goos))
			case "windows":
				err = errors.Join(err, desktopcontract.CheckChildView(childApp{app, desktopadapter.WindowsApp{App: d.App}}, goos))
			}
			if err != nil {
				t.Error(goos, err)
			}
		}
		check()
		go func() {
			d.running()
			d.running()
			check() // from elsewhere, in the loop
			d.Quit()
		}()
		d.run(nil)
	})
}

// controlsApp takes the methods of core.App from contractApp and the others from the port.
type controlsApp struct {
	contractApp
	portApp
}

func (a controlsApp) Emit(name string, payload any) error { return a.portApp.Emit(name, payload) }

// portApp puts the methods of the port one level below those of contractApp.
type portApp struct{ *desktopadapter.App }
type childApp struct {
	contractApp
	core.NativeChildHost
}

// Each operation reaches the window with the label and no other, at once and from any goroutine.
func TestAdapterWindowOperations(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	type step struct {
		name string
		do   func(*desktopadapter.App) error
		want []string // of the window
	}
	flag := func(name string, v bool) func(*desktopadapter.App) error {
		return func(a *desktopadapter.App) error { return a.SetWindowFlag("b", name, v) }
	}
	controls(t, nil, func(d *desk, g *glass, goos string) {
		steps := []step{
			{"minimize", func(a *desktopadapter.App) error { return a.MinimizeWindow("b") }, []string{"minimized true"}},
			{"unminimize", func(a *desktopadapter.App) error { return a.UnminimizeWindow("b") }, []string{"minimized false"}},
			{"maximize", func(a *desktopadapter.App) error { return a.MaximizeWindow("b") }, []string{"maximized true"}},
			{"toggle", func(a *desktopadapter.App) error { return a.ToggleMaximize(" b ") }, []string{"maximized false"}},
			{"toggle again", func(a *desktopadapter.App) error { return a.ToggleMaximize("b") }, []string{"maximized true"}},
			{"unmaximize", func(a *desktopadapter.App) error { return a.UnmaximizeWindow("b") }, []string{"maximized false"}},
			{"fullscreen", func(a *desktopadapter.App) error { return a.SetWindowFullscreen("b", true) }, []string{"fullscreen true"}},
			{"no fullscreen", func(a *desktopadapter.App) error { return a.SetWindowFullscreen("b", false) }, []string{"fullscreen false"}},
			{"center", func(a *desktopadapter.App) error { return a.CenterWindow("b") }, []string{"center"}},
			{"resizable", func(a *desktopadapter.App) error { return a.SetWindowResizable("b", false) }, []string{"resizable false"}},
			{"on top", func(a *desktopadapter.App) error { return a.SetWindowAlwaysOnTop("b", true) }, []string{"alwaysOnTop true"}},
			{"decorations", func(a *desktopadapter.App) error { return a.SetWindowDecorations("b", false) }, []string{"decorated false"}},
			{"drag", func(a *desktopadapter.App) error { return a.StartDragging("b") }, []string{"drag"}},
			{"minimum", func(a *desktopadapter.App) error { return a.SetWindowMinSize("b", 0, 300) }, []string{"minimum 0 300"}},
			{"position", func(a *desktopadapter.App) error { return a.SetWindowPosition("b", -40, 60) }, []string{"position -40 60"}},
			{"far position", func(a *desktopadapter.App) error { return a.SetWindowPosition("b", math.MinInt64, math.MaxInt64) }, []string{"position -2147483648 2147483647"}},
			{"dark", func(a *desktopadapter.App) error { return a.SetWindowTheme("b", "DARK") }, []string{"theme dark true"}},
			{"light", func(a *desktopadapter.App) error { return a.SetWindowTheme("b", "light") }, []string{"theme dark false"}},
			{"no theme", func(a *desktopadapter.App) error { return a.SetWindowTheme("b", "") }, []string{"theme of the system"}},
			{"focusable", flag("focusable", false), []string{"focusable false"}},
			{"bottom", flag("alwaysOnBottom", true), []string{"alwaysOnBottom true"}},
			{"cursor", flag("ignoreCursorEvents", true), []string{"ignoreCursorEvents true"}},
			{"disabled", flag("enabled", false), []string{"enabled false"}},
			{"size", func(a *desktopadapter.App) error {
				return errors.Join(a.SetWindowSize("b", 640, 480), a.SetWindowSize("b", 0, 5), a.SetWindowSize("b", 5, -1))
			}, nil},
			{"hide", func(a *desktopadapter.App) error { return a.HideWindow("b") }, nil},
			{"show", func(a *desktopadapter.App) error { return a.ShowWindow("b") }, nil},
		}
		focus := []string{"focus"}
		steps = append(steps, step{"focus", func(a *desktopadapter.App) error { return a.FocusWindow("b") }, focus})
		if goos != "windows" {
			steps = append(steps, step{"workspaces", flag("visibleOnAllWorkspaces", true), []string{"visibleOnAllWorkspaces true"}})
		}
		if goos != "linux" {
			steps = append(steps, step{"protected", flag("contentProtected", true), []string{"contentProtected true"}},
				step{"maximizable", flag("maximizable", false), []string{"maximizable false"}},
				step{"minimizable", flag("minimizable", false), []string{"minimizable false"}})
		}
		if goos != "darwin" { // macOS has no taskbar
			steps = append(steps, step{"taskbar", flag("skipTaskbar", true), []string{"skipTaskbar true"}})
		}
		d.create("a")
		d.create("b")
		a, b := g.panes[0], g.panes[1]
		a.log = nil // Windows and Linux center a new window
		check := func(where string) {
			for _, s := range steps {
				b.log = nil
				if err := s.do(d.App); err != nil {
					t.Error(where, s.name, err)
				}
				if !slices.Equal(b.log, s.want) { // it is done when the call returns
					t.Errorf("%s %s: %q, want %q", where, s.name, b.log, s.want)
				}
				switch s.name {
				case "size":
					if b.size != (dpi.PhysicalSize{Width: 640, Height: 480}) {
						t.Error(where, b.size)
					}
				case "hide", "show":
					if b.visible != (s.name == "show") {
						t.Error(where, s.name, b.visible)
					}
				case "position":
					ox, oy, e1 := d.WindowOuterPosition("b")
					ix, iy, e2 := d.WindowInnerPosition("b")
					w, h, e3 := d.WindowOuterSize("b")
					if got := []int{ox, oy, ix, iy, w - int(b.size.Width), h - int(b.size.Height)}; !slices.Equal(got, []int{-40, 60, -39, 89, 2, 30}) || errors.Join(e1, e2, e3) != nil {
						t.Error(where, got, e1, e2, e3)
					}
				case "maximize", "minimize", "fullscreen":
					x, e1 := d.IsWindowMaximized("b")
					n, e2 := d.IsWindowMinimized("b")
					f, e3 := d.IsWindowFullscreen("b")
					if got, want := []bool{x, n, f}, []bool{s.name == "maximize", s.name == "minimize", s.name == "fullscreen"}; !slices.Equal(got, want) || errors.Join(e1, e2, e3) != nil {
						t.Error(where, s.name, got, e1, e2, e3)
					}
				}
			}
			if on, err := d.IsWindowFocused("b"); !on || err != nil {
				t.Error(where, "focused", on, err)
			}
			if on, err := d.IsWindowFocused("a"); on || err != nil {
				t.Error(where, "a is focused", on, err)
			}
			if err := d.ReloadWindow("b"); err != nil || !slices.Contains(g.pages[1].log, "reload") || len(g.pages[0].log) != 0 {
				t.Error(where, "reload", err, g.pages[0].log)
			}
			if len(a.log) != 0 {
				t.Errorf("%s the other window: %q", where, a.log)
			}
		}
		check("on the owner")
		if goos == "linux" && !slices.Contains(g.pages[1].log, "focus") {
			t.Error("the page has no focus")
		}
		if got := d.ListWindows(); !slices.Equal(got, []string{"a", "b"}) {
			t.Error(got)
		}
		// Without a label it is the main window, or the first one.
		if err := errors.Join(d.StartDragging(""), d.ToggleMaximize(" ")); err != nil || !slices.Equal(a.log, []string{"drag", "maximized true"}) {
			t.Error(err, a.log)
		}
		d.create("main")
		a.log = nil
		if err := d.StartDragging(""); err != nil || len(a.log) != 0 || !slices.Contains(g.panes[2].log, "drag") {
			t.Error(err, a.log)
		}
		go func() {
			d.running()
			_ = d.Call(func() { b.focused = false; g.pages[1].log = nil })
			check("from elsewhere")
			// The user is asked here and nobody refuses.
			if err := d.CloseWindow("b"); err != nil {
				t.Error(err)
			}
			d.running()
			d.running()
			if d.WindowExists("b") {
				t.Error("CloseWindow left the window")
			}
			w, _ := d.WindowByLabel("a")
			w.Close()
			for name, err := range map[string]error{"Show": w.Show(), "Reload": w.Reload(), "Focus": w.Focus()} {
				if !errors.Is(err, desktopadapter.ErrWindowClosed) {
					t.Error(name, "on a closed window:", err)
				}
			}
			if w.NativeHandle() != 0 || w.ToplevelHandle() != 0 || w.WebviewHandle() != 0 {
				t.Error("a closed window has a handle")
			}
			d.Quit()
		}()
		d.run(nil)
		if _, err := d.PrimaryMonitor(); !errors.Is(err, desktopadapter.ErrStopped) {
			t.Error(err)
		}
	})
}

// A smoke test does not take the keyboard away from the user.
func TestAdapterSmokeFocus(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	controls(t, func(o *desktopadapter.Options) { o.Settings.SmokeTest = true }, func(d *desk, g *glass, goos string) {
		d.create("a")
		g.panes[0].log = nil
		if err := d.FocusWindow("a"); err != nil || len(g.panes[0].log) != 0 {
			t.Error(err, g.panes[0].log)
		}
		if goos == "darwin" && g.launch != 1 {
			t.Error("the smoke test is in the Dock:", g.launch)
		}
		d.Quit()
		d.run(nil)
	})
}

// A window that is on its way out is in no list, also while its end is reported.
func TestAdapterListWithoutClosed(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	var app *desktopadapter.App
	controls(t, func(o *desktopadapter.Options) {
		o.Hooks = desktopadapter.NewHooks(desktopadapter.Callbacks{
			WindowLifecycleHooks: core.WindowLifecycleHooks{
				OnDestroyed: func(label string) {
					if all := app.ListWindows(); label == "a" && !slices.Equal(all, []string{"b"}) || app.WindowExists(label) {
						t.Errorf("at the end of %s: %q", label, all)
					}
				},
			},
		})
	}, func(d *desk, _ *glass, _ string) {
		app = d.App
		a := d.create("a")
		d.create("b")
		a.Close()
		d.Quit()
		d.run(nil)
	})
}

func TestAdapterFlagsOfLinux(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	controls(t, nil, func(d *desk, g *glass, goos string) {
		d.create("x11")
		d.create("wayland")
		if goos == "linux" {
			set := func(label, flag string, on bool) error {
				t.Helper()
				err := d.SetWindowFlag(label, flag, on)
				if got, e := d.WindowFlag(label, flag); e != nil || got != on && err == nil {
					t.Error(label, flag, on, "is", got, e)
				}
				return err
			}
			if err := errors.Join(set("x11", "maximizable", false), set("x11", "minimizable", false), set("x11", "closable", false), set("x11", "maximizable", true)); err != nil {
				t.Error(err)
			}
			d.want("buttons 102 false true true", "buttons 102 false false true", "buttons 102 false false false", "buttons 102 true false false")
			if err := errors.Join(set("wayland", "maximizable", true), set("wayland", "closable", false)); err != nil {
				t.Error(err)
			}
			if err := set("wayland", "minimizable", false); !errors.Is(err, errors.ErrUnsupported) {
				t.Error(err)
			}
			if on, err := d.WindowFlag("wayland", "minimizable"); !on || err != nil {
				t.Error("a refused flag is remembered", on, err)
			}
			d.want("buttons 202 true true true", "buttons 202 true true false", "buttons 202 true false false")
			if len(g.panes[0].log) != 1 || g.panes[0].log[0] != "closable false" {
				t.Errorf("%q", g.panes[0].log)
			}
			// A disabled window loses the focus of its page.
			g.panes[0].focused = true
			if err := errors.Join(set("x11", "enabled", false), set("x11", "enabled", true), set("wayland", "enabled", false), set("wayland", "enabled", true)); err != nil {
				t.Error(err)
			}
			if !slices.Equal(g.pages[0].log, []string{"focus"}) || len(g.pages[1].log) != 0 {
				t.Error(g.pages[0].log, g.pages[1].log)
			}
		}
		d.Quit()
		d.run(nil)
	})
}

func TestAdapterHandles(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	controls(t, nil, func(d *desk, g *glass, goos string) {
		d.create("a")
		b := d.create("b")
		got := map[string]uintptr{}
		get := func() {
			got["native"], got["top"], got["web"] = d.WindowNativeHandle("a"), d.WindowToplevelHandle("a"), d.WindowWebViewHandle("a")
			got["native b"], got["own b"], got["web b"] = d.WindowNativeHandle("b"), b.NativeHandle(), d.WindowWebViewHandle("b")
		}
		get()
		want := map[string]map[string]uintptr{
			"darwin":  {"native": 101, "top": 102, "web": 103, "native b": 201, "own b": 201, "web b": 203},
			"windows": {"native": 102, "top": 102, "web": 104, "native b": 202, "own b": 202, "web b": 202},
			"linux":   {"native": 105, "top": 102, "web": 103, "native b": 202, "own b": 202, "web b": 203},
		}[goos]
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%v, want %v", got, want)
		}
		go func() {
			d.running()
			got = map[string]uintptr{}
			get()
			if !reflect.DeepEqual(got, want) {
				t.Errorf("from elsewhere: %v, want %v", got, want)
			}
			d.Quit()
		}()
		switch goos {
		case "darwin":
			app := desktopadapter.DarwinApp{App: d.App}
			if app.WindowNSView("a") != 101 || app.WindowNSWindow("a") != 102 || app.WindowWKWebView("a") != 103 {
				t.Error("handles of macOS")
			}
		case "windows":
			app := desktopadapter.WindowsApp{App: d.App}
			if app.WindowHWND("a") != 102 || app.WindowWebViewHWND("a") != 104 || app.PrimaryHWND() != 102 || app.WindowDPIScale("a") != 1 {
				t.Error("handles of Windows")
			}
			d.create("main")
			if app.PrimaryHWND() != 302 {
				t.Error(app.PrimaryHWND())
			}
			if app.WindowCompositionDevice("a")|app.WindowCompositionRootVisual("a")|app.WindowCompositionWebViewVisual("a") != 0 {
				t.Error("composition without a host")
			}
			for label, want := range map[string]string{"a": "windows: DirectComposition is not active on this window", "x": `window "x" not found`} {
				for _, err := range []error{app.CommitComposition(label), app.AttachCompositionVisual(label, 1, core.NativeZOrderAbove)} {
					if err == nil || err.Error() != want {
						t.Error(err)
					}
				}
			}
		case "linux":
			app := desktopadapter.LinuxApp{App: d.App}
			d.want("xid of 102", "xid of 202")
			if app.WindowXID("a") != 105 || app.WindowXID("b") != 0 || app.WindowXID("x") != 0 {
				t.Error("XID")
			}
			if x, y, s := app.WindowWebViewOffset("a"); x != 3 || y != 27 || s != 1 {
				t.Error(x, y, s)
			}
			if x, y, s := app.WindowWebViewOffset("x"); x != 0 || y != 0 || s != 0 {
				t.Error(x, y, s)
			}
			d.want("xid of 102", "xid of 202", "offset 102 103")
			if g.gtkRefs == 0 || g.gtkRefs != g.gtkUnrefs {
				t.Errorf("GTKWindow refs=%d unrefs=%d, want equal and > 0", g.gtkRefs, g.gtkUnrefs)
			}
		}
		d.run(nil)
	})
}

func TestAdapterChildViews(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	controls(t, nil, func(d *desk, g *glass, goos string) {
		var host core.NativeChildHost
		window := "102 0"
		switch goos {
		case "darwin":
			host, window = desktopadapter.DarwinApp{App: d.App}, "101 103"
		case "windows":
			host = desktopadapter.WindowsApp{App: d.App}
		default:
			d.Quit()
			d.run(nil)
			return
		}
		d.create("a")
		go func() {
			if err := errors.Join(host.AttachNativeChildView("a", 77, core.NativeZOrderBelow), host.AttachNativeChildView("a", 78, core.NativeZOrderAbove), host.DetachNativeChildView("a", 77)); err != nil {
				t.Error(err)
			}
			d.want("attach "+window+" 77 1", "attach "+window+" 78 0", "detach 77")
			if err := host.DetachNativeChildView("x", 77); err == nil || err.Error() != `window "x" not found` {
				t.Error(err)
			}
			d.Quit()
		}()
		d.run(nil)
	})
	controls(t, func(o *desktopadapter.Options) { o.Native = desktopadapter.Native{} }, func(d *desk, _ *glass, _ string) {
		d.create("a")
		if err := (desktopadapter.WindowsApp{App: d.App}).AttachNativeChildView("a", 1, 0); !errors.Is(err, errors.ErrUnsupported) {
			t.Error("without a native half:", err)
		}
		d.Quit()
		d.run(nil)
	})
}

func TestAdapterMonitors(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	controls(t, nil, func(d *desk, g *glass, _ string) {
		name := "one"
		one := core.MonitorInfo{Name: &name, Size: core.MonitorSize{Width: 1000, Height: 500}, ScaleFactor: 1,
			WorkArea: core.MonitorWorkArea{Position: core.MonitorPosition{Y: 25}, Size: core.MonitorSize{Width: 1000, Height: 475}}}
		two := one
		two.Name, two.ScaleFactor, two.Position, two.WorkArea.Position = nil, 1.5, core.MonitorPosition{X: -1000, Y: -20}, core.MonitorPosition{X: -1000, Y: 5}
		same := func(what string, got *core.MonitorInfo, err error, want *core.MonitorInfo) {
			t.Helper()
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %+v %v, want %+v", what, got, err, want)
			}
		}
		// Before any window.
		m, err := d.PrimaryMonitor()
		same("primary", m, err, &one)
		if all, err := d.AvailableMonitors(); err != nil || !reflect.DeepEqual(all, []core.MonitorInfo{one, two}) {
			t.Error(all, err)
		}
		if x, y, err := d.CursorPosition(); x != -12.5 || y != 40 || err != nil {
			t.Error(x, y, err)
		}
		for _, p := range []struct {
			x, y float64
			want *core.MonitorInfo
		}{{0, 0, &one}, {999.9, 499.9, &one}, {1000, 0, nil}, {0, 500, nil}, {-0.1, 0, &two}, {-1000, -20, &two}, {-1000.1, 0, nil}, {-5, 480, nil}, {math.NaN(), 0, nil}} {
			m, err := d.MonitorFromPoint(p.x, p.y)
			same(fmt.Sprint(p.x, p.y), m, err, p.want)
		}
		if _, err := d.CurrentMonitor(""); err == nil || err.Error() != `window "main" not found` {
			t.Error(err)
		}
		d.create("a")
		m, err = d.CurrentMonitor("")
		same("current", m, err, &two)
		g.lost = true // the system names neither
		m, err = d.CurrentMonitor("a")
		same("unknown", m, err, &one)
		g.monitors = nil
		m, err = d.PrimaryMonitor()
		same("none", m, err, nil)
		if all, err := d.AvailableMonitors(); err != nil || len(all) != 0 {
			t.Error(all, err)
		}
		d.Quit()
		d.run(nil)
	})
}

func TestAdapterIcons(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	type iconApp interface {
		SetAppIcon([]byte) error
		SetWindowIcon(string, []byte, int, int) error
		SetWindowIconBytes(string, []byte) error
	}
	one := image.NewRGBA(image.Rect(0, 0, 1, 1))
	one.Set(0, 0, color.RGBA{R: 255, A: 255})
	var file bytes.Buffer
	if err := png.Encode(&file, one); err != nil {
		t.Fatal(err)
	}
	red := file.Bytes()
	controls(t, nil, func(d *desk, g *glass, goos string) {
		d.create("a")
		var app iconApp = desktopadapter.WindowsApp{App: d.App}
		switch goos {
		case "darwin":
			dock := desktopadapter.DarwinApp{App: d.App}
			if err := errors.Join(dock.SetAppIcon([]byte("x")), dock.SetAppIcon(nil)); err != nil {
				t.Error(err)
			}
			d.want(`dock icon "x"`, `dock icon ""`)
			d.Quit()
			d.run(nil)
			return
		case "linux":
			app = desktopadapter.LinuxApp{App: d.App}
		}
		pixels := []byte{1, 2, 3, 4, 5, 6, 7, 8}
		if err := errors.Join(app.SetWindowIcon("a", pixels, 2, 1), app.SetWindowIconBytes("a", red)); err != nil {
			t.Error(err)
		}
		pixels[0] = 9 // the caller may use it again
		if want := []string{"icon 2x1 [1 2 3 4 5 6 7 8]", "icon 1x1 [255 0 0 255]"}; !slices.Equal(g.panes[0].log, want) {
			t.Errorf("%q", g.panes[0].log)
		}
		if err := errors.Join(app.SetWindowIcon("a", nil, 0, 0), app.SetWindowIconBytes("a", nil)); err != nil {
			t.Error(err)
		}
		d.want("clear icon 102", "clear icon 102")
		for _, bad := range []struct {
			err  error
			want string
		}{
			{app.SetWindowIcon("a", pixels, 0, 1), goos + ": icon dimensions must be positive (got 0x1)"},
			{app.SetWindowIcon("a", pixels, 2, 2), goos + ": icon RGBA buffer length 8 does not match 2x2*4 (16)"},
			{app.SetWindowIcon("a", pixels, 1<<40, 1<<40), fmt.Sprintf("%s: icon dimensions out of range (%dx%d)", goos, 1<<40, 1<<40)},
			{app.SetWindowIconBytes("a", []byte("no image")), goos + ": decode icon image: "},
			{app.SetAppIcon([]byte("no image")), goos + ": decode icon image: "},
			{app.SetWindowIcon("x", pixels, 2, 1), `window "x" not found`},
		} {
			if bad.err == nil || !strings.HasPrefix(bad.err.Error(), bad.want) {
				t.Errorf("%v, want %s", bad.err, bad.want)
			}
		}
		// The one of the application is for all windows, also for later ones.
		g.panes[0].log = nil
		if err := app.SetAppIcon(red); err != nil {
			t.Error(err)
		}
		d.create("b")
		go func() {
			d.running()
			pageWindow(d, "page")
			d.running()
			d.running()
			_ = d.Call(func() {
				for i, p := range g.panes {
					if !slices.Equal(p.log, []string{"icon 1x1 [255 0 0 255]"}) {
						t.Errorf("window %d: %q", i, p.log)
					}
				}
			})
			if err := app.SetAppIcon(nil); err != nil {
				t.Error(err)
			}
			d.create("plain")
			_ = d.Call(func() {
				if len(g.panes[3].log) != 0 {
					t.Error(g.panes[3].log)
				}
			})
			d.Quit()
		}()
		d.run(nil)
	})
}

func TestAdapterLooks(t *testing.T) {
	guitest.Headless(t, "tauriruntimewry on an event loop and windows in memory")
	controls(t, nil, func(d *desk, g *glass, goos string) {
		w := d.create("a")
		g.panes[0].log = nil
		log := func(want ...string) {
			t.Helper()
			if !slices.Equal(g.panes[0].log, want) {
				t.Errorf("%q, want %q", g.panes[0].log, want)
			}
			g.panes[0].log = nil
		}
		mac := desktopadapter.DarwinApp{App: d.App}
		if goos != "linux" {
			var app interface {
				SetWindowBackgroundColor(string, float64, float64, float64, float64) error
			} = mac
			if goos == "windows" {
				app = desktopadapter.WindowsApp{App: d.App}
			}
			if err := app.SetWindowBackgroundColor("a", 1.5, 0.5, -1, 0.2); err != nil {
				t.Error(err)
			}
			log("background {255 128 0 51}")
			if !slices.Contains(g.pages[0].log, "background {255 128 0 51}") {
				t.Error(g.pages[0].log)
			}
			if err := app.SetWindowBackgroundColor("a", 0, math.Inf(1), 0, 0); err == nil || !strings.HasPrefix(err.Error(), goos+": background color channels must be finite") {
				t.Error(err)
			}
		}
		if goos == "darwin" {
			if err := errors.Join(mac.SetTitleBarStyle(w, "Overlay"), mac.SetTitleBarStyle(w, "transparent"), mac.SetTitleBarStyle(w, ""), mac.SetTrafficLightPosition(w, 7, 9)); err != nil {
				t.Error(err)
			}
			log("transparent bar true", "full size true", "transparent bar true", "full size false", "transparent bar false", "full size true", "lights {7 9}")
			if err := mac.SetTitleBarStyle(w, "odd"); err == nil || !strings.HasPrefix(err.Error(), `darwin: invalid titleBarStyle "odd"`) {
				t.Error(err)
			}
			if err := mac.SetWebviewZoom("a", 1.25); err != nil || !slices.Contains(g.pages[0].log, "zoom 1.25") {
				t.Error(err, g.pages[0].log)
			}
			for _, bad := range []float64{0, -1, math.NaN(), math.Inf(1)} {
				if err := mac.SetWebviewZoom("a", bad); err == nil || !strings.HasPrefix(err.Error(), "darwin: zoom factor must be positive and finite") {
					t.Error(bad, err)
				}
			}
			if !mac.SetActivationPolicy(2) || mac.ActivationPolicy() != 2 || g.policy != 2 || g.launch != 2 {
				t.Error(g.policy, g.launch)
			}
		}
		for theme, bad := range map[string]string{"auto": "linux", "system": "linux", "pink": "linux windows"} {
			err := d.SetWindowTheme("a", theme)
			if want := strings.Contains(bad, goos); (err != nil) != want || want && !strings.HasPrefix(err.Error(), goos+": invalid window theme") {
				t.Error(theme, err)
			}
		}
		d.Quit()
		d.run(nil)
	})
}

func TestAppHandleMonitorResults(t *testing.T) {
	guitest.Headless(t, "two monitors on an in-memory desktop without windows")
	controls(t, nil, func(d *desk, g *glass, _ string) {
		// Build the adapter lazily without creating a window.
		if _, _, err := d.CursorPosition(); err != nil {
			d.t.Fatal(err)
		}
		app, err := gourirt.AppHandleFor(d.App)
		if err != nil {
			d.t.Fatal(err)
		}
		primary, err := app.PrimaryMonitor()
		if err != nil || primary == nil {
			d.t.Fatal(primary, err)
		}
		b, err := ipc.MarshalTauriJSON(primary)
		const want = `{"name":"one","size":{"width":1000,"height":500},"position":{"x":0,"y":0},"workArea":{"position":{"x":0,"y":25},"size":{"width":1000,"height":475}},"scaleFactor":1}`
		if err != nil || string(b) != want {
			d.t.Errorf("primary %s %v", b, err)
		}
		displays, err := app.AvailableMonitors()
		if err != nil || len(displays) != 2 || !reflect.DeepEqual(*primary, displays[0]) {
			d.t.Fatal(displays, err)
		}
		if other := displays[1]; other.Name != nil || other.ScaleFactor != 1.5 || other.Position.X != -1000 || other.WorkArea == nil || other.WorkArea.Position.Y != 5 {
			d.t.Error(other)
		}
		point, err := app.MonitorFromPoint(14.0, 40.0)
		if err != nil || !reflect.DeepEqual(point, primary) {
			d.t.Error(point, err)
		}
		point, err = app.MonitorFromPoint(-0.125, 0)
		if err != nil || !reflect.DeepEqual(point, &displays[1]) {
			d.t.Error(point, err)
		}
		if point, err = app.MonitorFromPoint(1000, 0); err != nil || point != nil {
			d.t.Error(point, err)
		}
		g.monitors = nil
		if m, err := app.PrimaryMonitor(); err != nil || m != nil {
			d.t.Error(m, err)
		}
		if ms, err := app.AvailableMonitors(); err != nil || ms == nil || len(ms) != 0 {
			d.t.Error(ms, err)
		}
		d.Quit()
		d.run(nil)
	})
}
