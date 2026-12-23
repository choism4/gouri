// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/window_state.rs.

package windows

import (
	"sync"

	"github.com/choism4/gouri/internal/port/tao"
)

// WindowState is what the window procedure and the Window methods share.
//
// Upstream wraps the whole struct in Arc<Mutex<..>>; here the mutex is a field
// and exported methods take it.
type WindowState struct {
	mu sync.Mutex

	mouse MouseProperties

	// Used by WM_GETMINMAXINFO.
	sizeConstraints tao.WindowSizeConstraints

	windowIcon  iconSlot
	taskbarIcon iconSlot

	savedWindow *SavedWindow
	scaleFactor float64

	skipTaskbar bool

	fullscreen *Fullscreen
	// fullscreenMode holds the owned tao.VideoMode clone when SetFullscreenTao
	// enters Exclusive fullscreen; closed after unlocking when it is replaced and when
	// the window is gone.
	fullscreenMode tao.VideoMode

	currentTheme   tao.Theme
	preferredTheme *tao.Theme

	windowFlags WindowFlags

	modifiersState tao.ModifiersState
	dragging       bool // DragWindow has started a drag that has not ended

	// flagChanges, fullscreenChanges and constraintChanges detect reentrant updates,
	// see SetWindowFlags and SetFullscreen.
	flagChanges       uint64
	fullscreenChanges uint64
	constraintChanges uint64
	dpiChanges        uint64 // counts WM_DPICHANGED with another scale factor

	// life is shared with the Window, nil for a state without one.
	life *lifetime

	// Used by WM_NCACTIVATE, WM_SETFOCUS and WM_KILLFOCUS.
	isActive  bool
	isFocused bool

	backgroundColor *tao.RGBA

	// extraStyle is not in upstream. It holds style bits the owner of the window
	// needs in addition to the ones WindowFlags describes: ApplyDiff rewrites the
	// complete style and would drop them.
	extraStyle uint32
}

// SavedWindow is the placement to go back to when fullscreen ends.
type SavedWindow struct {
	Placement WINDOWPLACEMENT
}

// MouseProperties is the cursor part of WindowState.
type MouseProperties struct {
	Cursor       tao.CursorIcon
	cursorFlags  CursorFlags
	LastPosition *tao.PhysicalPosition
	CaptureCount uint32
}

// CursorFlags is the cursor state of one window.
type CursorFlags uint8

// Cursor flags.
const (
	CursorGrabbed CursorFlags = 1 << iota
	CursorHidden
	CursorInWindow
)

// Contains reports whether every bit of other is set.
func (f CursorFlags) Contains(other CursorFlags) bool { return f&other == other }

// Set adds or removes other.
func (f *CursorFlags) Set(other CursorFlags, value bool) {
	if value {
		*f |= other
	} else {
		*f &^= other
	}
}

// WindowFlags is everything that decides a window's style bits, plus markers.
type WindowFlags uint32

// Window flags. The bit values are the upstream ones.
const (
	Resizable      WindowFlags = 1 << 0
	Visible        WindowFlags = 1 << 1
	OnTaskbar      WindowFlags = 1 << 2
	AlwaysOnTop    WindowFlags = 1 << 3
	NoBackBuffer   WindowFlags = 1 << 4
	Transparent    WindowFlags = 1 << 5
	Child          WindowFlags = 1 << 6
	Maximized      WindowFlags = 1 << 7
	Popup          WindowFlags = 1 << 8
	AlwaysOnBottom WindowFlags = 1 << 9
	Minimizable    WindowFlags = 1 << 10
	Maximizable    WindowFlags = 1 << 11
	Closable       WindowFlags = 1 << 12
	Minimized      WindowFlags = 1 << 13

	IgnoreCursorEvent WindowFlags = 1 << 14

	// Marker flags for fullscreen. They always match WindowState.fullscreen and
	// are included here to make masking easier.
	MarkerExclusiveFullscreen  WindowFlags = 1 << 15
	MarkerBorderlessFullscreen WindowFlags = 1 << 16

	// MarkerRetainStateOnSize stops WM_SIZE from changing the flags. The message
	// carries parameters that normally update them, but while applyDiff runs the
	// point is to make the window match the stored flags, not the reverse.
	MarkerRetainStateOnSize WindowFlags = 1 << 17

	MarkerInSizeMove WindowFlags = 1 << 18

	MarkerDontFocus WindowFlags = 1 << 19

	// MarkerDecorations is a fully decorated window (caption, border, shadow).
	MarkerDecorations WindowFlags = 1 << 20
	// MarkerUndecoratedShadow is the drop shadow of an undecorated window.
	MarkerUndecoratedShadow WindowFlags = 1 << 21

	RightToLeftLayout WindowFlags = 1 << 22

	Focusable WindowFlags = 1 << 23

	ExclusiveFullscreenOrMask = AlwaysOnTop
)

// Contains reports whether every bit of other is set.
func (f WindowFlags) Contains(other WindowFlags) bool { return f&other == other }

// Intersects reports whether any bit of other is set.
func (f WindowFlags) Intersects(other WindowFlags) bool { return f&other != 0 }

// Set adds or removes other.
func (f *WindowFlags) Set(other WindowFlags, value bool) {
	if value {
		*f |= other
	} else {
		*f &^= other
	}
}

// WindowFlags returns the current flags.
func (s *WindowState) WindowFlags() WindowFlags {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.windowFlags
}

// Fullscreen returns the fullscreen mode, nil when the window is not fullscreen.
func (s *WindowState) Fullscreen() *Fullscreen {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fullscreen.clone()
}

// SetWindowFlags changes the flags and makes the native window match. The lock
// is released first: applying the difference sends messages that come back to
// the window procedure, which takes the lock again. Must run on the window's
// thread.
//
// Those messages can also run application hooks, and a hook can change the flags
// again. Upstream delivers events only after this method has returned, so there the
// second change simply comes later. Here it runs in the middle, and the rest of the
// first change would then overwrite its styles: apply it once more at the end.
//
// A hook can also close the window. Then nothing more is applied. On a window that has
// already been closed, this does nothing.
//
// f runs under the lock, as upstream. It may only edit the flags it is given: anything
// that takes the lock again would wait for ever. If f panics, or the window is closed
// or destroyed while it runs, the flags stay as they were.
func (s *WindowState) SetWindowFlags(window HWND, f func(*WindowFlags)) {
	if !s.life.begin() {
		return
	}
	defer s.life.end()

	oldFlags, newFlags, extra, change, ok := s.editFlags(f)
	if !ok {
		return
	}
	oldFlags.applyDiff(window, newFlags, extra, s.life.open)
	for {
		s.mu.Lock()
		nested, current := s.flagChanges != change, s.windowFlags
		change = s.flagChanges
		s.mu.Unlock()
		if !nested || !s.life.open() {
			return
		}
		newFlags.applyDiff(window, current, extra, s.life.open)
		newFlags = current
	}
}

// editFlags stores what f makes of the flags, unless the window has ended by then.
func (s *WindowState) editFlags(f func(*WindowFlags)) (oldFlags, newFlags WindowFlags, extra uint32, change uint64, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	oldFlags, newFlags = s.windowFlags, s.windowFlags
	f(&newFlags)
	if !s.life.open() {
		return 0, 0, 0, 0, false
	}
	s.windowFlags = newFlags
	if oldFlags.mask() != newFlags.mask() {
		s.flagChanges++
	}
	return oldFlags, newFlags, s.extraStyle, s.flagChanges, true
}

// SetWindowFlagsInPlace changes the flags without touching the native window.
func (s *WindowState) SetWindowFlagsInPlace(f func(*WindowFlags)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.windowFlags)
}

// HasActiveFocus reports whether the window is active and has keyboard focus.
func (s *WindowState) HasActiveFocus() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hasActiveFocus()
}

func (s *WindowState) hasActiveFocus() bool { return s.isActive && s.isFocused }

// SetActive updates the active state and returns whether active focus changed.
func (s *WindowState) SetActive(isActive bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.hasActiveFocus()
	s.isActive = isActive
	return old != s.hasActiveFocus()
}

// SetFocused updates the focus state and returns whether active focus changed.
func (s *WindowState) SetFocused(isFocused bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.hasActiveFocus()
	s.isFocused = isFocused
	return old != s.hasActiveFocus()
}

// CursorFlags returns the cursor flags.
func (m *MouseProperties) CursorFlags() CursorFlags { return m.cursorFlags }

// SetCursorFlags changes the cursor flags and applies them. On failure the old
// flags are kept.
func (m *MouseProperties) SetCursorFlags(window HWND, f func(*CursorFlags)) error {
	oldFlags := m.cursorFlags
	f(&m.cursorFlags)
	if err := m.cursorFlags.refreshOSCursor(window); err != nil {
		m.cursorFlags = oldFlags
		return err
	}
	return nil
}

func (f WindowFlags) mask() WindowFlags {
	if f.Contains(MarkerExclusiveFullscreen) {
		f |= ExclusiveFullscreenOrMask
	}
	return f
}

// ToWindowStyles returns the window style and extended style of f.
func (f WindowFlags) ToWindowStyles() (style, styleEx uint32) {
	style = WS_CAPTION | WS_CLIPSIBLINGS | WS_SYSMENU
	styleEx = WS_EX_WINDOWEDGE | WS_EX_ACCEPTFILES
	if f.Contains(Resizable) {
		style |= WS_SIZEBOX
	}
	if f.Contains(Maximizable) {
		style |= WS_MAXIMIZEBOX
	}
	if f.Contains(Minimizable) {
		style |= WS_MINIMIZEBOX
	}
	if f.Contains(Visible) {
		style |= WS_VISIBLE
	}
	if f.Contains(OnTaskbar) {
		styleEx |= WS_EX_APPWINDOW
	}
	if f.Contains(AlwaysOnTop) {
		styleEx |= WS_EX_TOPMOST
	}
	if f.Contains(NoBackBuffer) {
		styleEx |= WS_EX_NOREDIRECTIONBITMAP
	}
	if f.Contains(Child) {
		style |= WS_CHILD // This is incompatible with WS_POPUP if that gets added eventually.

		// Remove decorations window styles for child
		if !f.Contains(MarkerDecorations) {
			style &^= WS_CAPTION
			styleEx &^= WS_EX_WINDOWEDGE
		}
	}
	if f.Contains(Popup) {
		style |= WS_POPUP
	}
	if f.Contains(Minimized) {
		style |= WS_MINIMIZE
	}
	if f.Contains(Maximized) {
		style |= WS_MAXIMIZE
	}
	if f.Contains(IgnoreCursorEvent) {
		styleEx |= WS_EX_TRANSPARENT | WS_EX_LAYERED
	}
	if f.Intersects(MarkerExclusiveFullscreen | MarkerBorderlessFullscreen) {
		style &^= WS_OVERLAPPEDWINDOW
	}
	if f.Contains(RightToLeftLayout) {
		styleEx |= WS_EX_LAYOUTRTL | WS_EX_RTLREADING | WS_EX_RIGHT
	}
	if !f.Contains(Focusable) {
		styleEx |= WS_EX_NOACTIVATE
	}
	return style, styleEx
}

// ToAdjustedWindowStyles returns the styles to give AdjustWindowRectEx.
func (f WindowFlags) ToAdjustedWindowStyles() (style, styleEx uint32) {
	style, styleEx = f.ToWindowStyles()
	if !f.Contains(MarkerDecorations) {
		style &^= WS_CAPTION | WS_THICKFRAME
	}
	return style, styleEx
}

// applyDiff makes the native window go from f to newFlags. extraStyle is not in
// upstream, see WindowState. Neither is open, which reports whether the window has not
// been closed: every call that can send the window a message is followed by a check, as
// a handler may have closed it.
func (f WindowFlags) applyDiff(window HWND, newFlags WindowFlags, extraStyle uint32, open func() bool) {
	old := f.mask()
	newFlags = newFlags.mask()

	diff := old ^ newFlags
	if diff == 0 {
		return
	}

	if diff.Contains(AlwaysOnTop) {
		after := HWND_NOTOPMOST
		if newFlags.Contains(AlwaysOnTop) {
			after = HWND_TOPMOST
		}
		sys.SetWindowPos(window, after, 0, 0, 0, 0, SWP_ASYNCWINDOWPOS|SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		if !open() {
			return
		}
		sys.InvalidateRgn(window)
	}

	if diff.Contains(AlwaysOnBottom) {
		after := HWND_NOTOPMOST
		if newFlags.Contains(AlwaysOnBottom) {
			after = HWND_BOTTOM
		}
		sys.SetWindowPos(window, after, 0, 0, 0, 0, SWP_ASYNCWINDOWPOS|SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		if !open() {
			return
		}
		sys.InvalidateRgn(window)
	}

	// Skip this if the window is hidden or the window will flash
	if newFlags.Contains(Visible) && (diff.Contains(Maximized) || newFlags.Contains(Maximized)) {
		cmd := SW_RESTORE
		if newFlags.Contains(Maximized) {
			cmd = SW_MAXIMIZE
		}
		sys.ShowWindow(window, cmd)
		if !open() {
			return
		}
	}

	// Minimize operations should execute after maximize for proper window animations
	if diff.Contains(Minimized) {
		cmd := SW_RESTORE
		if newFlags.Contains(Minimized) {
			cmd = SW_MINIMIZE
		}
		sys.ShowWindow(window, cmd)
		if !open() {
			return
		}

		diff &^= Minimized
	}

	if diff.Contains(Closable) || newFlags.Contains(Closable) {
		state := MF_GRAYED
		if newFlags.Contains(Closable) {
			state = MF_ENABLED
		}
		sys.EnableMenuItem(sys.GetSystemMenu(window), SC_CLOSE, MF_BYCOMMAND|state)
	}

	if !newFlags.Contains(Visible) {
		sys.ShowWindow(window, SW_HIDE)
		if !open() {
			return
		}
	}

	if diff != 0 {
		style, styleEx := newFlags.ToWindowStyles()
		style |= extraStyle
		// Remove WS_VISIBLE if we were hidden, this is required for the ShowWindow below to work
		if !old.Contains(Visible) {
			style &^= WS_VISIBLE
		}

		sys.SendMessage(window, SetRetainStateOnSizeMsgID(), 1, 0)
		if !open() {
			return
		}

		// This condition is necessary to avoid having an unrestorable window
		if !newFlags.Contains(Minimized) {
			sys.SetWindowLong(window, GWL_STYLE, style)
			if !open() {
				return
			}
			sys.SetWindowLong(window, GWL_EXSTYLE, styleEx)
			if !open() {
				return
			}
		}

		flags := SWP_NOZORDER | SWP_NOMOVE | SWP_NOSIZE | SWP_FRAMECHANGED

		// We generally don't want style changes here to affect window
		// focus, but for fullscreen windows they must be activated
		// (i.e. focused) so that they appear on top of the taskbar
		if !newFlags.Contains(MarkerExclusiveFullscreen) && !newFlags.Contains(MarkerBorderlessFullscreen) {
			flags |= SWP_NOACTIVATE
		}

		// Refresh the window frame
		sys.SetWindowPos(window, 0, 0, 0, 0, 0, flags)
		if !open() {
			return
		}
		sys.SendMessage(window, SetRetainStateOnSizeMsgID(), 0, 0)
		if !open() {
			return
		}
	}

	// This needs to be after the SetWindowPos above or there will be
	// a title bar flicker on undecorated windows's creation
	if newFlags.Contains(Visible) {
		cmd := SW_SHOW
		if old.Contains(MarkerDontFocus) {
			cmd = SW_SHOWNOACTIVATE
		}
		sys.ShowWindow(window, cmd)
	}
}

// UndecoratedWithShadows reports an undecorated window that has a shadow.
func (f WindowFlags) UndecoratedWithShadows() bool {
	return f.Contains(MarkerUndecoratedShadow) && !f.Contains(MarkerDecorations)
}

// ContainsShadow reports whether the window has a shadow of either kind.
func (f WindowFlags) ContainsShadow() bool {
	return f.Contains(MarkerUndecoratedShadow) || f.Contains(MarkerDecorations)
}

func (f CursorFlags) refreshOSCursor(window HWND) error {
	clientRect, err := getClientRect(window)
	if err != nil {
		return err
	}

	if isFocused(window) {
		var cursorClip *RECT
		if f.Contains(CursorGrabbed) {
			cursorClip = &clientRect
		}

		clip, err := getCursorClip()
		if err != nil {
			return err
		}
		activeCursorClip := &clip
		if getDesktopRect() == clip {
			activeCursorClip = nil
		}

		// We do this check because calling setCursorClip incessantly will flood the event
		// loop with WM_MOUSEMOVE events, and refreshOSCursor is called by SetCursorFlags
		// which at times gets called once every iteration of the eventloop.
		if !sameRect(activeCursorClip, cursorClip) {
			if err := setCursorClip(cursorClip); err != nil {
				return err
			}
		}
	}

	setCursorHidden(f.Contains(CursorInWindow) && f.Contains(CursorHidden))
	return nil
}

// sameRect is the == of two Option<RECT>.
func sameRect(a, b *RECT) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// nextDPIChange starts a change of the scale factor and returns its number.
func (s *WindowState) nextDPIChange() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dpiChanges++
	return s.dpiChanges
}

// lastDPIChange is the number of the newest change of the scale factor.
func (s *WindowState) lastDPIChange() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dpiChanges
}
