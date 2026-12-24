// SPDX-License-Identifier: Apache-2.0 OR MIT

package runtimetest

import (
	"fmt"
	"slices"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/dpi"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

// State is what a window of the fake is, first from its builder. A physical pixel is a logical one.
type State struct {
	Title                                              string
	Theme                                              *tauriutils.Theme
	Icon                                               *rt.Icon
	Position                                           dpi.PhysicalPosition
	Size                                               dpi.PhysicalSize
	MinSize, MaxSize                                   dpi.Size
	Constraints                                        rt.WindowSizeConstraints
	Background                                         *tauriutils.Color
	Resizable, Maximizable, Minimizable, Closable      bool
	Fullscreen, Maximized, Minimized, Visible, Focused bool
	Focusable, Enabled, Decorated, AlwaysOnTop         bool
}

// WindowState returns the state of a window, also after it was closed and until it is destroyed. It
// waits for the main thread.
func (r *FakeRuntime) WindowState(id rt.WindowID) (State, error) {
	return ask(r.c, func() (State, error) {
		if w := r.c.windows[id]; w != nil {
			return w.builder.state, nil
		}
		return State{}, rt.WindowNotFoundError{}
	}, func() {})
}

func physicalSize(size dpi.Size) dpi.PhysicalSize {
	physical, _ := size.ToPhysicalU32(1) // fails only for a scale factor that is none
	return physical
}

func physicalPosition(position dpi.Position) dpi.PhysicalPosition {
	physical, _ := position.ToPhysicalI32(1)
	return physical
}

// builder changes itself, as upstream may.
type builder struct {
	fake   *Fake
	state  State
	closed bool
}

func (b *builder) Clone() rt.WindowBuilder { return &builder{fake: b.fake, state: b.state} }

func (b *builder) Close() {
	if !b.closed {
		b.closed = true
		b.fake.Log("builder of " + b.state.Title + " released")
	}
}

func (b *builder) with(f func(s *State)) rt.WindowBuilder { f(&b.state); return b }

func (b *builder) Icon(icon rt.Icon) (rt.WindowBuilder, error) {
	if len(icon.RGBA) != int(icon.Width)*int(icon.Height)*4 {
		b.Close()
		return nil, rt.InvalidIconError{Err: errIcon{}}
	}
	return b.with(func(s *State) { s.Icon = &icon }), nil
}

type errIcon struct{}

func (errIcon) Error() string { return "the size of the pixels is not that of the icon" }

func (b *builder) HasIcon() bool               { return b.state.Icon != nil }
func (b *builder) GetTheme() *tauriutils.Theme { return clone(b.state.Theme) }

func (b *builder) Title(title string) rt.WindowBuilder {
	return b.with(func(s *State) { s.Title = title })
}
func (b *builder) Theme(theme *tauriutils.Theme) rt.WindowBuilder {
	return b.with(func(s *State) { s.Theme = clone(theme) })
}
func (b *builder) Position(x, y float64) rt.WindowBuilder {
	return b.with(func(s *State) { s.Position = physicalPosition(dpi.LogicalPosition{X: x, Y: y}) })
}
func (b *builder) InnerSize(width, height float64) rt.WindowBuilder {
	return b.with(func(s *State) { s.Size = physicalSize(dpi.LogicalSize{Width: width, Height: height}) })
}
func (b *builder) MinInnerSize(width, height float64) rt.WindowBuilder {
	return b.with(func(s *State) { s.MinSize = dpi.LogicalSize{Width: width, Height: height} })
}
func (b *builder) MaxInnerSize(width, height float64) rt.WindowBuilder {
	return b.with(func(s *State) { s.MaxSize = dpi.LogicalSize{Width: width, Height: height} })
}
func (b *builder) InnerSizeConstraints(constraints rt.WindowSizeConstraints) rt.WindowBuilder {
	return b.with(func(s *State) { s.Constraints = constraints })
}
func (b *builder) BackgroundColor(color tauriutils.Color) rt.WindowBuilder {
	return b.with(func(s *State) { s.Background = &color })
}
func (b *builder) Resizable(on bool) rt.WindowBuilder {
	return b.with(func(s *State) { s.Resizable = on })
}
func (b *builder) Maximizable(on bool) rt.WindowBuilder {
	return b.with(func(s *State) { s.Maximizable = on })
}
func (b *builder) Minimizable(on bool) rt.WindowBuilder {
	return b.with(func(s *State) { s.Minimizable = on })
}
func (b *builder) Closable(on bool) rt.WindowBuilder {
	return b.with(func(s *State) { s.Closable = on })
}
func (b *builder) Fullscreen(on bool) rt.WindowBuilder {
	return b.with(func(s *State) { s.Fullscreen = on })
}
func (b *builder) Focused(on bool) rt.WindowBuilder {
	return b.with(func(s *State) { s.Focused = on })
}
func (b *builder) Focusable(on bool) rt.WindowBuilder {
	return b.with(func(s *State) { s.Focusable = on })
}
func (b *builder) Maximized(on bool) rt.WindowBuilder {
	return b.with(func(s *State) { s.Maximized = on })
}
func (b *builder) Visible(on bool) rt.WindowBuilder {
	return b.with(func(s *State) { s.Visible = on })
}
func (b *builder) Decorations(on bool) rt.WindowBuilder {
	return b.with(func(s *State) { s.Decorated = on })
}
func (b *builder) AlwaysOnTop(on bool) rt.WindowBuilder {
	return b.with(func(s *State) { s.AlwaysOnTop = on })
}

// These leave nothing in the State.

func (b *builder) Center() rt.WindowBuilder                                { return b }
func (b *builder) PreventOverflow() rt.WindowBuilder                       { return b }
func (b *builder) PreventOverflowWithMargin(dpi.Size) rt.WindowBuilder     { return b }
func (b *builder) Transparent(bool) rt.WindowBuilder                       { return b }
func (b *builder) AlwaysOnBottom(bool) rt.WindowBuilder                    { return b }
func (b *builder) VisibleOnAllWorkspaces(bool) rt.WindowBuilder            { return b }
func (b *builder) ContentProtected(bool) rt.WindowBuilder                  { return b }
func (b *builder) SkipTaskbar(bool) rt.WindowBuilder                       { return b }
func (b *builder) Shadow(bool) rt.WindowBuilder                            { return b }
func (b *builder) Owner(uintptr) rt.WindowBuilder                          { return b }
func (b *builder) Parent(uintptr) rt.WindowBuilder                         { return b }
func (b *builder) TransientFor(any) rt.WindowBuilder                       { return b }
func (b *builder) DragAndDrop(bool) rt.WindowBuilder                       { return b }
func (b *builder) TitleBarStyle(tauriutils.TitleBarStyle) rt.WindowBuilder { return b }
func (b *builder) TrafficLightPosition(dpi.Position) rt.WindowBuilder      { return b }
func (b *builder) HiddenTitle(bool) rt.WindowBuilder                       { return b }
func (b *builder) TabbingIdentifier(string) rt.WindowBuilder               { return b }
func (b *builder) WindowClassname(string) rt.WindowBuilder                 { return b }
func (b *builder) NoRedirectionBitmap(bool) rt.WindowBuilder               { return b }
func (b *builder) ActivityName(string) rt.WindowBuilder                    { return b }
func (b *builder) CreatedByActivityName(string) rt.WindowBuilder           { return b }
func (b *builder) RequestedBySceneIdentifier(string) rt.WindowBuilder      { return b }

type windowDispatch struct {
	c  *core
	id rt.WindowID
}

func (d windowDispatch) RunOnMainThread(f func()) error { return handle{d.c}.RunOnMainThread(f) }

func (d windowDispatch) OnWindowEvent(f func(rt.WindowEvent)) rt.WindowEventID {
	id := d.c.id()
	_ = d.c.post(command(func() {
		if w := d.c.window(d.id); w != nil && f != nil {
			w.listeners[id] = f
		}
	}))
	return id
}

func (d windowDispatch) CreateWebview(pending *rt.PendingWebview) (rt.DetachedWebview, error) {
	return d.c.createWebview(d.id, pending, rt.FailedToReceiveMessageError{})
}

func (d windowDispatch) CreateWindow(pending *rt.PendingWindow, after func(rt.RawWindow)) (rt.DetachedWindow, error) {
	return d.c.createWindow(pending, after)
}

func (d windowDispatch) Close() error {
	return d.c.post(command(func() { d.c.closeRequested(d.id) }))
}

func (d windowDispatch) Destroy() error {
	return d.c.post(command(func() { d.c.destroy(d.id) }))
}

// get waits for a value of an open window.
func get[T any](d windowDispatch, f func(s *State) T) (T, error) {
	return ask(d.c, func() (value T, err error) {
		w := d.c.window(d.id)
		if w == nil {
			return value, rt.FailedToReceiveMessageError{}
		}
		return f(&w.builder.state), nil
	}, func() {})
}

func (d windowDispatch) ScaleFactor() (float64, error) {
	return get(d, func(*State) float64 { return 1 })
}
func (d windowDispatch) InnerPosition() (dpi.PhysicalPosition, error) {
	return get(d, func(s *State) dpi.PhysicalPosition { return s.Position })
}
func (d windowDispatch) OuterPosition() (dpi.PhysicalPosition, error) { return d.InnerPosition() }
func (d windowDispatch) InnerSize() (dpi.PhysicalSize, error) {
	return get(d, func(s *State) dpi.PhysicalSize { return s.Size })
}
func (d windowDispatch) OuterSize() (dpi.PhysicalSize, error) { return d.InnerSize() }
func (d windowDispatch) Title() (string, error) {
	return get(d, func(s *State) string { return s.Title })
}
func (d windowDispatch) IsFullscreen() (bool, error) {
	return get(d, func(s *State) bool { return s.Fullscreen })
}
func (d windowDispatch) IsMinimized() (bool, error) {
	return get(d, func(s *State) bool { return s.Minimized })
}
func (d windowDispatch) IsMaximized() (bool, error) {
	return get(d, func(s *State) bool { return s.Maximized })
}
func (d windowDispatch) IsFocused() (bool, error) {
	return get(d, func(s *State) bool { return s.Focused })
}
func (d windowDispatch) IsDecorated() (bool, error) {
	return get(d, func(s *State) bool { return s.Decorated })
}
func (d windowDispatch) IsResizable() (bool, error) {
	return get(d, func(s *State) bool { return s.Resizable })
}
func (d windowDispatch) IsMaximizable() (bool, error) {
	return get(d, func(s *State) bool { return s.Maximizable })
}
func (d windowDispatch) IsMinimizable() (bool, error) {
	return get(d, func(s *State) bool { return s.Minimizable })
}
func (d windowDispatch) IsClosable() (bool, error) {
	return get(d, func(s *State) bool { return s.Closable })
}
func (d windowDispatch) IsVisible() (bool, error) {
	return get(d, func(s *State) bool { return s.Visible })
}
func (d windowDispatch) IsEnabled() (bool, error) {
	return get(d, func(s *State) bool { return s.Enabled })
}
func (d windowDispatch) IsAlwaysOnTop() (bool, error) {
	return get(d, func(s *State) bool { return s.AlwaysOnTop })
}
func (d windowDispatch) Theme() (tauriutils.Theme, error) {
	return get(d, func(s *State) (theme tauriutils.Theme) {
		if s.Theme != nil {
			theme = *s.Theme
		}
		return theme
	})
}

func (d windowDispatch) CurrentMonitor() (*rt.Monitor, error) { return d.PrimaryMonitor() }
func (d windowDispatch) PrimaryMonitor() (*rt.Monitor, error) { return d.MonitorFromPoint(0, 0) }

func (d windowDispatch) MonitorFromPoint(x, y float64) (*rt.Monitor, error) {
	if _, err := d.Title(); err != nil {
		return nil, err
	}
	return handle{d.c}.MonitorFromPoint(x, y)
}

func (d windowDispatch) AvailableMonitors() ([]rt.Monitor, error) {
	return get(d, func(*State) []rt.Monitor { return []rt.Monitor{monitor()} })
}

func (d windowDispatch) WindowHandle() (any, error) {
	return get(d, func(*State) any { return uintptr(d.id) })
}

// only is a value that one system has.
func only[T any](d windowDispatch, goos string, value T) (none T, err error) {
	if d.c.fake.goos() != goos {
		return none, rt.UnsupportedError{}
	}
	return get(d, func(*State) T { return value })
}

func (d windowDispatch) GTKWindow() (any, error)       { return only[any](d, "linux", "window") }
func (d windowDispatch) DefaultVBox() (any, error)     { return only[any](d, "linux", "box") }
func (d windowDispatch) ActivityName() (string, error) { return only(d, "android", "Activity") }
func (d windowDispatch) SceneIdentifier() (string, error) {
	return only(d, "ios", fmt.Sprint("scene ", d.id))
}

// set changes an open window. A window that is gone is left alone.
func (d windowDispatch) set(f func(s *State)) error {
	return d.RunOnMainThread(func() {
		if w := d.c.window(d.id); w != nil {
			f(&w.builder.state)
		}
	})
}

// log is a command that leaves nothing in the State.
func (d windowDispatch) log(format string, args ...any) error {
	return d.RunOnMainThread(func() {
		if w := d.c.window(d.id); w != nil {
			d.c.fake.Log(w.label + ": " + fmt.Sprintf(format, args...))
		}
	})
}

func (d windowDispatch) SetPosition(position dpi.Position) error {
	if position == nil {
		return rt.InvalidArgumentError{What: "the position is nil"}
	}
	return d.set(func(s *State) {
		s.Position = physicalPosition(position)
		d.c.windowEvent(d.id, rt.WindowEventMoved{Position: s.Position})
	})
}

func (d windowDispatch) SetSize(size dpi.Size) error {
	if size == nil {
		return rt.InvalidArgumentError{What: "the size is nil"}
	}
	return d.set(func(s *State) {
		s.Size = physicalSize(size)
		d.c.windowEvent(d.id, rt.WindowEventResized{Size: s.Size})
	})
}

func (d windowDispatch) SetTitle(title string) error {
	return d.set(func(s *State) { s.Title = title })
}
func (d windowDispatch) SetResizable(on bool) error {
	return d.set(func(s *State) { s.Resizable = on })
}
func (d windowDispatch) SetEnabled(on bool) error {
	return d.set(func(s *State) { s.Enabled = on })
}
func (d windowDispatch) SetMaximizable(on bool) error {
	return d.set(func(s *State) { s.Maximizable = on })
}
func (d windowDispatch) SetMinimizable(on bool) error {
	return d.set(func(s *State) { s.Minimizable = on })
}
func (d windowDispatch) SetClosable(on bool) error {
	return d.set(func(s *State) { s.Closable = on })
}
func (d windowDispatch) Maximize() error { return d.set(func(s *State) { s.Maximized = true }) }
func (d windowDispatch) Unmaximize() error {
	return d.set(func(s *State) { s.Maximized = false })
}
func (d windowDispatch) Minimize() error { return d.set(func(s *State) { s.Minimized = true }) }
func (d windowDispatch) Unminimize() error {
	return d.set(func(s *State) { s.Minimized = false })
}
func (d windowDispatch) Show() error { return d.set(func(s *State) { s.Visible = true }) }
func (d windowDispatch) Hide() error { return d.set(func(s *State) { s.Visible = false }) }
func (d windowDispatch) SetDecorations(on bool) error {
	return d.set(func(s *State) { s.Decorated = on })
}
func (d windowDispatch) SetAlwaysOnTop(on bool) error {
	return d.set(func(s *State) { s.AlwaysOnTop = on })
}
func (d windowDispatch) SetFullscreen(on bool) error {
	return d.set(func(s *State) { s.Fullscreen = on })
}
func (d windowDispatch) SetSimpleFullscreen(on bool) error { return d.SetFullscreen(on) }
func (d windowDispatch) SetFullscreenOnMonitor(at dpi.PhysicalPositionF64) error {
	return d.RunOnMainThread(func() {
		if m, err := d.MonitorFromPoint(at.X, at.Y); m != nil && err == nil {
			_ = d.SetFullscreen(true)
		}
	})
}
func (d windowDispatch) SetFocus() error { return d.set(func(s *State) { s.Focused = true }) }
func (d windowDispatch) SetFocusable(on bool) error {
	return d.set(func(s *State) { s.Focusable = on })
}
func (d windowDispatch) SetMinSize(size dpi.Size) error {
	return d.set(func(s *State) { s.MinSize = size })
}
func (d windowDispatch) SetMaxSize(size dpi.Size) error {
	return d.set(func(s *State) { s.MaxSize = size })
}
func (d windowDispatch) SetSizeConstraints(constraints rt.WindowSizeConstraints) error {
	return d.set(func(s *State) { s.Constraints = constraints })
}
func (d windowDispatch) SetBackgroundColor(color *tauriutils.Color) error {
	return d.set(func(s *State) { s.Background = clone(color) })
}
func (d windowDispatch) SetTheme(theme *tauriutils.Theme) error {
	return d.set(func(s *State) { s.Theme = clone(theme) })
}

func (d windowDispatch) SetIcon(icon rt.Icon) error {
	if len(icon.RGBA) != int(icon.Width)*int(icon.Height)*4 {
		return rt.InvalidIconError{Err: errIcon{}}
	}
	return d.set(func(s *State) { s.Icon = &icon })
}

func (d windowDispatch) Center() error { return d.log("center") }
func (d windowDispatch) RequestUserAttention(kind *rt.UserAttentionType) error {
	if kind == nil {
		return d.log("request no user attention")
	}
	return d.log("request user attention %d", *kind)
}
func (d windowDispatch) SetShadow(on bool) error         { return d.log("set shadow %v", on) }
func (d windowDispatch) SetAlwaysOnBottom(on bool) error { return d.log("set always on bottom %v", on) }
func (d windowDispatch) SetVisibleOnAllWorkspaces(on bool) error {
	return d.log("set visible on all workspaces %v", on)
}
func (d windowDispatch) SetContentProtected(on bool) error {
	return d.log("set content protected %v", on)
}
func (d windowDispatch) SetSkipTaskbar(on bool) error   { return d.log("set skip taskbar %v", on) }
func (d windowDispatch) SetCursorGrab(on bool) error    { return d.log("set cursor grab %v", on) }
func (d windowDispatch) SetCursorVisible(on bool) error { return d.log("set cursor visible %v", on) }
func (d windowDispatch) SetCursorIcon(icon rt.CursorIcon) error {
	return d.log("set cursor icon %d", icon)
}
func (d windowDispatch) SetCursorPosition(position dpi.Position) error {
	if position == nil {
		return rt.InvalidArgumentError{What: "the position is nil"}
	}
	return d.log("set cursor position %v", position)
}
func (d windowDispatch) SetIgnoreCursorEvents(on bool) error {
	return d.log("set ignore cursor events %v", on)
}
func (d windowDispatch) StartDragging() error { return d.log("start dragging") }
func (d windowDispatch) StartResizeDragging(direction rt.ResizeDirection) error {
	return d.log("start resize dragging %d", direction)
}
func (d windowDispatch) SetBadgeCount(count *int64, _ *string) error {
	if count == nil {
		return d.log("set no badge count")
	}
	return d.log("set badge count %d", *count)
}
func (d windowDispatch) SetBadgeLabel(label *string) error {
	if label == nil {
		return d.log("set no badge label")
	}
	return d.log("set badge label %s", *label)
}
func (d windowDispatch) SetOverlayIcon(icon *rt.Icon) error {
	return d.log("set overlay icon %v", icon != nil)
}
func (d windowDispatch) SetProgressBar(rt.ProgressBarState) error { return d.log("set progress bar") }
func (d windowDispatch) SetTitleBarStyle(style tauriutils.TitleBarStyle) error {
	return d.log("set title bar style %v", style)
}
func (d windowDispatch) SetTrafficLightPosition(position dpi.Position) error {
	if position == nil {
		return rt.InvalidArgumentError{What: "the position is nil"}
	}
	return d.log("set traffic light position %v", position)
}

type webviewDispatch struct {
	c      *core
	window *atomic.Uint32 // shared by the copies, as Reparent changes it for all
	id     uint32
}

// get finds the webview for a command or getter, which need an open window.
func (d webviewDispatch) get() *webview {
	if w := d.c.window(rt.WindowID(d.window.Load())); w != nil {
		return w.webviews[d.id]
	}
	return nil
}

// Reparent finds the webview also in a window that is closed but not yet destroyed. The new window has
// to be open. On a phone upstream has no such message.
func (d webviewDispatch) Reparent(to rt.WindowID) error {
	if mobile(d.c.fake.goos()) {
		return rt.FailedToReceiveMessageError{}
	}
	_, err := ask(d.c, func() (struct{}, error) {
		from := d.c.windows[rt.WindowID(d.window.Load())]
		if from == nil || from.webviews[d.id] == nil {
			return struct{}{}, rt.FailedToSendMessageError{}
		}
		v := from.webviews[d.id]
		delete(from.webviews, d.id)
		target := d.c.window(to)
		if target == nil {
			v.pending.Close()
			return struct{}{}, rt.FailedToReceiveMessageError{}
		}
		target.webviews[d.id] = v
		d.window.Store(uint32(to))
		return struct{}{}, nil
	}, func() {})
	return err
}

func (d webviewDispatch) OnWebviewEvent(f func(rt.WebviewEvent)) rt.WebviewEventID {
	id := d.c.id()
	_ = d.c.post(command(func() {
		if v := d.get(); v != nil && f != nil {
			v.listeners[id] = f
		}
	}))
	return id
}

func (d webviewDispatch) RunOnMainThread(f func()) error { return handle{d.c}.RunOnMainThread(f) }

// command runs f with a webview that is still there.
func (d webviewDispatch) command(f func(v *webview)) error {
	return d.RunOnMainThread(func() {
		if v := d.get(); v != nil {
			f(v)
		}
	})
}

func (d webviewDispatch) log(format string, args ...any) error {
	return d.command(func(v *webview) {
		d.c.fake.Log("webview " + v.pending.Label + ": " + fmt.Sprintf(format, args...))
	})
}

func getView[T any](d webviewDispatch, f func(v *webview) T) (T, error) {
	return ask(d.c, func() (value T, err error) {
		v := d.get()
		if v == nil {
			return value, rt.FailedToReceiveMessageError{}
		}
		return f(v), nil
	}, func() {})
}

func (d webviewDispatch) Close() error {
	return d.command(func(v *webview) {
		v.pending.Close()
		delete(d.c.windows[rt.WindowID(d.window.Load())].webviews, d.id)
	})
}

func (d webviewDispatch) URL() (string, error) {
	return getView(d, func(v *webview) string { return v.pending.URL })
}
func (d webviewDispatch) Bounds() (rt.Rect, error) {
	return getView(d, func(v *webview) rt.Rect { return v.bounds })
}
func (d webviewDispatch) Position() (dpi.PhysicalPosition, error) {
	return getView(d, func(v *webview) dpi.PhysicalPosition { return physicalPosition(v.bounds.Position) })
}
func (d webviewDispatch) Size() (dpi.PhysicalSize, error) {
	return getView(d, func(v *webview) dpi.PhysicalSize { return physicalSize(v.bounds.Size) })
}
func (d webviewDispatch) IsDevtoolsOpen() (bool, error) {
	return getView(d, func(v *webview) bool { return v.devtools })
}

// Navigate asks the handler of the webview and tells of the start and the end of the load.
func (d webviewDispatch) Navigate(to *url.URL) error {
	if to == nil {
		return rt.InvalidArgumentError{What: "the url is nil"}
	}
	return d.command(func(v *webview) {
		if v.pending.NavigationHandler != nil && !v.pending.NavigationHandler(to) {
			return
		}
		v.pending.URL = to.AsStr()
		for _, event := range []rt.PageLoadEvent{rt.PageLoadEventStarted, rt.PageLoadEventFinished} {
			if v.pending.OnPageLoadHandler != nil {
				v.pending.OnPageLoadHandler(to, event)
			}
		}
	})
}

func (d webviewDispatch) SetBounds(bounds rt.Rect) error {
	if bounds.Position == nil || bounds.Size == nil {
		return rt.InvalidArgumentError{What: "the bounds have no position or no size"}
	}
	return d.command(func(v *webview) { v.bounds = bounds })
}
func (d webviewDispatch) SetSize(size dpi.Size) error {
	if size == nil {
		return rt.InvalidArgumentError{What: "the size is nil"}
	}
	return d.command(func(v *webview) { v.bounds.Size = size })
}
func (d webviewDispatch) SetPosition(position dpi.Position) error {
	if position == nil {
		return rt.InvalidArgumentError{What: "the position is nil"}
	}
	return d.command(func(v *webview) { v.bounds.Position = position })
}

func (d webviewDispatch) WithWebview(f func(webview any), dropped ...func()) error {
	if f == nil {
		drop(dropped)
		return rt.InvalidArgumentError{What: "the function is nil"}
	}
	err := d.c.send(message{
		run: func() {
			if d.get() == nil {
				drop(dropped)
				return
			}
			f("webview")
		},
		drop: func() { drop(dropped) },
	})
	if err != nil {
		drop(dropped)
	}
	return err
}

func (d webviewDispatch) OpenDevtools()                  { _ = d.command(func(v *webview) { v.devtools = true }) }
func (d webviewDispatch) CloseDevtools()                 { _ = d.command(func(v *webview) { v.devtools = false }) }
func (d webviewDispatch) Reload() error                  { return d.log("reload") }
func (d webviewDispatch) Print() error                   { return d.log("print") }
func (d webviewDispatch) SetFocus() error                { return d.log("set focus") }
func (d webviewDispatch) Hide() error                    { return d.log("hide") }
func (d webviewDispatch) Show() error                    { return d.log("show") }
func (d webviewDispatch) EvalScript(script string) error { return d.log("eval %s", script) }

func (d webviewDispatch) EvalScriptWithCallback(script string, callback func(string)) error {
	if callback == nil {
		return rt.InvalidArgumentError{What: "the callback is nil"}
	}
	return d.command(func(v *webview) {
		d.c.fake.Log("webview " + v.pending.Label + ": eval " + script)
		callback("null")
	})
}

// Cookies are the same for every url.
func (d webviewDispatch) Cookies() ([]rt.Cookie, error) {
	return getView(d, func(v *webview) []rt.Cookie { return slices.Clone(v.cookies) })
}

func (d webviewDispatch) CookiesForURL(u *url.URL) ([]rt.Cookie, error) {
	if u == nil {
		return nil, rt.InvalidArgumentError{What: "the url is nil"}
	}
	return d.Cookies()
}

func (d webviewDispatch) SetCookie(cookie rt.Cookie) error {
	return d.command(func(v *webview) { v.cookies = append(v.without(cookie), cookie) })
}

func (d webviewDispatch) DeleteCookie(cookie rt.Cookie) error {
	return d.command(func(v *webview) { v.cookies = v.without(cookie) })
}

func (v *webview) without(cookie rt.Cookie) []rt.Cookie {
	return slices.DeleteFunc(slices.Clone(v.cookies), func(c rt.Cookie) bool { return c.Name == cookie.Name })
}

func (d webviewDispatch) SetAutoResize(on bool) error  { return d.log("set auto resize %v", on) }
func (d webviewDispatch) SetZoom(factor float64) error { return d.log("set zoom %v", factor) }
func (d webviewDispatch) SetBackgroundColor(color *tauriutils.Color) error {
	return d.log("set background color %v", color != nil)
}
func (d webviewDispatch) ClearAllBrowsingData() error {
	return d.command(func(v *webview) { v.cookies = nil })
}
