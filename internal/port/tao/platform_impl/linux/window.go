// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/window.rs.
package linux

import (
	"cmp"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type WindowId uint32

func DummyWindowId() WindowId                         { return ^WindowId(0) }
func (i WindowId) Equal(o tao.PlatformWindowId) bool  { j, ok := o.(WindowId); return ok && i == j }
func (i WindowId) Compare(o tao.PlatformWindowId) int { return cmp.Compare(i, o.(WindowId)) }
func (i WindowId) String() string                     { return fmt.Sprint(uint32(i)) }

// Native handles and signal state are GTK-thread only. The cache and
// request queue are separate so a GTK callback never reenters a locked cache.
type Window struct {
	retired []*tao.Fullscreen
	*EventLoopWindowTarget
	id                          WindowId
	native, box, css, ime       uintptr
	background                  *tao.RGBA
	wired, closing              bool
	dead                        atomic.Bool
	depth                       int
	idleMax                     map[uint32]*WindowMaximizeProcess
	mu                          sync.RWMutex
	inner, outer                GdkRectangle
	scale                       float64
	maximized, minimized, above bool
	constraints                 tao.WindowSizeConstraints
	fullscreen                  *tao.Fullscreen
	preferred                   *tao.Theme
}

var _ tao.PlatformWindowBackend = Backend{}
var _ tao.PlatformWindow = (*Window)(nil)
var errDestroyed = errors.New("GTK window destroyed during operation")

// A GTK call can synchronously emit destroy. Stop a multi-call operation
// before its next use of the handle, and defer unrefs until the outer call exits.
func (w *Window) handle() uintptr {
	if w.dead.Load() {
		panic(errDestroyed)
	}
	return w.native
}

func (w *Window) during(f func()) {
	if w.dead.Load() {
		return
	}
	w.depth++
	defer func() {
		w.depth--
		if w.depth == 0 && w.dead.Load() {
			w.release()
		}
		if p := recover(); p != nil && p != errDestroyed {
			panic(p)
		}
	}()
	f()
}

func (w *Window) request(f func()) {
	if !w.dead.Load() {
		w.post(func() { w.during(f) })
	}
}

func (w *Window) signal(obj uintptr, name string, fn func(signalPtr) bool) uintptr {
	w.handle()
	return w.g.connect(obj, name, func(event signalPtr) (stop bool) { w.during(func() { stop = fn(event) }); return })
}

func (w *Window) destroyed() {
	if w.dead.Swap(true) {
		return
	}
	if w.wired {
		w.emit(tao.WindowEventDestroyed{})
	}
	if w.EventLoop.windows[w.id] == w {
		delete(w.EventLoop.windows, w.id)
	}
	if w.depth == 0 {
		w.release()
	}
}

func (w *Window) release() {
	for id, process := range w.idleMax {
		process.Close()
		w.g.GSourceRemove(id)
	}
	for _, obj := range []uintptr{w.ime, w.css, w.box, w.native} {
		if obj != 0 {
			w.g.GObjectUnref(obj)
		}
	}
	w.native = 0
	w.mu.Lock()
	old := w.fullscreen
	w.fullscreen = nil
	w.mu.Unlock()
	releaseMode(old)
	for _, mode := range w.retired {
		releaseMode(mode)
	}
	w.retired = nil
}

func (w *Window) Close() {
	if !w.onThread() {
		w.request(w.Close)
		return
	}
	if w.closing || w.dead.Load() {
		return
	}
	w.closing = true
	w.during(func() { w.g.GtkWidgetDestroy(w.handle()); w.destroyed() })
}

func (w *Window) GTKWindow() uintptr {
	if w.onThread() && !w.dead.Load() {
		return w.native
	}
	return 0
}

func (w *Window) DefaultVBox() uintptr {
	if w.GTKWindow() != 0 {
		return w.box
	}
	return 0
}

// TransientParent holds a reference to a caller-owned GtkWindow. Builder
// copies share the reference. A build consumes it, even on failure. The loop
// releases abandoned references on Close. All access stays on the GTK thread.
type TransientParent struct {
	target          *EventLoopWindowTarget
	window, handler uintptr
	destroyed       bool
}

// RetainTransientParent borrows a live GtkWindow, including a plain window
// without a GtkApplication id. It never adopts or destroys that window.
func (t *EventLoopWindowTarget) RetainTransientParent(window uintptr) (*TransientParent, error) {
	if window == 0 || !t.onThread() || t.app == 0 || t.closed {
		return nil, errors.New("expected a live GtkWindow on the GTK thread")
	}
	p := &TransientParent{target: t, window: t.g.GObjectRef(window)}
	p.handler = t.g.connect(window, "destroy", func(signalPtr) bool { p.destroyed = true; return false })
	if p.handler == 0 {
		t.g.GObjectUnref(window)
		return nil, errors.New("cannot watch GTK parent destruction")
	}
	if t.parents == nil {
		t.parents = make(map[*TransientParent]struct{})
	}
	t.parents[p] = struct{}{}
	return p, nil
}

// Clone gives a cloned builder its own single-use parent on the GTK thread.
func (p *TransientParent) Clone() (*TransientParent, error) {
	if p == nil || p.target == nil || !p.target.onThread() || p.window == 0 || p.destroyed {
		return nil, errors.New("GTK transient parent unavailable")
	}
	return p.target.RetainTransientParent(p.window)
}

func (p *TransientParent) Close() {
	if p == nil || p.target == nil || !p.target.onThread() || p.window == 0 {
		return
	}
	if _, held := p.target.parents[p]; !held {
		return
	}
	delete(p.target.parents, p)
	p.release()
}
func (p *TransientParent) release() {
	obj := p.window
	p.window = 0
	if !p.destroyed {
		p.target.g.GSignalHandlerDisconnect(obj, p.handler)
	}
	p.target.g.GObjectUnref(obj)
}

func (Backend) NewWindow(target tao.PlatformEventLoopWindowTarget, a tao.WindowAttributes, s tao.PlatformSpecificWindowBuilderAttributes) (tao.PlatformWindow, error) {
	t, ok := target.(*EventLoopWindowTarget)
	if !ok || !t.onThread() || t.app == 0 {
		return nil, errors.New("expected live GTK target on its owning thread")
	}
	attrs := DefaultWindowBuilderAttributes()
	if s != nil {
		attrs = s.(PlatformSpecificWindowBuilderAttributes)
	}
	if p := attrs.RawParent; p != nil {
		if _, ok := t.parents[p]; !ok || p.target != t {
			return nil, errors.New("invalid or consumed GTK parent")
		}
		delete(t.parents, p)
		defer p.release()
		if p.destroyed || attrs.Parent != nil {
			return nil, errors.New("invalid GTK transient parent")
		}
	}
	if attrs.Parent != nil && (attrs.Parent.EventLoopWindowTarget != t || attrs.Parent.dead.Load()) {
		return nil, errors.New("invalid GTK transient parent")
	}
	native := t.g.GtkApplicationWindowNew(t.app)
	if native == 0 {
		return nil, errors.New("GtkApplicationWindowNew failed")
	}
	w, err := t.wrap(native, &a, attrs)
	if err != nil {
		return nil, err
	}
	return w, nil
}

func (t *EventLoopWindowTarget) NewFromGTKWindow(native uintptr) (*Window, error) {
	if native == 0 || !t.onThread() || t.app == 0 {
		return nil, errors.New("invalid GTK window or owner")
	}
	return t.wrap(native, nil, PlatformSpecificWindowBuilderAttributes{})
}

func (t *EventLoopWindowTarget) wrap(native uintptr, a *tao.WindowAttributes, p PlatformSpecificWindowBuilderAttributes) (*Window, error) {
	g := t.g
	g.GObjectRef(native) // GTK owns the original toplevel reference until destroy.
	w := &Window{EventLoopWindowTarget: t, native: native, id: WindowId(g.GtkApplicationWindowGetId(native)), idleMax: make(map[uint32]*WindowMaximizeProcess)}
	if t.windows[w.id] != nil {
		g.GObjectUnref(native)
		return nil, errors.New("duplicate GTK window id")
	}
	t.windows[w.id] = w
	// This lifetime guard must precede show and any externally installed signals.
	if g.connect(native, "destroy", func(signalPtr) bool { w.destroyed(); return false }) == 0 {
		delete(t.windows, w.id)
		if a != nil {
			g.GtkWidgetDestroy(native)
		}
		g.GObjectUnref(native)
		return nil, errors.New("could not connect GTK destroy handler")
	}
	var err error
	w.during(func() {
		if a != nil {
			err = w.create(*a, p)
			if err != nil {
				return
			}
		}
		w.setupSignals()
		if a != nil && a.WindowIcon != nil {
			w.icon(a.WindowIcon.Inner())
		}
		w.handle()
		w.css = g.GtkCssProviderNew()
		if w.css == 0 {
			err = errors.New("GtkCssProviderNew failed")
			return
		}
		if a != nil {
			w.SetSkipTaskbar(p.SkipTaskbar)
			w.SetBackgroundColor(a.BackgroundColor)
		}
	})
	if err != nil {
		w.Close()
		return nil, err
	}
	if w.dead.Load() {
		return nil, errDestroyed
	}
	return w, nil
}

func (w *Window) create(a tao.WindowAttributes, p PlatformSpecificWindowBuilderAttributes) error {
	g := w.g
	w.constraints = a.InnerSizeConstraints
	w.above = a.AlwaysOnTop
	w.preferred = copyValue(a.PreferredTheme)
	w.fullscreen = cloneMode(a.Fullscreen)
	g.GtkWindowSetAcceptFocus(w.handle(), flag(a.Focusable && a.Focused))
	if p.RawParent != nil {
		if p.RawParent.destroyed {
			return errDestroyed
		}
		g.GtkWindowSetTransientFor(w.handle(), p.RawParent.window)
	} else if p.Parent != nil {
		if p.Parent.dead.Load() {
			return errDestroyed
		}
		g.GtkWindowSetTransientFor(w.handle(), p.Parent.handle())
	}
	scale := float64(g.GtkWidgetGetScaleFactor(w.handle()))
	size := dpi.LogicalSizeI32{Width: 800, Height: 600}
	if a.InnerSize != nil {
		size, _ = a.InnerSize.ToLogicalI32(scale)
	}
	g.GtkWindowSetDefaultSize(w.handle(), size.Width, size.Height)
	var configure uintptr
	configure = w.signal(w.handle(), "configure-event", func(signalPtr) bool {
		if configure != 0 {
			id := configure
			configure = 0
			g.GSignalHandlerDisconnect(w.handle(), id)
			if a.Maximized {
				g.GtkWindowMaximize(w.handle())
			}
			g.GtkWindowSetResizable(w.handle(), flag(a.Resizable))
		}
		return false
	})
	g.GtkWindowSetDeletable(w.handle(), flag(a.Closable))
	if err := SetSizeConstraints(widget{w}, w.constraints); err != nil {
		return err
	}
	if a.Position != nil {
		pos, _ := a.Position.ToLogicalI32(scale)
		g.GtkWindowMove(w.handle(), pos.X, pos.Y)
	}
	if p.RGBAVisual || a.Transparent {
		if screen := g.GtkWindowGetScreen(w.handle()); screen != 0 {
			if visual := g.GdkScreenGetRgbaVisual(screen); visual != 0 {
				g.GtkWidgetSetVisual(w.handle(), visual)
			}
		}
	}
	if p.AppPaintable || a.Transparent {
		g.GtkWidgetSetAppPaintable(w.handle(), 1)
	}
	if !p.DoubleBuffered && !w.wayland {
		g.GtkWidgetSetDoubleBuffered(w.handle(), 0)
	}
	if p.DefaultVBox {
		w.handle()
		w.box = g.GtkBoxNew(1, 0)
		if w.box == 0 {
			return errors.New("GtkBoxNew failed")
		}
		g.GObjectRefSink(w.box)
		g.GtkContainerAdd(w.handle(), w.box)
	}
	g.GtkWindowSetTitle(w.handle(), a.Title)
	if a.Fullscreen != nil {
		w.applyFullscreen(a.Fullscreen)
	}
	g.GtkWidgetSetVisible(w.handle(), flag(a.Visible))
	g.GtkWindowSetDecorated(w.handle(), flag(a.Decorations))
	if w.wayland && !a.Decorations {
		g.GtkWindowSetTitlebar(w.handle(), g.GtkEventBoxNew())
	}
	if a.AlwaysOnBottom {
		g.GtkWindowSetKeepBelow(w.handle(), 1)
	}
	if a.AlwaysOnTop {
		g.GtkWindowSetKeepAbove(w.handle(), 1)
	}
	if a.VisibleOnAllWorkspaces {
		g.GtkWindowStick(w.handle())
	}
	if theme := w.resolveTheme(w.preferred); theme != nil {
		w.preferDark(*theme)
	}
	w.show(a.Visible)
	if a.Focusable && !a.Focused {
		var draw uintptr
		draw = w.signal(w.handle(), "draw", func(signalPtr) bool {
			if draw != 0 {
				id := draw
				draw = 0
				g.GtkWindowSetAcceptFocus(w.handle(), 1)
				g.GSignalHandlerDisconnect(w.handle(), id)
			}
			return false
		})
	}
	w.request(func() { w.wireUpEvents(a.Transparent && p.AutoTransparent, a.Fullscreen != nil, p.CursorMoved) })
	return nil
}

func (w *Window) root(r GdkRectangle) GdkRectangle {
	if h := w.g.GtkWidgetGetWindow(w.handle()); h != 0 {
		w.g.GdkWindowGetRootOrigin(h, &r.X, &r.Y)
	}
	return r
}

func (w *Window) setupSignals() {
	g := w.g
	w.scale = float64(g.GtkWidgetGetScaleFactor(w.handle()))
	var r GdkRectangle
	g.GtkWindowGetPosition(w.handle(), &r.X, &r.Y)
	w.outer = w.root(r)
	g.GtkWindowGetSize(w.handle(), &r.Width, &r.Height)
	w.inner = r
	// window.rs:330 initializes the outer size from root_origin too.
	origin := w.root(r)
	w.outer.Width, w.outer.Height = origin.X, origin.Y
	w.signal(w.handle(), "configure-event", func(e signalPtr) bool {
		in := g.decode("configure-event", e).rect
		out := in
		if h := g.GtkWidgetGetWindow(w.handle()); h != 0 {
			g.GdkWindowGetFrameExtents(h, &out)
		}
		w.mu.Lock()
		w.inner, w.outer = in, out
		w.mu.Unlock()
		return false
	})
	w.maximized = g.GtkWindowIsMaximized(w.handle()) != 0
	w.signal(w.handle(), "window-state-event", func(e signalPtr) bool {
		s := g.decode("window-state-event", e).state
		w.mu.Lock()
		w.maximized, w.minimized, w.above = s&4 != 0, s&2 != 0, s&32 != 0
		w.mu.Unlock()
		return false
	})
	w.signal(w.handle(), "notify::scale-factor", func(signalPtr) bool {
		scale := float64(g.GtkWidgetGetScaleFactor(w.handle()))
		w.mu.Lock()
		if w.scale == scale {
			w.mu.Unlock()
			return false
		}
		w.scale = scale
		size := physicalSize(w.inner, scale)
		w.mu.Unlock()
		// Gouri reports DPI changes even when the logical size stays the same.
		w.emit(tao.WindowEventScaleFactorChanged{ScaleFactor: scale, NewInnerSize: &size})
		return false
	})
}

type widget struct{ w *Window }

func (v widget) Ref()   { v.w.g.GObjectRef(v.w.handle()) }
func (v widget) Unref() { v.w.g.GObjectUnref(v.w.native) }
func (v widget) ScaleFactor() float64 {
	return float64(v.w.g.GtkWidgetGetScaleFactor(v.w.handle()))
}

func (v widget) Maximize()           { v.w.g.GtkWindowMaximize(v.w.handle()) }
func (v widget) SetResizable(b bool) { v.w.g.GtkWindowSetResizable(v.w.handle(), flag(b)) }
func (v widget) SetGeometryHints(h GDKGeometry, m GDKWindowHints) {
	v.w.g.GtkWindowSetGeometryHints(v.w.handle(), 0, &h, uint32(m))
}

func (w *Window) Id() tao.PlatformWindowId { return w.id }
func (w *Window) ScaleFactor() float64     { w.mu.RLock(); defer w.mu.RUnlock(); return w.scale }
func (w *Window) RequestRedraw() {
	l := w.EventLoop
	l.mu.Lock()
	if w.dead.Load() || l.closed {
		l.mu.Unlock()
		return
	}
	l.draws = append(l.draws, w.id)
	l.mu.Unlock()
	if !l.onThread() {
		l.g.GMainContextWakeup(l.context)
	}
}

func physicalPosition(r GdkRectangle, s float64) dpi.PhysicalPosition {
	p, _ := (dpi.LogicalPosition{X: float64(r.X), Y: float64(r.Y)}).ToPhysicalI32(s)
	return p
}

func physicalSize(r GdkRectangle, s float64) dpi.PhysicalSize {
	p, _ := (dpi.LogicalSize{Width: float64(uint32(r.Width)), Height: float64(uint32(r.Height))}).ToPhysicalU32(s)
	return p
}

func (w *Window) InnerPosition() (dpi.PhysicalPosition, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return physicalPosition(w.inner, w.scale), nil
}

func (w *Window) OuterPosition() (dpi.PhysicalPosition, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return physicalPosition(w.outer, w.scale), nil
}

func (w *Window) InnerSize() dpi.PhysicalSize {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return physicalSize(w.inner, w.scale)
}

func (w *Window) OuterSize() dpi.PhysicalSize {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return physicalSize(w.outer, w.scale)
}

func (w *Window) SetOuterPosition(pos dpi.Position) {
	p, _ := pos.ToLogicalI32(w.ScaleFactor())
	w.request(func() { w.g.GtkWindowMove(w.handle(), p.X, p.Y) })
}

func (w *Window) SetInnerSize(size dpi.Size) {
	s, _ := size.ToLogicalI32(w.ScaleFactor())
	w.request(func() { w.g.GtkWindowResize(w.handle(), s.Width, s.Height) })
}

func (w *Window) setSizeConstraints(c tao.WindowSizeConstraints) {
	w.constraints = c
	w.request(func() { _ = SetSizeConstraints(widget{w}, c) })
}

func (w *Window) SetMinInnerSize(s dpi.Size) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.constraints
	c.MinWidth, c.MinHeight = nil, nil
	if s != nil {
		c.MinWidth, c.MinHeight = tao.ExtractWidthHeight(s)
	}
	w.setSizeConstraints(c)
}

func (w *Window) SetMaxInnerSize(s dpi.Size) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.constraints
	c.MaxWidth, c.MaxHeight = nil, nil
	if s != nil {
		c.MaxWidth, c.MaxHeight = tao.ExtractWidthHeight(s)
	}
	w.setSizeConstraints(c)
}

func (w *Window) SetInnerSizeConstraints(c tao.WindowSizeConstraints) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.setSizeConstraints(c)
}

func (w *Window) SetTitle(s string) { w.request(func() { w.g.GtkWindowSetTitle(w.handle(), s) }) }
func (w *Window) Title() string {
	if h := w.GTKWindow(); h != 0 {
		return w.g.text(w.g.GtkWindowGetTitle(h))
	}
	return ""
}

func (w *Window) show(b bool) {
	if b {
		w.g.GtkWidgetShowAll(w.handle())
	} else {
		w.g.GtkWidgetHide(w.handle())
	}
}

func (w *Window) SetVisible(b bool) { w.request(func() { w.show(b) }) }
func (w *Window) SetFocus() {
	if !w.onThread() {
		// Check native visibility on the owner without posting a second
		// request behind newer operations.
		w.request(func() {
			if !w.IsMinimized() && w.g.GtkWidgetGetVisible(w.handle()) != 0 {
				w.g.GtkWindowPresentWithTime(w.handle(), 0)
			}
		})
		return
	}
	if h := w.GTKWindow(); h != 0 && !w.IsMinimized() && w.g.GtkWidgetGetVisible(h) != 0 {
		w.request(func() { w.g.GtkWindowPresentWithTime(w.handle(), 0) })
	}
}

func (w *Window) SetFocusable(b bool) {
	if !w.onThread() {
		w.request(func() { w.SetFocusable(b) })
		return
	}
	w.during(func() { w.g.GtkWindowSetAcceptFocus(w.handle(), flag(b)) })
}

func (w *Window) SetMinimizable(bool)                  {}
func (w *Window) SetMaximizable(bool)                  {}
func (w *Window) IsMinimizable() bool                  { return true }
func (w *Window) IsMaximizable() bool                  { return true }
func (w *Window) SetContentProtection(bool)            {}
func (w *Window) SetImePosition(dpi.Position)          {}
func (w *Window) SetCursorGrab(bool) tao.ExternalError { return nil }
func (w *Window) SetMinimized(b bool) {
	w.request(func() {
		if b {
			w.g.GtkWindowIconify(w.handle())
		} else {
			w.g.GtkWindowDeiconify(w.handle())
		}
	})
}

func (w *Window) SetMaximized(b bool) {
	owner := w.onThread()
	resizable := owner && w.IsResizable()
	w.request(func() {
		if !owner {
			resizable = w.IsResizable()
		}
		if !b {
			w.g.GtkWindowUnmaximize(w.handle())
			return
		}
		process := NewWindowMaximizeProcess(widget{w}, resizable)
		var id uint32
		id = w.g.idle(200, func() (again bool) {
			w.during(func() { again = process.NextStep() == ControlFlowContinue })
			if !again {
				delete(w.idleMax, id)
				process.Close()
			}
			return again && !w.dead.Load()
		})
		if id == 0 {
			process.Close()
		} else {
			w.idleMax[id] = process
		}
	})
}

func (w *Window) SetResizable(b bool) {
	w.request(func() { w.g.GtkWindowSetResizable(w.handle(), flag(b)) })
}

func (w *Window) SetClosable(b bool) {
	w.request(func() { w.g.GtkWindowSetDeletable(w.handle(), flag(b)) })
}

func (w *Window) SetDecorations(b bool) {
	w.request(func() { w.g.GtkWindowSetDecorated(w.handle(), flag(b)) })
}

func (w *Window) SetAlwaysOnBottom(b bool) {
	w.request(func() { w.g.GtkWindowSetKeepBelow(w.handle(), flag(b)) })
}

func (w *Window) SetAlwaysOnTop(b bool) {
	w.request(func() { w.g.GtkWindowSetKeepAbove(w.handle(), flag(b)) })
}

func (w *Window) IsResizable() bool {
	h := w.GTKWindow()
	return h != 0 && w.g.GtkWindowGetResizable(h) != 0
}

func (w *Window) IsClosable() bool {
	h := w.GTKWindow()
	return h != 0 && w.g.GtkWindowGetDeletable(h) != 0
}

func (w *Window) IsDecorated() bool {
	h := w.GTKWindow()
	return h != 0 && w.g.GtkWindowGetDecorated(h) != 0
}

func (w *Window) IsVisible() bool {
	h := w.GTKWindow()
	return h != 0 && w.g.GtkWidgetIsVisible(h) != 0
}

func (w *Window) IsFocused() bool {
	h := w.GTKWindow()
	return h != 0 && w.g.GtkWindowIsActive(h) != 0
}

func (w *Window) IsAlwaysOnTop() bool { w.mu.RLock(); defer w.mu.RUnlock(); return w.above }
func (w *Window) IsMaximized() bool   { w.mu.RLock(); defer w.mu.RUnlock(); return w.maximized }
func (w *Window) IsMinimized() bool   { w.mu.RLock(); defer w.mu.RUnlock(); return w.minimized }
func cloneMode(f *tao.Fullscreen) *tao.Fullscreen {
	c := copyValue(f)
	if c != nil {
		c.Monitor = copyValue(f.Monitor)
		if c.Monitor != nil {
			if m, ok := c.Monitor.Inner().(*MonitorHandle); ok {
				owned := tao.NewMonitorHandle(m.Clone())
				c.Monitor = &owned
			}
		}
		if f.Exclusive != nil {
			x := f.Exclusive.Clone()
			c.Exclusive = &x
		}
	}
	return c
}

func releaseMode(f *tao.Fullscreen) {
	if f != nil && f.Monitor != nil {
		if m, ok := f.Monitor.Inner().(*MonitorHandle); ok {
			m.Close()
		}
	}
	if f.IsExclusive() {
		f.Exclusive.Close()
	}
}

func (w *Window) SetFullscreen(f *tao.Fullscreen) error {
	// A selected monitor owns a GTK reference. It must be cloned on its
	// owner before the caller releases it.
	if !w.onThread() && f != nil && (f.Monitor != nil || f.Exclusive != nil) {
		return errors.New("fullscreen handle needs the GTK thread")
	}
	if w.dead.Load() {
		return errDestroyed
	}
	next := cloneMode(f)
	w.mu.Lock()
	if w.dead.Load() {
		w.mu.Unlock()
		releaseMode(next)
		return errDestroyed
	}
	old := w.fullscreen
	w.fullscreen = next
	// Publish the cached value and enqueue in the same order. A later
	// request must keep this reference alive through native dispatch.
	if old != nil {
		w.retired = append(w.retired, old)
	}
	ok := w.post(func() {
		w.during(func() {
			if old != nil {
				w.mu.Lock()
				w.retired[0] = nil
				w.retired = w.retired[1:]
				w.mu.Unlock()
				defer releaseMode(old)
			}
			w.applyFullscreen(next)
		})
	})
	w.mu.Unlock()
	if !ok {
		return errDestroyed
	}
	return nil
}

func (w *Window) Fullscreen() *tao.Fullscreen {
	if !w.onThread() || w.dead.Load() {
		return nil
	}
	w.mu.RLock()
	mode := w.fullscreen
	w.mu.RUnlock()
	// Retired monitor references are only released on this thread.
	return cloneMode(mode)
}

func (w *Window) applyFullscreen(f *tao.Fullscreen) {
	g := w.g
	if f == nil {
		g.GtkWindowUnfullscreen(w.handle())
		return
	}
	if f.IsExclusive() {
		return
	}
	if f.Monitor == nil {
		g.GtkWindowFullscreen(w.handle())
		return
	}
	target, ok := f.Monitor.Inner().(*MonitorHandle)
	if !ok {
		return
	}
	n := g.monitors.GdkDisplayGetNMonitors(w.display)
	for i := int32(0); i < n; i++ {
		if m := g.monitors.GdkDisplayGetMonitor(w.display, i); m != 0 && m == target.Ptr() {
			screen := g.GdkDisplayGetDefaultScreen(w.display)
			g.GtkWindowFullscreenOnMonitor(w.handle(), screen, i)
		}
	}
}

func (w *Window) icon(i tao.PlatformIcon) {
	if icon, ok := i.(PlatformIcon); ok {
		if p := icon.ToPixbuf(); p != 0 {
			defer UnrefPixbuf(p)
			w.g.GtkWindowSetIcon(w.handle(), p)
		}
	}
}

func (w *Window) SetWindowIcon(i *tao.Icon) {
	if i != nil {
		data := i.Inner()
		w.request(func() { w.icon(data) })
	}
}

func (w *Window) RequestUserAttention(t *tao.UserAttentionType) {
	w.request(func() { w.g.GtkWindowSetUrgencyHint(w.handle(), flag(t != nil)) })
}

func (w *Window) SetSkipTaskbar(skip bool) tao.ExternalError {
	w.request(func() {
		w.g.GtkWindowSetSkipTaskbarHint(w.handle(), flag(skip))
		w.g.GtkWindowSetSkipPagerHint(w.handle(), flag(skip))
	})
	return nil
}

func (w *Window) SetVisibleOnAllWorkspaces(b bool) {
	w.request(func() {
		if b {
			w.g.GtkWindowStick(w.handle())
		} else {
			w.g.GtkWindowUnstick(w.handle())
		}
	})
}

func (w *Window) SetBackgroundColor(c *tao.RGBA) {
	c = copyValue(c)
	w.request(func() {
		w.background = c
		g := w.g
		style := g.GtkWidgetGetStyleContext(w.handle())
		g.GtkStyleContextRemoveProvider(style, w.css)
		if c != nil {
			css := fmt.Sprintf("window { background-color: rgba(%d,%d,%d,%g); }", c.R, c.G, c.B, float64(c.A)/255)
			w.handle()
			g.GtkCssProviderLoadFromData(w.css, css, len(css), 0)
			w.handle()
			g.GtkStyleContextAddProvider(style, w.css, 600)
		}
	})
}

func (w *Window) Theme() tao.Theme {
	w.mu.RLock()
	p := w.preferred
	w.mu.RUnlock()
	if t := w.resolveTheme(p); t != nil {
		return *t
	}
	return tao.ThemeLight
}

func (w *Window) SetTheme(t *tao.Theme) {
	w.mu.Lock()
	w.preferred = copyValue(t)
	w.mu.Unlock()
	w.EventLoopWindowTarget.SetTheme(t)
}

func (w *Window) SetProgressBar(p tao.ProgressBarState) { w.EventLoopWindowTarget.SetProgressBar(p) }
func (w *Window) SetBadgeCount(n *int64, s *string)     { w.EventLoopWindowTarget.SetBadgeCount(n, s) }
func (w *Window) IsWayland() bool                       { return w.wayland }
func (w *Window) CursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	return w.EventLoopWindowTarget.CursorPosition()
}

func (w *Window) SetCursorIcon(c tao.CursorIcon) { w.request(func() { w.setCursor(cursorName(c)) }) }
func (w *Window) SetCursorVisible(b bool) {
	if b {
		w.SetCursorIcon(tao.CursorIconDefault)
	} else {
		w.request(func() { w.setCursor("") })
	}
}

func (w *Window) setCursor(name string) {
	g := w.g
	h := g.GtkWidgetGetWindow(w.handle())
	if h == 0 {
		return
	}
	var c uintptr
	if name == "" {
		c = g.GdkCursorNewForDisplay(w.display, -2)
	} else {
		c = g.GdkCursorNewFromName(w.display, name)
	}
	if c != 0 {
		defer g.GObjectUnref(c)
	}
	w.handle()
	g.GdkWindowSetCursor(h, c)
}

func (w *Window) pointer() uintptr {
	if s := w.g.NativeGdkDisplayGetDefaultSeat(w.display); s != 0 {
		return w.g.NativeGdkSeatGetPointer(s)
	}
	return 0
}

func (w *Window) SetCursorPosition(p dpi.Position) tao.ExternalError {
	origin, _ := w.InnerPosition()
	v, _ := p.ToLogicalI32(w.ScaleFactor())
	w.request(func() {
		if d := w.pointer(); d != 0 {
			if s := w.g.GtkWindowGetScreen(w.handle()); s != 0 {
				w.g.GdkDeviceWarp(d, s, v.X+origin.X, v.Y+origin.Y)
			}
		}
	})
	return nil
}

func (w *Window) SetIgnoreCursorEvents(b bool) tao.ExternalError {
	w.request(func() {
		g := w.g
		if !b {
			g.GtkWidgetInputShapeCombineRegion(w.handle(), 0)
			return
		}
		// Hidden windows may not have a GdkWindow. Avoid the upstream unwrap.
		if h := g.GtkWidgetGetWindow(w.handle()); h != 0 {
			r := g.CairoRegionCreateRectangle(&GdkRectangle{Width: 1, Height: 1})
			defer g.CairoRegionDestroy(r)
			g.GdkWindowInputShapeCombineRegion(h, r, 0, 0)
		}
	})
	return nil
}

func (w *Window) drag(edge *tao.ResizeDirection) {
	w.request(func() {
		if d := w.pointer(); d != 0 {
			var x, y int32
			w.g.GdkDeviceGetPosition(d, 0, &x, &y)
			if edge == nil {
				w.g.GtkWindowBeginMoveDrag(w.handle(), 1, x, y, 0)
			} else {
				w.g.GtkWindowBeginResizeDrag(w.handle(), gtkEdge(*edge), 1, x, y, 0)
			}
		}
	})
}

func (w *Window) DragWindow() tao.ExternalError                            { w.drag(nil); return nil }
func (w *Window) DragResizeWindow(d tao.ResizeDirection) tao.ExternalError { w.drag(&d); return nil }
func wrapMonitor(m tao.PlatformMonitorHandle, ok bool) (tao.MonitorHandle, bool) {
	if !ok {
		return tao.MonitorHandle{}, false
	}
	return tao.NewMonitorHandle(m), true
}

func (w *Window) PrimaryMonitor() (tao.MonitorHandle, bool) {
	return w.EventLoopWindowTarget.PrimaryMonitor()
}

func (w *Window) AvailableMonitors() []tao.PlatformMonitorHandle {
	return w.EventLoopWindowTarget.AvailableMonitors()
}

func (w *Window) MonitorFromPoint(x, y float64) (tao.MonitorHandle, bool) {
	return wrapMonitor(w.EventLoopWindowTarget.MonitorFromPoint(x, y))
}

func (w *Window) CurrentMonitor() (tao.MonitorHandle, bool) {
	if h := w.GTKWindow(); h != 0 {
		if gw := w.g.GtkWidgetGetWindow(h); gw != 0 {
			if m := w.g.GdkDisplayGetMonitorAtWindow(w.display, gw); m != 0 {
				return wrapMonitor(retainMonitor(w.g.monitors, m), true)
			}
		}
	}
	return w.PrimaryMonitor()
}

// WindowHandle borrows an XID or a wl_surface. Do not cache across unrealize.
type WindowHandle struct {
	Wayland bool
	Value   uintptr
}

func (w *Window) RawWindowHandle04() WindowHandle { return w.RawWindowHandle05() }
func (w *Window) RawWindowHandle05() WindowHandle {
	h, _ := w.RawWindowHandle06()
	return h
}

func (w *Window) RawWindowHandle06() (WindowHandle, error) {
	h := WindowHandle{Wayland: w.wayland}
	if p := w.GTKWindow(); p != 0 {
		if gw := w.g.GtkWidgetGetWindow(p); gw != 0 {
			if h.Wayland {
				// A null surface cannot meet NonNull's contract.
				if w.g.waylandSurface != nil {
					h.Value = w.g.waylandSurface(gw)
					if h.Value != 0 {
						return h, nil
					}
				}
			} else if w.g.xid != nil {
				h.Value = w.g.xid(gw)
				return h, nil
			}
		}
	}
	return h, errors.New("window unavailable")
}

func (w *Window) RawDisplayHandle05() DisplayHandle {
	return w.EventLoopWindowTarget.RawDisplayHandle05()
}

func (w *Window) RawDisplayHandle06() (DisplayHandle, error) {
	return w.EventLoopWindowTarget.RawDisplayHandle06()
}
