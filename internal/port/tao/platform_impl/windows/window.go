// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/window.rs.
// Creation, class registration, InitData and forceWindowActive live in
// window_create.go, Drop for Window in window_lifetime.go.
//
// Not translated here:
// - set_progress_bar, set_overlay_icon, com_initialized, taskbar_mark_fullscreen
//   (COM helpers; set_skip_taskbar uses ITaskbarList unless Hooks.SetSkipTaskbar is set)
// - raw_window_handle_* / raw_display_handle_* (Rust crate interop)
//
// Departures from upstream:
// - Panics on failed Win32 calls (GetWindowRect, ClientToScreen, GetClientRect,
//   adjust_window_rect, ChangeDisplaySettingsExW, missing monitor) return errors.
// - Closable handle clones (tao.Icon, tao.VideoMode) are checked for empty
//   handles after Clone() and return ErrEmptyHandle if already released.
// - A window can be closed while one of its methods runs, by a handler or by another
//   thread. The method then stops before its next change of the state or of the native
//   window and returns ErrWindowClosed if it returns errors. The same goes for every
//   call after Close; one without an error result does nothing then, or returns the
//   zero value if it would have to ask Windows. In Rust neither can be written.
// - A handler that changes the same thing as the method it interrupts wins.

package windows

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"runtime"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// WindowID is tao::platform_impl::windows::WindowId.
type WindowID uintptr

// WinIconHandle is implemented by platform icons that carry a Windows HICON.
type WinIconHandle interface {
	tao.PlatformIcon
	AsRawHandle() HICON
}

// Errors returned by Window methods where upstream panics or requires a live handle.
var (
	ErrThreadGone       = errors.New("the thread of the window does not run anymore")
	ErrEmptyHandle      = errors.New("handle is empty or already closed")
	ErrWindowClosed     = errors.New("window was closed")
	ErrInvalidIcon      = errors.New("icon does not implement WinIconHandle")
	ErrInvalidVideoMode = errors.New("video mode is not a Windows VideoMode")
	ErrInvalidMonitor   = errors.New("monitor is not a Windows MonitorHandle")
)

// Fullscreen is the tao::window::Fullscreen enum. Exclusive is set for
// Fullscreen::Exclusive; otherwise it is Fullscreen::Borderless with an optional
// monitor (0 is None).
type Fullscreen struct {
	Exclusive *VideoMode
	Monitor   MonitorHandle
}

func (f *Fullscreen) isExclusive() bool { return f != nil && f.Exclusive != nil }

func (f *Fullscreen) isBorderless() bool { return f != nil && f.Exclusive == nil }

// clone copies f and the video mode it points to. Upstream passes the enum by value.
func (f *Fullscreen) clone() *Fullscreen {
	if f == nil {
		return nil
	}
	c := *f
	if f.Exclusive != nil {
		mode := *f.Exclusive
		c.Exclusive = &mode
	}
	return &c
}

func (f *Fullscreen) equal(o *Fullscreen) bool {
	if f == nil || o == nil {
		return f == o
	}
	if f.isExclusive() || o.isExclusive() {
		return f.isExclusive() && o.isExclusive() && f.Exclusive.Equal(o.Exclusive)
	}
	return f.Monitor == o.Monitor
}

// Hooks are the parts of a Window its owner supplies.
type Hooks struct {
	// ExecuteInThread is EventLoopThreadExecutor::execute_in_thread: it runs f on
	// the thread that owns the window, directly when already there.
	//
	// It must not return before f has returned, unless f will never run because the
	// thread is gone. Upstream posts f and returns at once when called from another
	// thread. Methods here report errors that f finds, so they have to wait for it.
	// The error says why f has not run, or not to its end. SetFullscreen returns it.
	// The methods without a result drop it, so there the owner has to tell.
	ExecuteInThread func(f func()) error
	// PostToThread is the same function of upstream for the methods that have nothing
	// to report: called from another thread, it returns without waiting for f. The
	// thread of the window can then be waiting for the caller. When nil,
	// ExecuteInThread is used.
	PostToThread func(f func()) error
	// ForceWindowActive replaces force_window_active. When nil, the translated one
	// runs.
	ForceWindowActive func(hwnd HWND)
	// TaskbarMarkFullscreen is taskbar_mark_fullscreen (ITaskbarList2). It is a
	// hook until the COM slice lands.
	TaskbarMarkFullscreen func(hwnd HWND, fullscreen bool)
	// SetSkipTaskbar overrides the default ITaskbarList set_skip_taskbar call
	// (used by tests and custom hosts).
	SetSkipTaskbar func(hwnd HWND, skip bool) error
	// TryWindowTheme is dark_mode::try_window_theme, for the creation.
	// When nil, ThemeLight is returned.
	TryWindowTheme func(hwnd HWND, preferred *tao.Theme, redrawTitleBar bool) tao.Theme
}

// Window is the state machine around one HWND. Its owner routes the messages of the
// HWND to the On... methods, those that change anything through Dispatch.
//
// A copy of a Window is the same window: it shares the state and the owner, and
// closing one copy closes all.
type Window struct {
	*sharedWindow
}

// sharedWindow is what upstream's Window and WindowData have in common.
type sharedWindow struct {
	hwnd  HWND
	state WindowState
	hooks Hooks
	life  *lifetime // also in state
}

// newWindow connects hwnd, a state and a new lifetime.
func newWindow(hwnd HWND, hooks Hooks) *Window {
	shared := &sharedWindow{hwnd: hwnd, hooks: hooks}
	shared.life = &lifetime{
		postDestroy: func() { sys.PostMessage(hwnd, DestroyMsgID(), 0, 0) },
		release:     shared.releaseState,
	}
	shared.state.life = shared.life
	return &Window{shared}
}

// NewWindow wraps hwnd and brings it in line with flags. It is the WindowState
// part of InitData::create_window: hwnd must already have been created with
// flags.ToWindowStyles() and the owner must already route messages to the Window
// for it, so attach runs between construction and the first native call.
func NewWindow(hwnd HWND, flags WindowFlags, hooks Hooks, attach func(*Window)) *Window {
	w := newWindow(hwnd, hooks)
	if attach != nil {
		attach(w)
	}
	w.state.SetWindowFlags(hwnd, func(f *WindowFlags) { *f = flags })
	return w
}

// State returns the shared state.
func (w *Window) State() *WindowState { return &w.state }

// HWND returns the underlying window handle.
func (w *Window) HWND() HWND { return w.hwnd }

// HInstance returns the module handle that owns the window class.
func (w *Window) HInstance() HINSTANCE { return getInstanceHandle() }

// ID returns the unique WindowID (the HWND value).
func (w *Window) ID() WindowID { return WindowID(w.hwnd) }

// SetTitle sets the window title text.
func (w *Window) SetTitle(text string) {
	if !w.begin() {
		return
	}
	defer w.end()

	wide := encodeWide(text)
	sys.SetWindowText(w.hwnd, wide)
}

// Title returns the window title text.
func (w *Window) Title() string {
	if !w.begin() {
		return ""
	}
	defer w.end()

	length := max(sys.GetWindowTextLength(w.hwnd), 0)
	if w.isClosed() {
		return ""
	}
	buf := make([]uint16, int(length)+1)
	sys.GetWindowText(w.hwnd, buf)
	return wcharToString(buf[:length])
}

func (w *Window) setFlag(flag WindowFlags, value bool) {
	if !w.begin() {
		return
	}
	defer w.end()

	_ = w.hooks.ExecuteInThread(func() {
		w.state.SetWindowFlags(w.hwnd, func(f *WindowFlags) { f.Set(flag, value) })
	})
}

func (w *Window) hasFlag(flag WindowFlags) bool { return w.state.WindowFlags().Contains(flag) }

// SetVisible shows or hides the window.
func (w *Window) SetVisible(visible bool) { w.setFlag(Visible, visible) }

// SetFocus brings the window to the foreground. As upstream, it does nothing for a
// hidden or a minimized window.
func (w *Window) SetFocus() {
	if !w.begin() {
		return
	}
	defer w.end()

	windowFlags := w.state.WindowFlags()

	isVisible := windowFlags.Contains(Visible)
	isMinimized := windowFlags.Contains(Minimized)
	isForeground := w.hwnd == sys.GetForegroundWindow()

	if isVisible && !isMinimized && !isForeground {
		w.forceActive()
	}
}

func (w *Window) forceActive() {
	if w.hooks.ForceWindowActive != nil {
		w.hooks.ForceWindowActive(w.hwnd)
	} else {
		forceWindowActive(w.hwnd, w.life.open)
	}
}

// SetFocusable sets whether the window can be activated.
func (w *Window) SetFocusable(focusable bool) { w.setFlag(Focusable, focusable) }

// IsFocused reports whether the window is active and has keyboard focus.
func (w *Window) IsFocused() bool { return w.state.HasActiveFocus() }

// RequestRedraw requests an internal paint message.
func (w *Window) RequestRedraw() {
	if !w.begin() {
		return
	}
	defer w.end()

	sys.RedrawWindow(w.hwnd, RDW_INTERNALPAINT)
}

// OuterPosition returns the top-left corner of the window in screen coordinates.
func (w *Window) OuterPosition() (dpi.PhysicalPosition, error) {
	if !w.begin() {
		return dpi.PhysicalPosition{}, ErrWindowClosed
	}
	defer w.end()

	rect, ok := getWindowRect(w.hwnd)
	if !ok {
		return dpi.PhysicalPosition{}, errors.New("Unexpected GetWindowRect failure")
	}
	return dpi.PhysicalPosition{X: rect.Left, Y: rect.Top}, nil
}

// InnerPosition returns the top-left corner of the client area in screen coordinates.
func (w *Window) InnerPosition() (dpi.PhysicalPosition, error) {
	if !w.begin() {
		return dpi.PhysicalPosition{}, ErrWindowClosed
	}
	defer w.end()

	pos, ok := sys.ClientToScreen(w.hwnd, POINT{})
	if !ok {
		return dpi.PhysicalPosition{}, errors.New("Unexpected ClientToScreen failure")
	}
	return dpi.PhysicalPosition{X: pos.X, Y: pos.Y}, nil
}

// SetOuterPosition moves the window's top-left corner to position.
func (w *Window) SetOuterPosition(position dpi.Position) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()

	phys, err := position.ToPhysicalI32(w.ScaleFactor())
	if err != nil {
		return err
	}

	_ = w.hooks.ExecuteInThread(func() {
		w.state.SetWindowFlags(w.hwnd, func(f *WindowFlags) { f.Set(Maximized, false) })
	})
	if w.isClosed() {
		return ErrWindowClosed
	}

	sys.SetWindowPos(
		w.hwnd,
		0,
		phys.X,
		phys.Y,
		0,
		0,
		SWP_ASYNCWINDOWPOS|SWP_NOZORDER|SWP_NOSIZE|SWP_NOACTIVATE,
	)
	if w.isClosed() {
		return ErrWindowClosed
	}
	sys.InvalidateRgn(w.hwnd)
	return nil
}

// InnerSize returns the client area size in physical pixels.
func (w *Window) InnerSize() (dpi.PhysicalSize, error) {
	if !w.begin() {
		return dpi.PhysicalSize{}, ErrWindowClosed
	}
	defer w.end()

	rect, err := clientRect(w.hwnd)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	return dpi.PhysicalSize{
		Width:  uint32(rect.Right - rect.Left),
		Height: uint32(rect.Bottom - rect.Top),
	}, nil
}

// OuterSize returns the outer window size in physical pixels.
func (w *Window) OuterSize() (dpi.PhysicalSize, error) {
	if !w.begin() {
		return dpi.PhysicalSize{}, ErrWindowClosed
	}
	defer w.end()

	rect, err := windowRect(w.hwnd)
	if err != nil {
		return dpi.PhysicalSize{}, err
	}
	return dpi.PhysicalSize{
		Width:  uint32(rect.Right - rect.Left),
		Height: uint32(rect.Bottom - rect.Top),
	}, nil
}

// SetInnerSize resizes the window's client area.
func (w *Window) SetInnerSize(size dpi.Size) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()

	scaleFactor := w.ScaleFactor()
	phys, err := size.ToPhysicalI32(scaleFactor)
	if err != nil {
		return err
	}
	desiredWidth, desiredHeight := phys.Width, phys.Height

	w.state.mu.Lock()
	windowFlags := w.state.windowFlags
	w.state.mu.Unlock()

	// Undecorated windows with shadows have hidden offsets that must be added
	// to the requested client size.
	if windowFlags.UndecoratedWithShadows() {
		widthOffset, heightOffset, err := windowSizeOffsets(w.hwnd)
		if err != nil {
			return err
		}
		desiredWidth += widthOffset
		desiredHeight += heightOffset
	}

	_ = w.hooks.ExecuteInThread(func() {
		w.state.SetWindowFlags(w.hwnd, func(f *WindowFlags) { f.Set(Maximized, false) })
	})
	if w.isClosed() {
		return ErrWindowClosed
	}

	return setInnerSizePhysical(w.hwnd, desiredWidth, desiredHeight, windowFlags.Contains(MarkerDecorations), w.life.open)
}

func (w *Window) reapplyInnerSize(oldConstraints tao.WindowSizeConstraints, change uint64) error {
	size, err := w.InnerSize()
	if err != nil {
		w.restoreConstraintsIfCurrent(oldConstraints, change)
		return err
	}
	if err := w.SetInnerSize(size); err != nil {
		if !errors.Is(err, ErrWindowClosed) {
			w.restoreConstraintsIfCurrent(oldConstraints, change)
		}
		return err
	}
	return nil
}

func (w *Window) restoreConstraintsIfCurrent(old tao.WindowSizeConstraints, change uint64) {
	w.state.mu.Lock()
	if w.state.constraintChanges == change {
		w.state.sizeConstraints = old
	}
	w.state.mu.Unlock()
}

// SetMinInnerSize sets or clears (nil) the minimum inner size constraint.
func (w *Window) SetMinInnerSize(size dpi.Size) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()

	var minW, minH dpi.PixelUnit
	if size != nil {
		minW, minH = tao.ExtractWidthHeight(size)
	}

	w.state.mu.Lock()
	old := w.state.sizeConstraints
	w.state.sizeConstraints.MinWidth = minW
	w.state.sizeConstraints.MinHeight = minH
	w.state.constraintChanges++
	change := w.state.constraintChanges
	w.state.mu.Unlock()

	return w.reapplyInnerSize(old, change)
}

// SetMaxInnerSize sets or clears (nil) the maximum inner size constraint.
func (w *Window) SetMaxInnerSize(size dpi.Size) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()

	var maxW, maxH dpi.PixelUnit
	if size != nil {
		maxW, maxH = tao.ExtractWidthHeight(size)
	}

	w.state.mu.Lock()
	old := w.state.sizeConstraints
	w.state.sizeConstraints.MaxWidth = maxW
	w.state.sizeConstraints.MaxHeight = maxH
	w.state.constraintChanges++
	change := w.state.constraintChanges
	w.state.mu.Unlock()

	return w.reapplyInnerSize(old, change)
}

// SetInnerSizeConstraints replaces the window size constraints and re-checks them.
func (w *Window) SetInnerSizeConstraints(constraints tao.WindowSizeConstraints) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()

	w.state.mu.Lock()
	old := w.state.sizeConstraints
	w.state.sizeConstraints = constraints
	w.state.constraintChanges++
	change := w.state.constraintChanges
	w.state.mu.Unlock()

	return w.reapplyInnerSize(old, change)
}

// ScaleFactor returns the cached scale factor (updated by WM_DPICHANGED).
func (w *Window) ScaleFactor() float64 {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()
	return w.state.scaleFactor
}

// applySizeConstraints fills mmi from WindowState.sizeConstraints, matching the
// WM_GETMINMAXINFO branch of event_loop.rs. The window procedure
// calls it.
func (w *Window) applySizeConstraints(mmi *MINMAXINFO) error {
	w.state.mu.Lock()
	windowFlags := w.state.windowFlags
	sizeConstraints := w.state.sizeConstraints
	scaleFactor := w.state.scaleFactor
	w.state.mu.Unlock()

	isDecorated := windowFlags.Contains(MarkerDecorations)
	var widthOffset, heightOffset int32
	if windowFlags.UndecoratedWithShadows() && (sizeConstraints.HasMin() || sizeConstraints.HasMax()) {
		var err error
		widthOffset, heightOffset, err = windowSizeOffsets(w.hwnd)
		if err != nil {
			return err
		}
	}

	if sizeConstraints.HasMin() {
		minWUnit := sizeConstraints.MinWidth
		if minWUnit == nil {
			minWUnit = dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: sys.GetSystemMetrics(SM_CXMINTRACK)}}
		}
		minHUnit := sizeConstraints.MinHeight
		if minHUnit == nil {
			minHUnit = dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: sys.GetSystemMetrics(SM_CYMINTRACK)}}
		}
		minW, err := minWUnit.ToPhysicalU32(scaleFactor)
		if err != nil {
			return err
		}
		minH, err := minHUnit.ToPhysicalU32(scaleFactor)
		if err != nil {
			return err
		}
		adj := adjustSize(w.hwnd, tao.PhysicalSize{Width: minW.Value, Height: minH.Value}, isDecorated)
		mmi.PtMinTrackSize = POINT{
			X: int32(adj.Width) + widthOffset,
			Y: int32(adj.Height) + heightOffset,
		}
	}
	if sizeConstraints.HasMax() {
		maxWUnit := sizeConstraints.MaxWidth
		if maxWUnit == nil {
			maxWUnit = dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: sys.GetSystemMetrics(SM_CXMAXTRACK)}}
		}
		maxHUnit := sizeConstraints.MaxHeight
		if maxHUnit == nil {
			maxHUnit = dpi.PhysicalPixelUnit{Unit: dpi.PhysicalUnit{Value: sys.GetSystemMetrics(SM_CYMAXTRACK)}}
		}
		maxW, err := maxWUnit.ToPhysicalU32(scaleFactor)
		if err != nil {
			return err
		}
		maxH, err := maxHUnit.ToPhysicalU32(scaleFactor)
		if err != nil {
			return err
		}
		adj := adjustSize(w.hwnd, tao.PhysicalSize{Width: maxW.Value, Height: maxH.Value}, isDecorated)
		mmi.PtMaxTrackSize = POINT{
			X: int32(adj.Width) + widthOffset,
			Y: int32(adj.Height) + heightOffset,
		}
	}
	return nil
}

// SetResizable sets whether the user can resize the window.
func (w *Window) SetResizable(resizable bool) { w.setFlag(Resizable, resizable) }

// SetMinimizable enables the minimize button.
func (w *Window) SetMinimizable(minimizable bool) { w.setFlag(Minimizable, minimizable) }

// SetMaximizable enables the maximize button.
func (w *Window) SetMaximizable(maximizable bool) { w.setFlag(Maximizable, maximizable) }

// SetClosable enables the close button.
func (w *Window) SetClosable(closable bool) { w.setFlag(Closable, closable) }

// SetIgnoreCursorEvents makes the window transparent to the mouse.
func (w *Window) SetIgnoreCursorEvents(ignore bool) { w.setFlag(IgnoreCursorEvent, ignore) }

// SetMinimized minimizes or restores the window.
func (w *Window) SetMinimized(minimized bool) {
	if !w.begin() {
		return
	}
	defer w.end()

	isMinimized := w.IsMinimized()

	_ = w.hooks.ExecuteInThread(func() {
		if w.isClosed() {
			return
		}
		w.state.SetWindowFlagsInPlace(func(f *WindowFlags) { f.Set(Minimized, isMinimized) })
		w.state.SetWindowFlags(w.hwnd, func(f *WindowFlags) { f.Set(Minimized, minimized) })
	})
}

// SetMaximized maximizes or restores the window.
func (w *Window) SetMaximized(maximized bool) { w.setFlag(Maximized, maximized) }

// IsMaximized reports whether the window is maximized.
func (w *Window) IsMaximized() bool { return w.hasFlag(Maximized) }

// IsAlwaysOnTop reports whether the window stays above others.
func (w *Window) IsAlwaysOnTop() bool { return w.hasFlag(AlwaysOnTop) }

// IsMinimized reports whether the window is minimized.
func (w *Window) IsMinimized() bool {
	if !w.begin() {
		return false
	}
	defer w.end()

	return sys.IsIconic(w.hwnd)
}

// IsResizable reports whether the user can resize the window.
func (w *Window) IsResizable() bool { return w.hasFlag(Resizable) }

// IsMinimizable reports whether the minimize button is enabled.
func (w *Window) IsMinimizable() bool { return w.hasFlag(Minimizable) }

// IsMaximizable reports whether the maximize button is enabled.
func (w *Window) IsMaximizable() bool { return w.hasFlag(Maximizable) }

// IsClosable reports whether the close button is enabled.
func (w *Window) IsClosable() bool { return w.hasFlag(Closable) }

// IsDecorated reports whether the window has a native frame.
func (w *Window) IsDecorated() bool { return w.hasFlag(MarkerDecorations) }

// IsVisible reports whether the window is visible according to IsWindowVisible.
func (w *Window) IsVisible() bool {
	if !w.begin() {
		return false
	}
	defer w.end()

	return isVisible(w.hwnd)
}

// Fullscreen returns the fullscreen mode, nil for none.
func (w *Window) Fullscreen() *Fullscreen { return w.state.Fullscreen() }

// FullscreenTao returns a retained tao.Fullscreen copy of the current fullscreen
// mode. If Exclusive is non-nil, the caller owns that VideoMode handle and must
// call Exclusive.Close() when done.
func (w *Window) FullscreenTao() *tao.Fullscreen {
	w.state.mu.Lock()
	fs := w.state.fullscreen.clone()
	var modeClone tao.VideoMode
	if fs.isExclusive() && w.state.fullscreenMode.Inner() != nil {
		modeClone = w.state.fullscreenMode.Clone()
	}
	w.state.mu.Unlock()

	if fs == nil {
		return nil
	}
	if fs.isExclusive() {
		if modeClone.Inner() != nil {
			return &tao.Fullscreen{Exclusive: &modeClone}
		}
		wrapped := fs.Exclusive.ToTaoVideoMode()
		return &tao.Fullscreen{Exclusive: &wrapped}
	}
	if fs.Monitor != 0 {
		mh := fs.Monitor.ToTaoMonitorHandle()
		return &tao.Fullscreen{Monitor: &mh}
	}
	return &tao.Fullscreen{}
}

// SetFullscreen enters, changes or (nil) leaves fullscreen. It keeps no reference
// to its argument.
//
// Upstream panics when the monitor of the display mode is gone or the mode cannot
// be changed. Here the previous fullscreen state is kept and the error is returned.
func (w *Window) SetFullscreen(fullscreen *Fullscreen) error {
	return w.setFullscreenInternal(fullscreen, tao.VideoMode{})
}

// SetFullscreenTao enters, changes or (nil) leaves fullscreen using the shared
// tao.Fullscreen type. When Exclusive is set, it clones the VideoMode handle and
// checks for an empty handle before touching state or calling Windows.
func (w *Window) SetFullscreenTao(fullscreen *tao.Fullscreen) error {
	if fullscreen == nil {
		return w.setFullscreenInternal(nil, tao.VideoMode{})
	}
	if fullscreen.IsExclusive() {
		cloned := fullscreen.Exclusive.Clone()
		if cloned.Inner() == nil {
			return ErrEmptyHandle
		}
		vm, ok := videoModeFromPlatform(cloned.Inner())
		if !ok {
			cloned.Close()
			return ErrInvalidVideoMode
		}
		return w.setFullscreenInternal(&Fullscreen{Exclusive: vm}, cloned)
	}
	var mh MonitorHandle
	if fullscreen.Monitor != nil && fullscreen.Monitor.Inner() != nil {
		m, ok := monitorHandleFromPlatform(fullscreen.Monitor.Inner())
		if !ok {
			return ErrInvalidMonitor
		}
		mh = m
	}
	return w.setFullscreenInternal(&Fullscreen{Monitor: mh}, tao.VideoMode{})
}

// setFullscreenInternal takes over newMode.
func (w *Window) setFullscreenInternal(fullscreen *Fullscreen, newMode tao.VideoMode) error {
	if !w.begin() {
		newMode.Close()
		return ErrWindowClosed
	}
	defer w.end()

	w.state.mu.Lock()
	oldFullscreen := w.state.fullscreen

	// Return if we already in the same fullscreen mode
	if oldFullscreen.equal(fullscreen) {
		w.state.mu.Unlock()
		newMode.Close()
		return nil
	}
	// Return if saved Borderless(monitor) is the same as current monitor when requested fullscreen is Borderless(None)
	if oldFullscreen.isBorderless() && oldFullscreen.Monitor != 0 &&
		fullscreen.isBorderless() && fullscreen.Monitor == 0 &&
		oldFullscreen.Monitor == currentMonitor(w.hwnd) {
		w.state.mu.Unlock()
		newMode.Close()
		return nil
	}

	fullscreen = fullscreen.clone()
	oldMode := w.state.fullscreenMode
	w.state.fullscreen = fullscreen
	w.state.fullscreenMode = newMode
	w.state.fullscreenChanges++
	change := w.state.fullscreenChanges
	w.state.mu.Unlock()

	// superseded reports that another SetFullscreen ran meanwhile, from a handler of
	// one of the messages the calls below send. Upstream runs handlers only after
	// this method has returned, so there the later change also wins.
	superseded := func() bool {
		w.state.mu.Lock()
		defer w.state.mu.Unlock()
		return w.state.fullscreenChanges != change
	}
	keepOld := func() {
		var toClose tao.VideoMode
		w.state.mu.Lock()
		if w.state.fullscreenChanges == change {
			toClose = w.state.fullscreenMode
			w.state.fullscreen = oldFullscreen
			w.state.fullscreenMode = oldMode
			oldMode = tao.VideoMode{}
		}
		w.state.mu.Unlock()
		toClose.Close()
	}

	defer func() { oldMode.Close() }()
	ran := false
	var err error
	notRun := w.hooks.ExecuteInThread(func() {
		ran = true
		if w.isClosed() {
			err = ErrWindowClosed
			keepOld()
			return
		}
		if err = changeVideoMode(oldFullscreen, fullscreen); err != nil {
			keepOld()
			return
		}
		if w.isClosed() {
			err = ErrWindowClosed
			return
		}

		// There are some scenarios where calling ChangeDisplaySettingsExW takes long
		// enough to execute that the DWM thinks our program has frozen and takes over
		// our program's window. When that happens, the SetWindowPos call below gets
		// eaten and the window doesn't get set to the proper fullscreen position.
		//
		// Calling PeekMessageW here notifies Windows that our process is still running
		// fine, taking control back from the DWM and ensuring that the SetWindowPos call
		// below goes through.
		sys.PeekMessageNoRemove()
		// It also delivers messages other threads have sent, and changing the display
		// mode sends some of its own.
		if w.isClosed() {
			err = ErrWindowClosed
			return
		}
		if superseded() {
			return
		}

		// Update window style
		w.state.SetWindowFlags(w.hwnd, func(f *WindowFlags) {
			f.Set(MarkerExclusiveFullscreen, fullscreen.isExclusive())
			f.Set(MarkerBorderlessFullscreen, fullscreen.isBorderless())
		})
		if w.isClosed() {
			err = ErrWindowClosed
			return
		}
		if superseded() {
			return
		}

		// Update window bounds
		if fullscreen != nil {
			// Save window bounds before entering fullscreen
			placement, _ := sys.GetWindowPlacement(w.hwnd)
			w.state.mu.Lock()
			w.state.savedWindow = &SavedWindow{Placement: placement}
			w.state.mu.Unlock()

			monitor := fullscreen.Monitor
			switch {
			case fullscreen.isExclusive():
				monitor = fullscreen.Exclusive.Monitor
			case monitor == 0:
				monitor = currentMonitor(w.hwnd)
			}

			position := monitor.Position()
			size := monitor.Size()

			sys.SetWindowPos(w.hwnd, 0, position.X, position.Y, int32(size.Width), int32(size.Height),
				SWP_ASYNCWINDOWPOS|SWP_NOZORDER)
			if w.isClosed() {
				err = ErrWindowClosed
				return
			}
			sys.InvalidateRgn(w.hwnd)
		} else {
			w.state.mu.Lock()
			saved := w.state.savedWindow
			w.state.savedWindow = nil
			w.state.mu.Unlock()
			if saved != nil {
				sys.SetWindowPlacement(w.hwnd, saved.Placement)
				if w.isClosed() {
					err = ErrWindowClosed
					return
				}
				sys.InvalidateRgn(w.hwnd)
			}
		}

		if superseded() {
			return
		}
		if w.hooks.TaskbarMarkFullscreen != nil {
			w.hooks.TaskbarMarkFullscreen(w.hwnd, fullscreen != nil)
			if w.isClosed() {
				err = ErrWindowClosed
			}
		}
	})
	if !ran {
		keepOld()
	}
	return cmp.Or(err, notRun)
}

// changeVideoMode changes the video mode if we're transitioning to or from
// exclusive fullscreen.
func changeVideoMode(old, fullscreen *Fullscreen) error {
	var res int32
	switch {
	case fullscreen.isExclusive():
		mode := fullscreen.Exclusive
		// Without a name Windows would change the primary display instead.
		displayName, err := mode.Monitor.nativeIdentifier()
		if err != nil {
			return err
		}
		res = sys.ChangeDisplaySettingsEx(displayName, &mode.NativeVideoMode, CDS_FULLSCREEN)
	case old.isExclusive():
		res = sys.ChangeDisplaySettingsEx(nil, nil, CDS_FULLSCREEN)
	default:
		return nil
	}
	if res != DISP_CHANGE_SUCCESSFUL {
		return fmt.Errorf("ChangeDisplaySettingsExW failed with code %d", res)
	}
	return nil
}

// SetDecorations shows or hides the native frame.
func (w *Window) SetDecorations(decorations bool) { w.setFlag(MarkerDecorations, decorations) }

// SetAlwaysOnBottom keeps the window below others.
func (w *Window) SetAlwaysOnBottom(alwaysOnBottom bool) { w.setFlag(AlwaysOnBottom, alwaysOnBottom) }

// SetAlwaysOnTop keeps the window above others.
func (w *Window) SetAlwaysOnTop(alwaysOnTop bool) { w.setFlag(AlwaysOnTop, alwaysOnTop) }

// SetRTL mirrors the window layout.
func (w *Window) SetRTL(rtl bool) { w.setFlag(RightToLeftLayout, rtl) }

// AvailableMonitors is Window::available_monitors.
func (w *Window) AvailableMonitors() []MonitorHandle { return AvailableMonitors() }

// PrimaryMonitor is Window::primary_monitor.
func (w *Window) PrimaryMonitor() (MonitorHandle, bool) { return PrimaryMonitor(), true }

// MonitorFromPoint is Window::monitor_from_point.
func (w *Window) MonitorFromPoint(x, y float64) (MonitorHandle, bool) { return FromPoint(x, y) }

// CurrentMonitor is Window::current_monitor.
func (w *Window) CurrentMonitor() (MonitorHandle, bool) {
	if !w.begin() {
		return 0, false
	}
	defer w.end()

	return currentMonitor(w.hwnd), true
}

// SetWindowIcon sets or clears (nil) the small (titlebar) window icon.
// The caller retains ownership of icon; this clones it and checks for an empty
// handle after cloning.
func (w *Window) SetWindowIcon(icon *tao.Icon) error {
	return w.setIcon(icon, ICON_SMALL)
}

// SetTaskbarIcon sets or clears (nil) the big (taskbar) window icon.
// The caller retains ownership of icon; this clones it and checks for an empty
// handle after cloning.
func (w *Window) SetTaskbarIcon(icon *tao.Icon) error {
	return w.setIcon(icon, ICON_BIG)
}

func (w *Window) setIcon(icon *tao.Icon, iconType uintptr) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()

	cloned, handle, err := cloneIcon(icon)
	if err != nil {
		return err
	}
	slot := &w.state.windowIcon
	if iconType == ICON_BIG {
		slot = &w.state.taskbarIcon
	}
	return w.install(slot, cloned, handle, iconType)
}

// cloneIcon returns a handle of its own to icon and the HICON in it, both empty for
// nil.
func cloneIcon(icon *tao.Icon) (tao.Icon, HICON, error) {
	if icon == nil {
		return tao.Icon{}, 0, nil
	}
	cloned := icon.Clone()
	if cloned.Inner() == nil {
		return tao.Icon{}, 0, ErrEmptyHandle
	}
	raw, ok := cloned.Inner().(WinIconHandle)
	if !ok {
		cloned.Close()
		return tao.Icon{}, 0, ErrInvalidIcon
	}
	return cloned, raw.AsRawHandle(), nil
}

// SetUndecoratedShadow toggles the drop shadow for an undecorated window.
func (w *Window) SetUndecoratedShadow(shadow bool) { w.setFlag(MarkerUndecoratedShadow, shadow) }

// HasUndecoratedShadow reports whether MarkerUndecoratedShadow is set.
func (w *Window) HasUndecoratedShadow() bool { return w.hasFlag(MarkerUndecoratedShadow) }

// SetContentProtection sets the window display affinity.
func (w *Window) SetContentProtection(enabled bool) {
	if !w.begin() {
		return
	}
	defer w.end()

	affinity := WDA_NONE
	if enabled {
		affinity = WDA_EXCLUDEFROMCAPTURE
	}
	sys.SetWindowDisplayAffinity(w.hwnd, affinity)
}

// SetEnable is WindowExtWindows::set_enable: enables or disables mouse and
// keyboard input to the window.
func (w *Window) SetEnable(enabled bool) {
	if !w.begin() {
		return
	}
	defer w.end()
	sys.EnableWindow(w.hwnd, enabled)
}

// SetSkipTaskbar stores skip_taskbar and calls Hooks.SetSkipTaskbar when set,
// otherwise calls defaultSkipTaskbar (Taskbar.applySkipTaskbarHWND), which
// matches tao 0.37.3 src/platform_impl/windows/window.rs:1555-1564.
// State is recorded before the COM call so a later TaskbarCreated message
// replays skip_taskbar=true even if the taskbar did not exist yet.
func (w *Window) SetSkipTaskbar(skip bool) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()

	w.state.mu.Lock()
	w.state.skipTaskbar = skip
	w.state.mu.Unlock()
	if w.hooks.SetSkipTaskbar != nil {
		if err := w.hooks.SetSkipTaskbar(w.hwnd, skip); err != nil {
			return err
		}
		if w.isClosed() {
			return ErrWindowClosed
		}
		return nil
	}
	return defaultSkipTaskbar().applySkipTaskbar(w, skip)
}

// SetBackgroundColor stores background_color and forces a repaint.
func (w *Window) SetBackgroundColor(color *tao.RGBA) {
	if !w.begin() {
		return
	}
	defer w.end()

	var copied *tao.RGBA
	if color != nil {
		c := *color
		copied = &c
	}
	w.state.mu.Lock()
	w.state.backgroundColor = copied
	w.state.mu.Unlock()

	sys.InvalidateRect(w.hwnd, true)
	sys.UpdateWindow(w.hwnd)
}

// Theme returns the current window theme.
func (w *Window) Theme() tao.Theme {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()
	return w.state.currentTheme
}

// SetTheme sets preferred_theme and sends ChangeThemeMsgID if it changed.
func (w *Window) SetTheme(theme *tao.Theme) {
	if !w.begin() {
		return
	}
	defer w.end()

	w.state.mu.Lock()
	if equalThemePtr(w.state.preferredTheme, theme) {
		w.state.mu.Unlock()
		return
	}
	if theme != nil {
		t := *theme
		w.state.preferredTheme = &t
	} else {
		w.state.preferredTheme = nil
	}
	w.state.mu.Unlock()

	sys.SendMessage(w.hwnd, ChangeThemeMsgID(), 0, 0)
}

func equalThemePtr(a, b *tao.Theme) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// positionOnMonitor converts position to physical pixels with the scale factor of
// a monitor and returns it with its distance to the monitor's origin, or false if
// the monitor doesn't contain it. A dpi of 0 is an error.
func positionOnMonitor(position tao.Position, dpi uint32, origin tao.PhysicalPosition, size tao.PhysicalSize, frameThickness int32) (tao.PhysicalPosition, float64, bool, error) {
	p, err := position.ToPhysical(dpiToScaleFactor(dpi))
	if err != nil {
		return tao.PhysicalPosition{}, 0, false, err
	}
	return positionOnMonitorPhysical(p, origin, size, frameThickness)
}

func positionOnMonitorDPI(position dpi.Position, dpiVal uint32, origin tao.PhysicalPosition, size tao.PhysicalSize, frameThickness int32) (tao.PhysicalPosition, float64, bool, error) {
	p, err := position.ToPhysicalI32(dpiToScaleFactor(dpiVal))
	if err != nil {
		return tao.PhysicalPosition{}, 0, false, err
	}
	return positionOnMonitorPhysical(tao.PhysicalPosition{X: p.X, Y: p.Y}, origin, size, frameThickness)
}

func positionOnMonitorPhysical(p, origin tao.PhysicalPosition, size tao.PhysicalSize, frameThickness int32) (tao.PhysicalPosition, float64, bool, error) {
	x, y, width, height := origin.X, origin.Y, int32(size.Width), int32(size.Height)

	// Only the starting position x needs to be accounted
	if x <= p.X+frameThickness && p.X <= x+width && y <= p.Y && p.Y <= y+height {
		dx := float64(p.X-x) * float64(p.X-x)
		dy := float64(p.Y-y) * float64(p.Y-y)
		return p, math.Sqrt(dx + dy), true, nil
	}
	return tao.PhysicalPosition{}, 0, false, nil
}

// postToThread runs f on the thread of the window, later if this is another one. f does
// not run if the window has been closed by then: its handle can belong to another one,
// and the cursor to a window that is still there.
func (w *Window) postToThread(f func()) {
	post := w.hooks.PostToThread
	if post == nil {
		post = w.hooks.ExecuteInThread
	}
	_ = post(func() {
		if w.begin() {
			defer w.end()
			f()
		}
	})
}

// SetCursorIcon is set_cursor_icon.
func (w *Window) SetCursorIcon(cursor tao.CursorIcon) {
	if !w.begin() {
		return
	}
	defer w.end()

	w.state.mu.Lock()
	w.state.mouse.Cursor = cursor
	w.state.mu.Unlock()
	w.postToThread(func() {
		// Without such a cursor this hides it, as upstream.
		sys.SetCursor(sys.LoadCursor(toWindowsCursor(cursor)))
	})
}

// SetCursorGrab is set_cursor_grab.
func (w *Window) SetCursorGrab(grab bool) error {
	return w.setCursorFlags(func(f *CursorFlags) { f.Set(CursorGrabbed, grab) })
}

// SetCursorVisible is set_cursor_visible. As upstream, it does not report an error.
func (w *Window) SetCursorVisible(visible bool) {
	_ = w.setCursorFlags(func(f *CursorFlags) { f.Set(CursorHidden, !visible) })
}

func (w *Window) setCursorFlags(f func(*CursorFlags)) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()

	var err error
	notRun := w.hooks.ExecuteInThread(func() {
		if w.isClosed() {
			err = ErrWindowClosed
			return
		}
		// Locked during the native calls, as upstream. They only post messages.
		w.state.mu.Lock()
		defer w.state.mu.Unlock()
		err = w.state.mouse.SetCursorFlags(w.hwnd, f)
	})
	return cmp.Or(err, notRun)
}

// CursorPosition is cursor_position, in screen coordinates.
func (w *Window) CursorPosition() (dpi.PhysicalPositionF64, error) { return cursorPosition() }

// SetCursorPosition is set_cursor_position, relative to the client area.
func (w *Window) SetCursorPosition(position dpi.Position) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()

	phys, err := position.ToPhysicalI32(w.ScaleFactor())
	if err != nil {
		return err
	}
	point, ok := sys.ClientToScreen(w.hwnd, POINT{X: phys.X, Y: phys.Y})
	if !ok {
		return errors.New("ClientToScreen failed")
	}
	return sys.SetCursorPos(point.X, point.Y)
}

// handleOSDragging is handle_os_dragging. The window procedure ends the drag at
// WM_EXITSIZEMOVE.
//
// Upstream tao 0.37.3 (src/platform_impl/windows/window.rs:503-517) passes the address
// of a local POINTS value in lParam instead of packing the X/Y coordinates into lParam.
// That looks wrong because WM_NCLBUTTONDOWN expects screen coordinates in lParam, not
// a pointer. Windows reads the low and high 16-bit words of that address as a point far
// from the cursor, so DefWindowProcW enters the move loop (WM_ENTERSIZEMOVE /
// WM_EXITSIZEMOVE) even on a click or double-click. Passing the real coordinates skipped
// the move loop on double-click, left state.dragging stuck true, leaked mouseup(1) and
// click(1) on the next double-click, and left the system menu stale. Match upstream here
// for both drag_window and drag_resize_window; keep points live over PostMessage.
func (w *Window) handleOSDragging(hitTest uint32) {
	if !w.begin() {
		return
	}
	defer w.end()

	w.postToThread(func() {
		w.state.mu.Lock()
		dragging := w.state.dragging
		w.state.dragging = true
		w.state.mu.Unlock()
		if dragging {
			return
		}

		pos, _ := sys.GetCursorPos()
		points := struct{ X, Y int16 }{X: int16(pos.X), Y: int16(pos.Y)}

		// ReleaseCapture needs to execute on the main thread
		sys.ReleaseCapture()
		if w.isClosed() {
			return
		}
		sys.PostMessage(w.hwnd, WM_NCLBUTTONDOWN, uintptr(hitTest), uintptr(unsafe.Pointer(&points)))
		runtime.KeepAlive(&points)
	})
}

// DragWindow is drag_window.
func (w *Window) DragWindow() { w.handleOSDragging(HTCAPTION) }

// DragResizeWindow is drag_resize_window.
func (w *Window) DragResizeWindow(direction tao.ResizeDirection) {
	w.handleOSDragging(resizeDirectionToWin32(direction))
}

// BeginResizeDrag is begin_resize_drag.
func (w *Window) BeginResizeDrag(edge uintptr, button uint32, x, y int32) {
	if !w.begin() {
		return
	}
	defer w.end()

	sys.ReleaseCapture()
	if w.isClosed() {
		return
	}
	sys.PostMessage(w.hwnd, button, edge, makeLParam(int16(x), int16(y)))
}

// resizeDirectionToWin32 is ResizeDirection::to_win32.
func resizeDirectionToWin32(direction tao.ResizeDirection) uint32 {
	switch direction {
	case tao.ResizeDirectionEast:
		return HTRIGHT
	case tao.ResizeDirectionNorth:
		return HTTOP
	case tao.ResizeDirectionNorthEast:
		return HTTOPRIGHT
	case tao.ResizeDirectionNorthWest:
		return HTTOPLEFT
	case tao.ResizeDirectionSouth:
		return HTBOTTOM
	case tao.ResizeDirectionSouthEast:
		return HTBOTTOMRIGHT
	case tao.ResizeDirectionSouthWest:
		return HTBOTTOMLEFT
	default: // West
		return HTLEFT
	}
}

// setIMEPositionPhysical is set_ime_position_physical. Setting the first form sends
// messages. If the window is closed in one of them, the second is left out, where
// upstream goes on. The context is released in any case.
func (w *Window) setIMEPositionPhysical(x, y int32) {
	if sys.GetSystemMetrics(SM_IMMENABLED) == 0 {
		return
	}
	himc := kbdSys.ImmGetContext(w.hwnd)
	defer func() { kbdSys.ImmReleaseContext(w.hwnd, himc) }()
	sys.ImmSetCompositionWindow(himc, COMPOSITIONFORM{DwStyle: CFS_POINT, PtCurrentPos: POINT{X: x, Y: y}})
	if w.isClosed() {
		return
	}
	// The composition form only moves the composition window; the candidate list has its
	// own form and stays where it was until it is given one.
	sys.ImmSetCandidateWindow(himc, CANDIDATEFORM{DwIndex: 0, DwStyle: CFS_CANDIDATEPOS, PtCurrentPos: POINT{X: x, Y: y}})
}

// SetImePosition is set_ime_position.
func (w *Window) SetImePosition(spot dpi.Position) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()

	phys, err := spot.ToPhysicalI32(w.ScaleFactor())
	if err != nil {
		return err
	}
	w.setIMEPositionPhysical(phys.X, phys.Y)
	if w.isClosed() {
		return ErrWindowClosed
	}
	return nil
}

// RequestUserAttention is request_user_attention. nil ends the request.
func (w *Window) RequestUserAttention(requestType *tao.UserAttentionType) {
	if !w.begin() {
		return
	}
	defer w.end()

	// active window could be minimized, so we skip requesting attention if it is not
	// minimized
	if w.hwnd == sys.GetActiveWindow() && !w.hasFlag(Minimized) {
		return
	}
	flags, count := FLASHW_STOP, uint32(0)
	if requestType != nil {
		switch *requestType {
		case tao.UserAttentionTypeCritical:
			flags, count = FLASHW_ALL|FLASHW_TIMERNOFG, math.MaxUint32
		case tao.UserAttentionTypeInformational:
			flags, count = FLASHW_TRAY, 4
		}
	}
	w.postToThread(func() { sys.FlashWindowEx(w.hwnd, flags, count) })
}

// ResetDeadKeys is reset_dead_keys.
//
// ToUnicode consumes the dead-key by default, so we are constructing a fake (but valid)
// key input which we can call ToUnicode with.
//
// The dead key belongs to the thread, not to a window. For a closed window this does
// nothing, as the other methods: the key can be meant for the next window.
func (w *Window) ResetDeadKeys() {
	if !w.begin() {
		return
	}
	defer w.end()

	var kbdState [256]byte
	var charBuff [8]uint16
	scancode := sys.MapVirtualKey(uint32(VK_SPACE), MAPVK_VK_TO_VSC)
	sys.ToUnicode(uint32(VK_SPACE), scancode, &kbdState, charBuff[:], 0)
}

// taskbarList is an apartment-bound ITaskbarList4. As in tao window.rs
// 1003-1046, acquire it for one update on the event loop thread. There is no
// HrInit, TaskbarButtonCreated listener or replay when Explorer recreates a
// button. Setter failures are ignored. Report activation errors instead of
// unwinding through a window callback.
type taskbarList interface {
	addTab(HWND) error
	deleteTab(HWND) error
	state(HWND, uint32)
	value(HWND, uint64, uint64)
	overlay(HWND, HICON)
	release()
}
// Taskbar wraps ITaskbarList creation and optional per-call STA COM init/uninit.
// Unlike tao's thread_local! COM_INITIALIZED guard (window.rs:1464-1488), Go
// balances each successful CoInitializeSTA with CoUninitialize after releasing
// the COM object and before unlocking the OS thread.
type Taskbar struct {
	open      func() (taskbarList, error)
	initCOM   func() (bool, error)
	uninitCOM func()
}

// SetSkipTaskbar stores skip_taskbar, calls ITaskbarList::DeleteTab (skip=true)
// or AddTab (skip=false), and releases the COM object before returning,
// matching tao 0.37.3 src/platform_impl/windows/window.rs:1555-1564.
// State is saved before the COM call so TaskbarCreated can replay it if the
// shell taskbar does not exist yet.
func (t Taskbar) SetSkipTaskbar(w *Window, skip bool) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()
	w.state.mu.Lock()
	w.state.skipTaskbar = skip
	w.state.mu.Unlock()
	return t.applySkipTaskbar(w, skip)
}

func (t Taskbar) applySkipTaskbar(w *Window, skip bool) error {
	return t.applySkipTaskbarHWND(w.hwnd, skip, w.isClosed)
}

func (t Taskbar) applySkipTaskbarHWND(hwnd HWND, skip bool, closed func() bool) error {
	if t.open == nil {
		return nil
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if t.initCOM != nil {
		initialized, err := t.initCOM()
		if err != nil {
			return err
		}
		if initialized && t.uninitCOM != nil {
			defer t.uninitCOM()
		}
	}
	list, err := t.open()
	if err != nil {
		return err
	}
	defer list.release()
	if closed != nil && closed() {
		return ErrWindowClosed
	}
	if hi, ok := list.(interface{ hrInit() error }); ok {
		if err := hi.hrInit(); err != nil {
			return err
		}
	}
	if skip {
		err = list.deleteTab(hwnd)
	} else {
		err = list.addTab(hwnd)
	}
	if err != nil {
		return err
	}
	if closed != nil && closed() {
		return ErrWindowClosed
	}
	return nil
}

// SetProgressBar sends state before value. Activation or a setter can pump
// messages and destroy this HWND. Never continue with a recycled handle.
func (t Taskbar) SetProgressBar(w *Window, p tao.ProgressBarState) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()
	list, err := t.open()
	if err != nil {
		return err
	}
	defer list.release()
	if w.isClosed() {
		return ErrWindowClosed
	}
	if p.State != nil {
		flag := map[tao.ProgressState]uint32{tao.ProgressStateNone: 0, tao.ProgressStateIndeterminate: 1, tao.ProgressStateNormal: 2, tao.ProgressStateError: 4, tao.ProgressStatePaused: 8}[*p.State]
		list.state(w.hwnd, flag)
	}
	if p.Progress != nil {
		if w.isClosed() {
			return ErrWindowClosed
		}
		list.value(w.hwnd, min(*p.Progress, 100), 100)
	}
	return nil
}

// SetOverlayIcon lends the handle to the shell until SetOverlayIcon returns.
func (t Taskbar) SetOverlayIcon(w *Window, icon *tao.Icon) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()
	held, h, err := cloneIcon(icon)
	if err != nil {
		return err
	}
	defer held.Close()
	list, err := t.open()
	if err != nil {
		return err
	}
	defer list.release()
	if w.isClosed() {
		return ErrWindowClosed
	}
	list.overlay(w.hwnd, h)
	return nil
}

// WithLiveWindow keeps the window's state until a paint operation returns.
// The callback checks live again after calls that can dispatch messages.
func (w *Window) WithLiveWindow(fn func(HWND, func() bool) error) error {
	if !w.begin() {
		return ErrWindowClosed
	}
	defer w.end()
	return fn(w.hwnd, func() bool { return !w.isClosed() })
}
