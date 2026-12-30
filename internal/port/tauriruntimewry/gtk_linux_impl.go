// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/lib.rs, window/linux.rs and monitor/linux.rs.
// GTK objects are used on the loop thread. RawWindow lends its widgets for the
// callback. WindowDispatch instead gives the caller a GTKReference to release.
package tauriruntimewry

import (
	"errors"
	"os"
	"sync"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/linux"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/internal/port/wry/webkitgtk"
)

type systemLinux struct {
	UnsupportedSystem
	thread     func() uint64
	load       func() (*gtkRuntime, error)
	loadWebKit func() error
	webKitErr  error
	gtk        *gtkRuntime
	backend    wry.WebViewBackend
	factory    wry.WebContextFactory
	mu         sync.Mutex
	loop       *gtkLoop
	starting   bool
}

// gtkLoop owns one display handle. X11 opens a separate connection. The
// handle returned to callers borrows it until the runtime ends, so even a
// caller on another thread need not query GTK.
type gtkLoop struct {
	*linux.EventLoop
	system     *systemLinux
	display    linux.DisplayHandle
	displayErr error
}

func (l *gtkLoop) Close() {
	s := l.system
	s.mu.Lock()
	if s.loop != l {
		s.mu.Unlock()
		return
	}
	s.loop = nil
	s.mu.Unlock()
	l.display.Close()
	l.EventLoop.Close()
}

func (s *systemLinux) OS() OS { return OSLinux }

func (s *systemLinux) CurrentThread() uint64 { return s.thread() }

func gtkBuilder(o EventLoopOptions) tao.EventLoopBuilder {
	b := tao.NewEventLoopBuilderWithUserEvent()
	platform.WithAnyThread(&b, o.AnyThread)
	if o.AppID != nil {
		platform.WithAppID(&b, *o.AppID)
	}
	return b
}

func (s *systemLinux) NewEventLoop(o EventLoopOptions) (tao.EventLoop, error) {
	s.mu.Lock()
	busy := s.loop != nil || s.starting
	if !busy {
		s.starting = true
	}
	s.mu.Unlock()
	if busy {
		return tao.EventLoop{}, errors.New("GTK runtime already active")
	}
	defer func() { s.mu.Lock(); s.starting = false; s.mu.Unlock() }()
	g, err := s.load()
	if err != nil {
		return tao.EventLoop{}, err
	}
	b := gtkBuilder(o)
	loop, err := b.Build(linux.Backend{})
	if err != nil {
		return tao.EventLoop{}, err
	}
	// tao has now initialized GTK and acquired the default main context.
	var webKitErr error
	if s.loadWebKit != nil {
		webKitErr = s.loadWebKit()
	}
	l := &gtkLoop{EventLoop: loop.Platform().(*linux.EventLoop), system: s}
	l.display, l.displayErr = l.WindowTarget().(*linux.EventLoopWindowTarget).RawDisplayHandle06()
	s.mu.Lock()
	s.webKitErr = webKitErr
	s.gtk = g
	s.loop = l
	s.mu.Unlock()
	return tao.NewEventLoopFromPlatform(l), nil
}

func (s *systemLinux) RunReturn(loop tao.EventLoop, h tao.EventHandler) (int32, error) {
	return loop.Platform().(*gtkLoop).RunReturn(h), nil
}

func (s *systemLinux) Exit(c int32) { os.Exit(int(c)) }

func (s *systemLinux) Icons() tao.IconBackend { return s }

func (s *systemLinux) IconFromRGBA(b []byte, w, h uint32) (tao.PlatformIcon, tao.BadIcon) {
	i, e := linux.FromRGBA(b, w, h)
	if e != nil {
		return nil, e
	}
	return i, nil
}

func (s *systemLinux) Windows() tao.PlatformWindowBackend { return linux.Backend{} }

type unavailableGTK struct {
	err error
}

var (
	_ wry.WebViewBackend    = unavailableGTK{}
	_ wry.WebViewGTKBackend = unavailableGTK{}
)

func (u unavailableGTK) New(wry.HasWindowHandle, *wry.WebViewAttributes, *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return nil, u.err
}

func (u unavailableGTK) NewAsChild(wry.HasWindowHandle, *wry.WebViewAttributes, *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return nil, u.err
}

func (u unavailableGTK) NewGTK(any, *wry.WebViewAttributes, *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return nil, u.err
}

func (u unavailableGTK) WebViewVersion() (string, error) { return "", u.err }

func (s *systemLinux) Webviews() wry.WebViewBackend {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.webKitErr != nil {
		return unavailableGTK{err: s.webKitErr}
	}
	return s.backend
}

func (s *systemLinux) WebContexts() wry.WebContextFactory { return s.factory }

func (s *systemLinux) BuilderAttributes(a PlatformAttributes) tao.PlatformSpecificWindowBuilderAttributes {
	p := linux.DefaultWindowBuilderAttributes()
	p.SkipTaskbar = a.SkipTaskbar
	p.CursorMoved = a.CursorMovedEvent
	if a.TransientFor != nil {
		p.RawParent, _ = a.TransientFor.(*linux.TransientParent)
		if p.RawParent == nil {
			// An invalid parent must fail the build, never silently detach.
			p.RawParent = &linux.TransientParent{}
		}
	}
	return p
}

func (s *systemLinux) retainParent(parent any) any {
	var ptr uintptr
	switch p := parent.(type) {
	case uintptr:
		ptr = p
	case *GTKReference:
		ptr = p.Get()
	}
	s.mu.Lock()
	l := s.loop
	s.mu.Unlock()
	if l != nil && ptr != 0 {
		if p, err := l.WindowTarget().(*linux.EventLoopWindowTarget).RetainTransientParent(ptr); err == nil {
			return p
		}
	}
	return &linux.TransientParent{}
}

func taoGTKWindow(w *tao.Window) *linux.Window { return w.Inner().(*linux.Window) }

func (s *systemLinux) WindowHandle(w *tao.Window) (any, error) {
	return taoGTKWindow(w).RawWindowHandle06()
}

func (s *systemLinux) DisplayHandle(t tao.EventLoopWindowTarget) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loop == nil || s.loop.WindowTarget() != t.Platform() {
		return nil, errors.New("GTK display unavailable")
	}
	d := s.loop.display
	return linux.DisplayHandle{Wayland: d.Wayland, Display: d.Display, Screen: d.Screen}, s.loop.displayErr
}

func (s *systemLinux) GTKWindow(w *tao.Window) any { return taoGTKWindow(w).GTKWindow() }

func (s *systemLinux) DefaultVBox(w *tao.Window) any {
	if box := taoGTKWindow(w).DefaultVBox(); box != 0 {
		return box
	}
	return nil
}

func (s *systemLinux) RawWindow(w *tao.Window) tauriruntime.RawWindow {
	return tauriruntime.RawWindow{GTKWindow: s.GTKWindow(w), DefaultVBox: s.DefaultVBox(w)}
}

// GTKReference owns a widget on GTK's thread. Plain copies share its lifetime.
type GTKReference struct{ state *gtkOwner }
type gtkOwner struct {
	ptr   uintptr
	unref func(uintptr)
}

func (r *GTKReference) Get() uintptr {
	if r == nil || r.state == nil {
		return 0
	}
	return r.state.ptr
}

func (r *GTKReference) Release() {
	if p := r.Get(); p != 0 {
		r.state.ptr = 0
		r.state.unref(p)
	}
}

func (s *systemLinux) ownWidget(obj any) any {
	p, _ := obj.(uintptr)
	if p == 0 {
		return nil
	}
	return &GTKReference{&gtkOwner{s.gtk.ref(p), s.gtk.unref}}
}

func (s *systemLinux) cloneParent(parent any) any {
	if p, ok := parent.(*linux.TransientParent); ok {
		if q, err := p.Clone(); err == nil {
			return q
		}
	}
	return &linux.TransientParent{}
}

func (s *systemLinux) releaseParent(parent any) {
	if p, ok := parent.(*linux.TransientParent); ok {
		p.Close()
	}
}

func (s *systemLinux) WorkArea(m tao.MonitorHandle, layout MonitorLayout) PhysicalRect {
	if layout == tauriruntime.FullMonitor {
		return PhysicalRect{Size: m.Size(), Position: m.Position()}
	}
	var r GdkWorkarea
	s.gtk.workarea(m.Inner().(*linux.MonitorHandle).Ptr(), &r)
	return gtkWorkArea(layout, r, m.ScaleFactor())
}

type gtkPlacement struct {
	layout MonitorLayout
	s      *systemLinux
	w      *tao.Window
}

func (p gtkPlacement) CurrentMonitor() (PhysicalRect, bool) {
	m, ok := p.w.CurrentMonitor()
	if !ok {
		return PhysicalRect{}, false
	}
	defer closeGTKMonitors(m)
	return p.s.WorkArea(m, p.layout), true
}

func (p gtkPlacement) OuterSize() dpi.PhysicalSize { return p.w.OuterSize() }

func (p gtkPlacement) SetOuterPosition(pos dpi.PhysicalPosition) { p.w.SetOuterPosition(pos) }

func (p gtkPlacement) SetSensitive(h uintptr, b bool) {
	var flag int32
	if b {
		flag = 1
	}
	if h != 0 {
		p.s.gtk.setSensitive(h, flag)
	}
}

func (p gtkPlacement) IsSensitive(h uintptr) bool { return h != 0 && p.s.gtk.isSensitive(h) != 0 }

func (s *systemLinux) SetEnabled(w *tao.Window, b bool) {
	WindowSetEnabledLinux(gtkPlacement{s: s, w: w}, taoGTKWindow(w).GTKWindow(), b)
}

func (s *systemLinux) IsEnabled(w *tao.Window) bool {
	return WindowIsEnabledLinux(gtkPlacement{s: s, w: w}, taoGTKWindow(w).GTKWindow())
}

func (s *systemLinux) Center(w *tao.Window, layout MonitorLayout) {
	WindowCenterLinux(gtkPlacement{s: s, w: w, layout: layout})
}

func (s *systemLinux) SetBadgeCount(w *tao.Window, count *int64, name *string) {
	taoGTKWindow(w).SetBadgeCount(count, name)
}

func (s *systemLinux) SetSkipTaskbar(w *tao.Window, b bool) error {
	return taoGTKWindow(w).SetSkipTaskbar(b)
}

type ownedWebkit interface {
	Get() uintptr
	Release()
}

func (s *systemLinux) Webview(_ *tao.Window, w *wry.WebView) (any, func()) {
	obj := w.RawWebView().(ownedWebkit)
	return obj.Get(), obj.Release
}

func (s *systemLinux) NewWindowWebview(w *wry.WebView) (any, error) {
	return w.RawWebView(), nil
}

func (s *systemLinux) Reparent(w *wry.WebView, window *tao.Window) error {
	box := s.DefaultVBox(window)
	if box == nil {
		return wry.MessageSenderError{}
	}
	return w.ReparentWidget(box)
}

func (s *systemLinux) ResizeHandler() ResizeHandler { return s.gtk }

func (*systemLinux) committedGTK(ext *http.Extensions) (string, func() bool) {
	page, _ := http.GetExtension[webkitgtk.CommittedPage](ext)
	return page.URL, page.IsCurrent
}

type gtkWebviewLayout struct {
	overlay, fixed  func() uintptr
	addOverlay      func(uintptr, uintptr)
	hasWindow       func(uintptr, int32)
	pack            func(uintptr, uintptr, int32, int32, uint32)
	show            func(uintptr)
	preferredHeight func(uintptr, *int32, *int32)
	width, height   func(uintptr) int32
	childPosition   func(uintptr, string, func(uintptr, uintptr, *GdkWorkarea) int32) uintptr
}

// Upstream subclasses GtkFixed to report a zero preferred size and to
// update the views just before allocating them. A GtkOverlay supplies
// both hooks without a custom GType. Its overlay children do not set its
// minimum size. get-child-position runs before the fixed child is laid
// out. The fixed child's own window clips oversized views and their input.
func (s *systemLinux) addWebviewContainer(window *tao.Window, resize func(dpi.LogicalSizeF32)) *gtkWebviewRoom {
	box, ok := s.DefaultVBox(window).(uintptr)
	if !ok {
		return nil
	}
	g := s.gtk
	l := &g.layout
	overlay, fixed := l.overlay(), l.fixed()
	l.hasWindow(fixed, 1)
	l.addOverlay(overlay, fixed)
	l.pack(box, overlay, 1, 1, 0)
	g.ref(fixed)
	g.ref(box)
	r := &gtkWebviewRoom{
		widget: webkitgtk.FixedContainer(fixed),
		otherHeight: func() int32 {
			var minHeight int32
			l.preferredHeight(box, &minHeight, nil)
			return minHeight
		},
		release: func() {
			g.unref(fixed)
			g.unref(box)
		},
	}
	l.childPosition(overlay, "get-child-position", func(overlay, child uintptr, p *GdkWorkarea) int32 {
		if child != fixed || p == nil {
			return 0
		}
		width, height := l.width(overlay), l.height(overlay)
		*p = GdkWorkarea{Width: width, Height: height}
		if width > 1 && height > 1 {
			r.size = dpi.LogicalSizeF32{Width: float32(width), Height: float32(height)}
			resize(r.size)
		}
		return 1
	})
	l.show(fixed)
	l.show(overlay)
	return r
}

// LendOpener lets a popup builder clone the initiating WebKitWebView on
// this callback's thread. The original remains owned by WebKitGTK.
func (*systemLinux) LendOpener(opener wry.NewWindowOpener, lending *Lending) tauriruntime.NewWindowOpener {
	if view, ok := opener.WebView.(webkitgtk.Owned); ok {
		opener.WebView = lentRelatedView{view, lending}
	}
	return opener
}

type lentRelatedView struct {
	view    webkitgtk.Owned
	lending *Lending
}

func (v lentRelatedView) CloneNativeRef() tauriruntime.NativeRef {
	return v.lending.Clone(func() (any, func()) {
		if v.view.Get() == 0 {
			return nil, nil
		}
		clone := v.view.Clone()
		return clone, clone.Release
	})
}
