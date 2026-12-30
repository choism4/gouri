// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/window.rs. The raw-window-handle
// methods are not translated.

package macos

import (
	"cmp"
	"fmt"
	"log/slog"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// Id is the address of the NSWindow.
type Id uintptr

func (id Id) Equal(other tao.PlatformWindowId) bool {
	o, ok := other.(Id)
	return ok && id == o
}

func (id Id) Compare(other tao.PlatformWindowId) int { return cmp.Compare(id, other.(Id)) }
func (id Id) String() string                         { return fmt.Sprintf("Id(%d)", uintptr(id)) }

// getWindowId converts the NSWindow associated with a window to a unique identifier for the
// window.
func getWindowId(window ID) Id { return Id(window) }

// WindowState is the state of a TaoWindow. Main thread only.
type WindowState struct {
	self ID // the window that has this state; not retained

	focusable   bool
	maximizable bool

	// closed is not in upstream, where the application cannot run inside an operation. It is
	// the one place that says that the window is closed, for the window, its delegate and its
	// view. It is set just before the last event of the window, or, if it has no delegate yet,
	// at the end of close, and is never reset. Nothing may show or attach the window after
	// that, or tell the application anything more.
	closed bool
}

// windowClose handles close. Upstream does not override it. It is here for a window that is
// closed before it has a delegate, which would tell.
func windowClose(self ID) {
	if w, ok := windows[self]; ok {
		defer func() { w.closed = true }()
	}
	sys.Retain(self)
	defer sys.Release(self)
	sys.WindowSuperClose(self)
}

// windowSetStyleMask handles setStyleMask:.
func windowSetStyleMask(self ID, mask NSWindowStyleMask) {
	enterWindow(self, "setStyleMask:", func(w *WindowState) {
		sys.WindowSuperSetStyleMask(self, mask)
		if button := sys.WindowStandardWindowButton(self, NSWindowZoomButton); button != 0 {
			sys.ControlSetEnabled(button, w.maximizable)
			sys.Release(button)
		}
	})
}

// windowCanBecomeMain handles canBecomeMainWindow.
func windowCanBecomeMain(self ID) bool {
	w, ok := windows[self]
	return ok && w.focusable && !w.closed
}

// windowCanBecomeKey handles canBecomeKeyWindow.
func windowCanBecomeKey(self ID) bool {
	w, ok := windows[self]
	return ok && w.focusable && !w.closed
}

// windowSendEvent handles sendEvent:.
func windowSendEvent(self, event ID) {
	// Like TaoWindow::send_event, let the application finish dispatch
	// before draining objects autoreleased by the responder chain.
	enterInCurrentPool(windows, self, "sendEvent:", func(w *WindowState) {
		if sys.EventType(event) == NSEventTypeLeftMouseDown {
			// When WKWebView is set on NSWindow, movable_by_window_background
			// requires explicitly starting the window drag on a left mouse down.
			if sys.WindowIsMovableByWindowBackground(self) && !w.closed {
				sys.WindowPerformWindowDrag(self, event)
			}
		}
		sys.WindowSuperSendEvent(self, event)
	})
}

// Window owns the delegate, and through it the native window. Its methods work on every
// thread: they run on the main thread and wait for it. Copies share the delegate, so that
// closing one closes all.
type Window struct {
	delegate *ownedRef
	id       Id
}

var _ tao.PlatformWindow = (*Window)(nil)

// NewWindow is Window::new. It is for the main thread. attributes stay with the caller,
// the video mode in them too.
//
// Showing the window calls the application, which can close it. The result is then
// ErrWindowClosed and no window.
func NewWindow(attributes tao.WindowAttributes, plAttribs PlatformSpecificWindowBuilderAttributes) (*Window, error) {
	if !sys.IsMainThread() {
		return nil, errNotMainThread
	}
	var delegate ID
	var id Id
	var err error
	sys.AutoreleasePool(func() {
		delegate, err = newWindowDelegate(attributes, plAttribs)
		if err == nil {
			id = delegates[delegate].id()
		}
	})
	if err != nil {
		return nil, err
	}
	return &Window{delegate: &ownedRef{delegate}, id: id}, nil
}

// onMain is MainThreadBound::get_on_main. The delegate, and with it everything it owns,
// stays alive until fn has returned, also if the window is closed from inside. fn does not run
// for a closed window, whoever closed it.
func (w *Window) onMain(fn func(*WindowDelegate)) error {
	err := ErrWindowClosed
	if gone := sys.RunOnMain(func() {
		self := w.delegate.get()
		if self == 0 || delegates[self].closed() {
			return
		}
		err = nil
		sys.Retain(self)
		defer sys.Release(self)
		fn(delegates[self])
	}); gone != nil {
		return gone
	}
	return err
}

// call is for methods without a result, which do nothing if they cannot run.
func (w *Window) call(fn func(*WindowDelegate)) { _ = w.onMain(fn) }

// Close is Drop for Window. It closes the native window, unless AppKit has done so, and drops
// the delegate. Calling it again does nothing.
func (w *Window) Close() {
	if err := sys.RunOnMain(func() {
		self := w.delegate.take()
		if self == 0 {
			return
		}
		defer sys.Release(self)
		sys.AutoreleasePool(delegates[self].close)
	}); err != nil {
		slog.Error("tao: window not closed", "err", err)
	}
}

// Id does not change, and is there also after the window has been closed.
func (w *Window) Id() tao.PlatformWindowId { return w.id }

func (w *Window) SetTitle(title string) {
	w.call(func(d *WindowDelegate) { d.setTitle(title) })
}

func (w *Window) Title() (v string) {
	w.call(func(d *WindowDelegate) { v = d.title() })
	return v
}

func (w *Window) SetVisible(visible bool) {
	w.call(func(d *WindowDelegate) { d.setVisible(visible) })
}

func (w *Window) SetFocus() {
	w.call(func(d *WindowDelegate) { d.setFocus() })
}

func (w *Window) SetFocusable(focusable bool) {
	w.call(func(d *WindowDelegate) { d.setFocusable(focusable) })
}

func (w *Window) IsFocused() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.isFocused() })
	return v
}

func (w *Window) RequestRedraw() {
	w.call(func(d *WindowDelegate) { d.requestRedraw() })
}

func (w *Window) OuterPosition() (v dpi.PhysicalPosition, err error) {
	if gone := w.onMain(func(d *WindowDelegate) { v, err = d.outerPosition() }); gone != nil {
		return v, gone
	}
	return v, err
}

func (w *Window) InnerPosition() (v dpi.PhysicalPosition, err error) {
	if gone := w.onMain(func(d *WindowDelegate) { v, err = d.innerPosition() }); gone != nil {
		return v, gone
	}
	return v, err
}

func (w *Window) SetOuterPosition(position dpi.Position) {
	w.call(func(d *WindowDelegate) { d.setOuterPosition(position) })
}

func (w *Window) InnerSize() (v dpi.PhysicalSize) {
	w.call(func(d *WindowDelegate) { v = d.innerSize() })
	return v
}

func (w *Window) OuterSize() (v dpi.PhysicalSize) {
	w.call(func(d *WindowDelegate) { v = d.outerSize() })
	return v
}

func (w *Window) SetInnerSize(size dpi.Size) {
	w.call(func(d *WindowDelegate) { d.setInnerSize(size) })
}

// SetMinInnerSize takes nil for no limit.
func (w *Window) SetMinInnerSize(dimensions dpi.Size) {
	w.call(func(d *WindowDelegate) { d.setMinInnerSize(dimensions) })
}

// SetMaxInnerSize takes nil for no limit.
func (w *Window) SetMaxInnerSize(dimensions dpi.Size) {
	w.call(func(d *WindowDelegate) { d.setMaxInnerSize(dimensions) })
}

func (w *Window) SetInnerSizeConstraints(constraints tao.WindowSizeConstraints) {
	w.call(func(d *WindowDelegate) { d.setInnerSizeConstraints(constraints) })
}

func (w *Window) SetResizable(resizable bool) {
	w.call(func(d *WindowDelegate) { d.setResizable(resizable) })
}

func (w *Window) SetMinimizable(minimizable bool) {
	w.call(func(d *WindowDelegate) { d.setMinimizable(minimizable) })
}

func (w *Window) SetMaximizable(maximizable bool) {
	w.call(func(d *WindowDelegate) { d.setMaximizable(maximizable) })
}

func (w *Window) SetClosable(closable bool) {
	w.call(func(d *WindowDelegate) { d.setClosable(closable) })
}

func (w *Window) SetCursorIcon(cursor tao.CursorIcon) {
	w.call(func(d *WindowDelegate) { d.setCursorIcon(cursor) })
}

func (w *Window) SetCursorGrab(grab bool) (err tao.ExternalError) {
	if gone := w.onMain(func(d *WindowDelegate) { err = d.setCursorGrab(grab) }); gone != nil {
		return tao.ExternalErrorOs{Err: tao.NewOsErrorFromCaller(gone)}
	}
	return err
}

func (w *Window) SetCursorVisible(visible bool) {
	w.call(func(d *WindowDelegate) { d.setCursorVisible(visible) })
}

func (w *Window) CursorPosition() (v dpi.PhysicalPositionF64, err tao.ExternalError) {
	if gone := w.onMain(func(d *WindowDelegate) { v, err = d.cursorPosition() }); gone != nil {
		return v, tao.ExternalErrorOs{Err: tao.NewOsErrorFromCaller(gone)}
	}
	return v, err
}

func (w *Window) ScaleFactor() (v float64) {
	w.call(func(d *WindowDelegate) { v = d.scaleFactor() })
	return v
}

func (w *Window) SetCursorPosition(position dpi.Position) (err tao.ExternalError) {
	if gone := w.onMain(func(d *WindowDelegate) { err = d.setCursorPosition(position) }); gone != nil {
		return tao.ExternalErrorOs{Err: tao.NewOsErrorFromCaller(gone)}
	}
	return err
}

func (w *Window) SetBackgroundColor(color *tao.RGBA) {
	w.call(func(d *WindowDelegate) { d.setBackgroundColor(color) })
}

func (w *Window) DragWindow() (err tao.ExternalError) {
	if gone := w.onMain(func(d *WindowDelegate) { err = d.dragWindow() }); gone != nil {
		return tao.ExternalErrorOs{Err: tao.NewOsErrorFromCaller(gone)}
	}
	return err
}

func (w *Window) DragResizeWindow(direction tao.ResizeDirection) (err tao.ExternalError) {
	if gone := w.onMain(func(d *WindowDelegate) { err = d.dragResizeWindow(direction) }); gone != nil {
		return tao.ExternalErrorOs{Err: tao.NewOsErrorFromCaller(gone)}
	}
	return err
}

func (w *Window) SetIgnoreCursorEvents(ignore bool) (err tao.ExternalError) {
	if gone := w.onMain(func(d *WindowDelegate) { err = d.setIgnoreCursorEvents(ignore) }); gone != nil {
		return tao.ExternalErrorOs{Err: tao.NewOsErrorFromCaller(gone)}
	}
	return err
}

func (w *Window) SetMinimized(minimized bool) {
	w.call(func(d *WindowDelegate) { d.setMinimized(minimized) })
}

func (w *Window) SetMaximized(maximized bool) {
	w.call(func(d *WindowDelegate) { d.setMaximized(maximized) })
}

func (w *Window) Fullscreen() (v *tao.Fullscreen) {
	w.call(func(d *WindowDelegate) { v = d.currentFullscreen() })
	return v
}

func (w *Window) IsVisible() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.isVisible() })
	return v
}

func (w *Window) IsAlwaysOnTop() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.isAlwaysOnTop() })
	return v
}

func (w *Window) IsMaximized() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.isMaximized() })
	return v
}

func (w *Window) IsMinimized() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.isMinimized() })
	return v
}

func (w *Window) IsResizable() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.isResizable() })
	return v
}

func (w *Window) IsMinimizable() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.isMinimizable() })
	return v
}

func (w *Window) IsMaximizable() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.isMaximizable() })
	return v
}

func (w *Window) IsClosable() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.isClosable() })
	return v
}

func (w *Window) IsDecorated() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.isDecorated() })
	return v
}

// SetFullscreen enters, changes or (nil) leaves fullscreen. The caller keeps its argument;
// the video mode in it is cloned. The native window follows later, from the main loop.
//
// Where upstream panics, the state stays as it was and an error is returned: the monitor
// is gone, or the display cannot be captured, switched or released. The same if the change
// cannot be queued. If the application closes the window inside, the result is
// ErrWindowClosed.
func (w *Window) SetFullscreen(fullscreen *tao.Fullscreen) error {
	own, err := cloneFullscreen(fullscreen)
	if err != nil {
		return err
	}
	if gone := w.onMain(func(d *WindowDelegate) { err = d.setFullscreen(own) }); gone != nil {
		closeFullscreen(own)
		return gone
	}
	return err
}

func (w *Window) SetDecorations(decorations bool) {
	w.call(func(d *WindowDelegate) { d.setDecorations(decorations) })
}

func (w *Window) SetAlwaysOnBottom(alwaysOnBottom bool) {
	w.call(func(d *WindowDelegate) { d.setAlwaysOnBottom(alwaysOnBottom) })
}

func (w *Window) SetAlwaysOnTop(alwaysOnTop bool) {
	w.call(func(d *WindowDelegate) { d.setAlwaysOnTop(alwaysOnTop) })
}

func (w *Window) SetWindowIcon(icon *tao.Icon) {
	w.call(func(d *WindowDelegate) { d.setWindowIcon(icon) })
}

func (w *Window) SetImePosition(spot dpi.Position) {
	w.call(func(d *WindowDelegate) { d.setImePosition(spot) })
}

func (w *Window) RequestUserAttention(requestType *tao.UserAttentionType) {
	w.call(func(d *WindowDelegate) { d.requestUserAttention(requestType) })
}

func (w *Window) CurrentMonitor() (m tao.MonitorHandle, ok bool) {
	w.call(func(d *WindowDelegate) { m, ok = d.currentMonitor() })
	return m, ok
}

func (w *Window) MonitorFromPoint(x, y float64) (m tao.MonitorHandle, ok bool) {
	w.call(func(d *WindowDelegate) { m, ok = d.monitorFromPoint(x, y) })
	return m, ok
}

func (w *Window) AvailableMonitors() (v []tao.PlatformMonitorHandle) {
	w.call(func(d *WindowDelegate) { v = d.availableMonitors() })
	return v
}

func (w *Window) PrimaryMonitor() (m tao.MonitorHandle, ok bool) {
	w.call(func(d *WindowDelegate) { m, ok = d.primaryMonitor() })
	return m, ok
}

func (w *Window) Theme() (v tao.Theme) {
	w.call(func(d *WindowDelegate) { v = d.theme() })
	return v
}

func (w *Window) SetTheme(theme *tao.Theme) {
	w.call(func(d *WindowDelegate) { d.setTheme(theme) })
}

func (w *Window) SetContentProtection(enabled bool) {
	w.call(func(d *WindowDelegate) { d.setContentProtection(enabled) })
}

func (w *Window) SetVisibleOnAllWorkspaces(visible bool) {
	w.call(func(d *WindowDelegate) { d.setVisibleOnAllWorkspaces(visible) })
}

func (w *Window) SetProgressBar(progress tao.ProgressBarState) {
	w.call(func(d *WindowDelegate) { d.setProgressBar(progress) })
}

func (w *Window) SetBadgeLabel(label *string) {
	w.call(func(d *WindowDelegate) { d.setBadgeLabel(label) })
}

// The methods of WindowExtMacOS.

// NSWindow is not retained for the caller, as upstream.
func (w *Window) NSWindow() (v ID) {
	w.call(func(d *WindowDelegate) { v = d.nsWindowPtr() })
	return v
}

// NSView is not retained for the caller, as upstream.
func (w *Window) NSView() (v ID) {
	w.call(func(d *WindowDelegate) { v = d.nsViewPtr() })
	return v
}

func (w *Window) SimpleFullscreen() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.simpleFullscreen() })
	return v
}

// SetSimpleFullscreen returns whether it did anything. It does not for a window that is on no
// screen, where upstream panics.
func (w *Window) SetSimpleFullscreen(fullscreen bool) (v bool) {
	w.call(func(d *WindowDelegate) { v = d.setSimpleFullscreen(fullscreen) })
	return v
}

func (w *Window) HasShadow() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.hasShadow() })
	return v
}

func (w *Window) SetHasShadow(hasShadow bool) {
	w.call(func(d *WindowDelegate) { d.setHasShadow(hasShadow) })
}

func (w *Window) SetTrafficLightInset(position dpi.Position) {
	w.call(func(d *WindowDelegate) { d.setTrafficLightInset(position) })
}

func (w *Window) SetIsDocumentEdited(edited bool) {
	w.call(func(d *WindowDelegate) { d.setIsDocumentEdited(edited) })
}

func (w *Window) IsDocumentEdited() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.isDocumentEdited() })
	return v
}

func (w *Window) SetAllowsAutomaticWindowTabbing(enabled bool) {
	w.call(func(d *WindowDelegate) { d.setAllowsAutomaticWindowTabbing(enabled) })
}

func (w *Window) AllowsAutomaticWindowTabbing() (v bool) {
	w.call(func(d *WindowDelegate) { v = d.allowsAutomaticWindowTabbing() })
	return v
}

func (w *Window) SetTabbingIdentifier(identifier string) {
	w.call(func(d *WindowDelegate) { d.setTabbingIdentifier(identifier) })
}

func (w *Window) TabbingIdentifier() (v string) {
	w.call(func(d *WindowDelegate) { v = d.tabbingIdentifier() })
	return v
}

func (w *Window) SetFullsizeContentView(fullsize bool) {
	w.call(func(d *WindowDelegate) { d.setFullsizeContentView(fullsize) })
}

func (w *Window) SetTitlebarTransparent(transparent bool) {
	w.call(func(d *WindowDelegate) { d.setTitlebarTransparent(transparent) })
}

// Backend makes windows for tao.WindowBuilder.
type Backend struct{}

var _ tao.PlatformWindowBackend = Backend{}

// NewWindow takes a PlatformSpecificWindowBuilderAttributes, or nil for the defaults.
func (Backend) NewWindow(_ tao.PlatformEventLoopWindowTarget, attrs tao.WindowAttributes, platformSpecific tao.PlatformSpecificWindowBuilderAttributes) (tao.PlatformWindow, error) {
	plAttribs := DefaultPlatformSpecificWindowBuilderAttributes()
	switch p := platformSpecific.(type) {
	case nil:
	case PlatformSpecificWindowBuilderAttributes:
		plAttribs = p
	default:
		return nil, fmt.Errorf("window attributes of another platform: %T", p)
	}
	window, err := NewWindow(attrs, plAttribs)
	if err != nil {
		return nil, err
	}
	return window, nil
}
