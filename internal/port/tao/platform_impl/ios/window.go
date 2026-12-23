// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/ios/window.rs.
package ios

// Rust raw-window-handle traits are replaced by the three borrowed UIKit
// getters. Desktop-only operations retain the iOS no-op behavior.
import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"

	"github.com/choism4/gouri/internal/port/dpi"
	t "github.com/choism4/gouri/internal/port/tao"
	p "github.com/choism4/gouri/internal/port/tao/platform"
)

type WindowID ID

func DummyWindowID() WindowID { return 0 }

func (id WindowID) String() string                   { return fmt.Sprintf("%#x", uintptr(id)) }
func (id WindowID) Equal(o t.PlatformWindowId) bool  { return id == o }
func (id WindowID) Compare(o t.PlatformWindowId) int { return cmp.Compare(id, o.(WindowID)) }
func (id DeviceID) String() string                   { return fmt.Sprintf("%#x", id.UIScreen) }
func (id DeviceID) Equal(o t.PlatformDeviceId) bool  { return id == o }
func (id DeviceID) Compare(o t.PlatformDeviceId) int {
	return cmp.Compare(id.UIScreen, o.(DeviceID).UIScreen)
}

func windowEvent(id ID, e t.WindowEvent) eventWrapper {
	return wrap(t.EventWindow{WindowId: t.NewWindowId(WindowID(id)), Event: e})
}

type Window struct {
	loop                 *EventLoop
	id, controller, view ID
	gpu                  bool
}

func (l *EventLoop) NewWindow(target t.PlatformEventLoopWindowTarget, a t.WindowAttributes, attrs t.PlatformSpecificWindowBuilderAttributes) (t.PlatformWindow, error) {
	l.main()
	if l.closed || target != l {
		return nil, errors.New("wrong iOS event loop")
	}
	switch l.state.phase {
	case notLaunched, processingEvents, inUserCallback, processingRedraws:
	default:
		return nil, errors.New("cannot create window in this state")
	}
	if a.AlwaysOnTop {
		slog.Warn("tao: WindowAttributes::always_on_top is unsupported on iOS")
	}
	b, _ := attrs.(p.WindowBuilderIOS)
	u := l.ui
	screen, mode := fullscreenIDs(a.Fullscreen)
	if screen == 0 {
		screen = u.MainScreen()
	}
	frame := u.Bounds(screen)
	if a.InnerSize != nil {
		size, err := a.InnerSize.ToLogicalF64(u.ScreenScale(screen))
		if err != nil {
			return nil, err
		}
		frame.Size = CGSize{size.Width, size.Height}
	}
	v, c, gpu, err := l.createView(frame, b)
	if err != nil {
		return nil, err
	}
	id := u.NewWindow(frame)
	if id == 0 {
		u.Release(v)
		u.Release(c)
		return nil, errors.New("Failed to initialize UIWindow instance")
	}
	w := &Window{l, id, c, v, gpu}
	l.windows[id] = w
	l.attach(w, b.RequestingSceneIdentifier)
	if w.live() {
		u.SetRoot(id, c)
	}
	if w.live() && a.Fullscreen != nil {
		if mode != 0 {
			u.SetMode(screen, mode)
		} else if a.Fullscreen.Monitor == nil {
			screen = u.Screen(id)
		}
		if w.live() {
			u.SetScreen(id, screen)
		}
	}
	if w.live() {
		if l.state.phase == notLaunched {
			u.Retain(id)
			l.state.key = append(l.state.key, w)
		} else {
			u.MakeKey(id)
		}
	}
	if w.live() {
		if scale := w.ScaleFactor(); scale != 1 {
			if err := w.scaleChanged(scale); err != nil {
				w.Close()
				return nil, err
			}
		}
	}
	if !w.live() {
		return nil, errors.New("window closed during creation")
	}
	return w, nil
}

func (w *Window) live() bool {
	w.loop.main()
	return w.loop.windows[w.id] == w && !w.loop.closed && w.loop.state.phase != terminated
}

func (w *Window) check() {
	if !w.live() {
		panic("closed iOS window")
	}
}

func (w *Window) Close() {
	l := w.loop
	l.main()
	if l.windows[w.id] != w {
		return
	}
	delete(l.windows, w.id)
	delete(l.state.gpu, w)
	u := l.ui
	// window() returns a temporary Retained<UIWindow> in Inner::drop.
	u.Retain(w.id)
	defer u.Release(w.id)
	if scene := u.Scene(w.id); scene != 0 && len(u.Windows(scene)) == 1 {
		u.DestroySession(scene)
	}
	u.Release(w.view)
	u.Release(w.controller)
	u.Release(w.id)
	if l.state.phase != terminated {
		l.dispatch(false, windowEvent(w.id, t.WindowEventFocused{}))
	}
}

func (w *Window) Id() t.PlatformWindowId { return WindowID(w.id) }
func (w *Window) windowID() t.WindowId   { return t.NewWindowId(w.Id()) }
func (w *Window) UIWindow() ID           { w.check(); return w.id }
func (w *Window) UIView() ID             { w.check(); return w.view }
func (w *Window) UIViewController() ID   { w.check(); return w.controller }
func (w *Window) RequestRedraw() {
	if !w.live() {
		return
	}
	if w.gpu {
		w.loop.state.gpu[w] = true
	} else {
		w.loop.ui.Display(w.view)
	}
}

func (w *Window) SetVisible(v bool) { w.loop.ui.SetHidden(w.UIWindow(), !v) }
func (w *Window) IsVisible() bool   { return !w.loop.ui.Hidden(w.UIWindow()) }
func (w *Window) SetFocus() {
	u := w.loop.ui
	scene := u.Scene(w.UIWindow())
	if scene != 0 && u.MultipleScenes() {
		u.Activate(0, scene, w.loop.atLeast(17, 0))
	} else {
		u.MakeKey(w.id)
	}
}

func (w *Window) IsFocused() bool {
	s := w.loop.ui.Scene(w.UIWindow())
	return s != 0 && w.loop.ui.Active(s)
}

func (w *Window) SceneIdentifier() string {
	s := w.loop.ui.Scene(w.UIWindow())
	if s == 0 {
		return ""
	}
	return w.loop.ui.SceneID(s)
}

func (w *Window) ScaleFactor() float64 { return w.loop.ui.Scale(w.UIView()) }
func (w *Window) SetScaleFactor(f float64) {
	if !dpi.ValidateScaleFactor(f) {
		panic("invalid hidpi factor")
	}
	w.loop.ui.SetScale(w.UIView(), f)
}

func (w *Window) SetValidOrientations(o p.ValidOrientations) {
	w.loop.ui.SetProperty(w.UIViewController(), Orientations, uint(FromValidOrientationsIdiom(o, w.loop.Idiom())))
}

func (w *Window) SetPrefersHomeIndicatorHidden(b bool) {
	w.loop.ui.SetProperty(w.UIViewController(), HomeIndicator, flag(b))
}

func (w *Window) SetPrefersStatusBarHidden(b bool) {
	w.loop.ui.SetProperty(w.UIViewController(), StatusBar, flag(b))
}

func (w *Window) SetPreferredScreenEdgesDeferringSystemGestures(e p.ScreenEdge) {
	w.loop.ui.SetProperty(w.UIViewController(), GestureEdges, uint(FromScreenEdge(e)))
}

func (w *Window) convert(r CGRect, from bool) CGRect {
	u := w.loop.ui
	if screen := u.Screen(w.UIWindow()); screen != 0 {
		return u.Convert(w.id, screen, r, from)
	}
	return r
}

func (w *Window) screenFrame() CGRect { return w.convert(w.loop.ui.Bounds(w.UIWindow()), false) }
func (w *Window) safeArea() CGRect {
	r := w.loop.ui.Bounds(w.UIWindow())
	if w.loop.atLeast(11, 0) {
		i := w.loop.ui.Insets(w.id)
		r.Origin.X += i.Left
		r.Origin.Y += i.Top
		r.Size.Width -= i.Left + i.Right
		r.Size.Height -= i.Top + i.Bottom
		return w.convert(r, false)
	}
	r = w.convert(r, false)
	if h := w.loop.ui.StatusFrame().Size.Height; r.Origin.Y <= h {
		r.Size.Height -= h - r.Origin.Y
		r.Origin.Y = h
	}
	return r
}

func (w *Window) position(r CGRect) (dpi.PhysicalPosition, error) {
	f := w.ScaleFactor()
	return dpi.PhysicalPosition{X: dpi.PixelI32(r.Origin.X * f), Y: dpi.PixelI32(r.Origin.Y * f)}, nil
}

func (w *Window) InnerPosition() (dpi.PhysicalPosition, error) { return w.position(w.safeArea()) }
func (w *Window) OuterPosition() (dpi.PhysicalPosition, error) { return w.position(w.screenFrame()) }
func (w *Window) InnerSize() dpi.PhysicalSize {
	f := w.ScaleFactor()
	return physical(w.safeArea().Size, f)
}

func (w *Window) OuterSize() dpi.PhysicalSize {
	f := w.ScaleFactor()
	return physical(w.screenFrame().Size, f)
}

func (w *Window) SetOuterPosition(pos dpi.Position) {
	xy, err := pos.ToLogicalF64(w.ScaleFactor())
	if err != nil {
		return
	}
	frame := w.screenFrame()
	frame.Origin = CGPoint{xy.X, xy.Y}
	w.loop.ui.SetBounds(w.id, w.convert(frame, true))
}

func fullscreenIDs(f *t.Fullscreen) (ID, ID) {
	if f == nil {
		return 0, 0
	}
	if f.Exclusive != nil {
		m := f.Exclusive.Inner().(*VideoMode)
		return m.screen.UIScreen(), m.nativeID()
	}
	if f.Monitor != nil {
		return f.Monitor.Inner().(*Monitor).UIScreen(), 0
	}
	return 0, 0
}

func (w *Window) SetFullscreen(f *t.Fullscreen) error {
	w.check()
	if f == nil {
		slog.Warn("tao: Window::set_fullscreen(None) ignored on iOS")
		return nil
	}
	screen, mode := fullscreenIDs(f)
	u := w.loop.ui
	if mode != 0 {
		u.SetMode(screen, mode)
	}
	current := u.Screen(w.UIWindow())
	if screen == 0 {
		screen = current
	}
	if current != screen {
		u.SetScreen(w.id, screen)
	}
	if w.live() {
		u.SetFrame(w.id, u.Bounds(screen))
	}
	if w.live() {
		u.DisableOverscan(screen)
	}
	return nil
}

func (w *Window) Fullscreen() *t.Fullscreen {
	// Shared Window.Close queries this even after LoopDestroyed.
	if !w.live() {
		return nil
	}
	u := w.loop.ui
	if w.screenFrame() != u.Bounds(u.Screen(w.UIWindow())) {
		return nil
	}
	m, _ := w.CurrentMonitor()
	return &t.Fullscreen{Monitor: &m}
}

func (w *Window) CurrentMonitor() (t.MonitorHandle, bool) {
	return t.NewMonitorHandle(w.loop.monitor(w.loop.ui.Screen(w.UIWindow()))), true
}

func (w *Window) PrimaryMonitor() (t.MonitorHandle, bool)      { return w.loop.PrimaryMonitor() }
func (w *Window) AvailableMonitors() []t.PlatformMonitorHandle { return w.loop.AvailableMonitors() }
func (w *Window) MonitorFromPoint(x, y float64) (t.MonitorHandle, bool) {
	w.check()
	slog.Warn("tao: Window::monitor_from_point is ignored on iOS")
	return t.MonitorHandle{}, false
}

func (w *Window) Theme() t.Theme { w.check(); return t.ThemeLight }
func (w *Window) Title() string  { w.check(); return "" }
func (w *Window) CursorPosition() (dpi.PhysicalPositionF64, t.ExternalError) {
	w.check()
	return w.loop.CursorPosition()
}

func (w *Window) SetInnerSize(size dpi.Size) {
	w.check()
	slog.Warn("tao: not clear what `Window::set_inner_size` means on iOS")
}

func (w *Window) SetMinInnerSize(minSize dpi.Size) {
	w.check()
	slog.Warn("tao: `Window::set_min_inner_size` is ignored on iOS")
}

func (w *Window) SetMaxInnerSize(maxSize dpi.Size) {
	w.check()
	slog.Warn("tao: `Window::set_max_inner_size` is ignored on iOS")
}

func (w *Window) SetInnerSizeConstraints(constraints t.WindowSizeConstraints) {
	w.check()
	slog.Warn("tao: `Window::set_inner_size_constraints` is ignored on iOS")
}

func (w *Window) SetTitle(title string) {
	w.check()
	slog.Debug("tao: `Window::set_title` is ignored on iOS")
}

func (w *Window) SetFocusable(focusable bool) {
	w.check()
	slog.Warn("tao: set_focusable not yet implemented on iOS")
}

func (w *Window) IsAlwaysOnTop() bool {
	w.check()
	slog.Warn("tao: `Window::is_always_on_top` is ignored on iOS")
	return false
}

func (w *Window) SetResizable(resizable bool) {
	w.check()
	slog.Warn("tao: `Window::set_resizable` is ignored on iOS")
}

func (w *Window) SetMinimizable(minimizable bool) {
	w.check()
	slog.Warn("tao: `Window::set_minimizable` is ignored on iOS")
}

func (w *Window) SetMaximizable(maximizable bool) {
	w.check()
	slog.Warn("tao: `Window::set_maximizable` is ignored on iOS")
}

func (w *Window) SetClosable(closable bool) {
	w.check()
	slog.Warn("tao: `Window::set_closable` is ignored on iOS")
}

func (w *Window) SetMinimized(minimized bool) {
	w.check()
	slog.Warn("tao: `Window::set_minimized` is ignored on iOS")
}

func (w *Window) SetMaximized(maximized bool) {
	w.check()
	slog.Warn("tao: `Window::set_maximized` is ignored on iOS")
}

func (w *Window) IsMaximized() bool {
	w.check()
	slog.Warn("tao: `Window::is_maximized` is ignored on iOS")
	return false
}

func (w *Window) IsMinimized() bool {
	w.check()
	slog.Warn("tao: `Window::is_minimized` is ignored on iOS")
	return false
}

func (w *Window) IsResizable() bool {
	w.check()
	slog.Warn("tao: `Window::is_resizable` is ignored on iOS")
	return false
}

func (w *Window) IsMinimizable() bool {
	w.check()
	slog.Warn("tao: `Window::is_minimizable` is ignored on iOS")
	return false
}

func (w *Window) IsMaximizable() bool {
	w.check()
	slog.Warn("tao: `Window::is_maximizable` is ignored on iOS")
	return false
}

func (w *Window) IsClosable() bool {
	w.check()
	slog.Warn("tao: `Window::is_closable` is ignored on iOS")
	return false
}

func (w *Window) IsDecorated() bool {
	w.check()
	slog.Warn("tao: `Window::is_decorated` is ignored on iOS")
	return false
}

func (w *Window) SetDecorations(decorations bool) {
	w.check()
	slog.Warn("tao: `Window::set_decorations` is ignored on iOS")
}

func (w *Window) SetAlwaysOnBottom(alwaysOnBottom bool) {
	w.check()
	slog.Warn("tao: `Window::set_always_on_bottom` is ignored on iOS")
}

func (w *Window) SetAlwaysOnTop(alwaysOnTop bool) {
	w.check()
	slog.Warn("tao: `Window::set_always_on_top` is ignored on iOS")
}

func (w *Window) SetWindowIcon(windowIcon *t.Icon) {
	w.check()
	slog.Warn("tao: `Window::set_window_icon` is ignored on iOS")
}

func (w *Window) SetImePosition(position dpi.Position) {
	w.check()
	slog.Warn("tao: `Window::set_ime_position` is ignored on iOS")
}

func (w *Window) SetProgressBar(progress t.ProgressBarState) { w.check() }
func (w *Window) RequestUserAttention(requestType *t.UserAttentionType) {
	w.check()
	slog.Warn("tao: `Window::request_user_attention` is ignored on iOS")
}

func (w *Window) SetTheme(theme *t.Theme)                { w.check() }
func (w *Window) SetContentProtection(enabled bool)      { w.check() }
func (w *Window) SetVisibleOnAllWorkspaces(visible bool) { w.check() }
func (w *Window) SetBackgroundColor(color *t.RGBA)       { w.check() }
func (w *Window) SetCursorIcon(cursor t.CursorIcon) {
	w.check()
	slog.Debug("tao: `Window::set_cursor_icon` ignored on iOS")
}

func (w *Window) SetCursorPosition(position dpi.Position) t.ExternalError {
	w.check()
	return t.ExternalErrorNotSupported{Err: t.NewNotSupportedError()}
}

func (w *Window) SetCursorGrab(grab bool) t.ExternalError {
	w.check()
	return t.ExternalErrorNotSupported{Err: t.NewNotSupportedError()}
}

func (w *Window) SetCursorVisible(visible bool) {
	w.check()
	slog.Debug("tao: `Window::set_cursor_visible` is ignored on iOS")
}

func (w *Window) DragWindow() t.ExternalError {
	w.check()
	return t.ExternalErrorNotSupported{Err: t.NewNotSupportedError()}
}

func (w *Window) DragResizeWindow(direction t.ResizeDirection) t.ExternalError {
	w.check()
	return t.ExternalErrorNotSupported{Err: t.NewNotSupportedError()}
}

func (w *Window) SetIgnoreCursorEvents(ignore bool) t.ExternalError {
	w.check()
	return t.ExternalErrorNotSupported{Err: t.NewNotSupportedError()}
}
