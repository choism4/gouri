// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/event_loop.rs: the
// branches of public_window_callback_inner that keep WindowState in step with
// the native window. Each is one method that the window procedure calls.

package windows

import (
	"log/slog"
	"sync"
)

// SetRetainStateOnSizeMsgID is SET_RETAIN_STATE_ON_SIZE_MSG_ID. WPARAM is a bool
// specifying the MarkerRetainStateOnSize flag.
var SetRetainStateOnSizeMsgID = sync.OnceValue(func() uint32 {
	return sys.RegisterWindowMessage("Tao::SetRetainMaximized")
})

// DestroyMsgID is DESTROY_MSG_ID, sent by a Window when it wants to be destroyed by
// the thread that owns it. WPARAM and LPARAM are unused. See Window.OnDestroyMsg.
func DestroyMsgID() uint32 { return destroyMsgID() }

var destroyMsgID = sync.OnceValue(func() uint32 {
	return sys.RegisterWindowMessage("Tao::DestroyMsg")
})

// ChangeThemeMsgID is CHANGE_THEME_MSG_ID, sent when the preferred theme changed.
// WPARAM and LPARAM are unused. Its handler, update_theme, arrives with W2.
func ChangeThemeMsgID() uint32 { return changeThemeMsgID() }

var changeThemeMsgID = sync.OnceValue(func() uint32 {
	return sys.RegisterWindowMessage("Tao::ChangeTheme")
})

// OnEnterSizeMove handles WM_ENTERSIZEMOVE.
func (w *Window) OnEnterSizeMove() {
	w.state.SetWindowFlagsInPlace(func(f *WindowFlags) { f.Set(MarkerInSizeMove, true) })
}

// OnExitSizeMove handles WM_EXITSIZEMOVE. The mouse button message upstream posts
// after a drag it started itself belongs to handle_os_dragging, which is not
// translated yet.
func (w *Window) OnExitSizeMove() {
	w.state.SetWindowFlagsInPlace(func(f *WindowFlags) { f.Set(MarkerInSizeMove, false) })
}

// OnWindowPosChanging handles WM_WINDOWPOSCHANGING: it keeps a fullscreen window
// covering exactly one monitor and an always-on-bottom window at the bottom. The
// window procedure must return 0 without calling DefWindowProcW.
func (w *Window) OnWindowPosChanging(windowPos *WINDOWPOS) {
	if !w.onWindowPosChanging(windowPos) {
		slog.Error("tao: GetWindowRect failed in WM_WINDOWPOSCHANGING", "hwnd", w.hwnd)
	}
}

// onWindowPosChanging returns false if the window rectangle cannot be read. Upstream
// panics then. A window procedure has no caller to return an error to, so the move
// goes on as requested.
func (w *Window) onWindowPosChanging(windowPos *WINDOWPOS) bool {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()

	readable := true
	if fullscreen := w.state.fullscreen; fullscreen != nil {
		newRect, moves, ok := w.requestedRect(windowPos)
		readable = ok
		if moves {
			newMonitor := sys.MonitorFromRect(newRect, MONITOR_DEFAULTTONULL)
			if fullscreen.isExclusive() {
				coverMonitor(windowPos, fullscreen.Exclusive.Monitor)
			} else if newMonitor != 0 && newMonitor != fullscreen.Monitor {
				coverMonitor(windowPos, newMonitor)
				w.state.fullscreen = &Fullscreen{Monitor: newMonitor}
			}
		}
	}

	if w.state.windowFlags.Contains(AlwaysOnBottom) {
		windowPos.HwndInsertAfter = HWND_BOTTOM
	}
	return readable
}

// requestedRect is the rectangle the window will have after p. moves is false if p
// neither moves nor resizes it, or if ok is false because GetWindowRect failed.
func (w *Window) requestedRect(p *WINDOWPOS) (rect RECT, moves, ok bool) {
	newRect := RECT{Left: p.X, Top: p.Y, Right: p.X + p.Cx, Bottom: p.Y + p.Cy}
	noMove, noSize := p.Flags&SWP_NOMOVE != 0, p.Flags&SWP_NOSIZE != 0
	if !noMove && !noSize {
		return newRect, true, true
	}

	curRect, ok := sys.GetWindowRect(w.hwnd)
	if !ok || noMove && noSize {
		return RECT{}, false, ok
	}
	if noMove {
		return RECT{Left: curRect.Left, Top: curRect.Top, Right: curRect.Left + p.Cx, Bottom: curRect.Top + p.Cy}, true, true
	}
	return RECT{Left: p.X, Top: p.Y, Right: p.X - curRect.Left + curRect.Right, Bottom: p.Y - curRect.Top + curRect.Bottom}, true, true
}

func coverMonitor(p *WINDOWPOS, monitor MonitorHandle) {
	info, ok := sys.GetMonitorInfo(monitor)
	if !ok {
		return
	}
	r := info.RcMonitor
	p.X, p.Y, p.Cx, p.Cy = r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top
}

// OnSize handles the state part of WM_SIZE.
func (w *Window) OnSize(wParam uintptr) {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()
	// See MarkerRetainStateOnSize for why this check exists.
	if !w.state.windowFlags.Contains(MarkerRetainStateOnSize) {
		w.state.windowFlags.Set(Maximized, wParam == SIZE_MAXIMIZED)
	}
}

// OnSysCommand handles WM_SYSCOMMAND, which is necessary to maintain the
// minimize/restore state. It returns true when the window procedure must return 0
// instead of calling DefWindowProcW.
func (w *Window) OnSysCommand(wParam uintptr) bool {
	w.state.mu.Lock()
	defer w.state.mu.Unlock()
	switch wParam {
	case SC_RESTORE:
		w.state.windowFlags.Set(Minimized, false)
	case SC_MINIMIZE:
		w.state.windowFlags.Set(Minimized, true)
	case SC_SCREENSAVE:
		return w.state.fullscreen != nil
	}
	return false
}

// OnSetRetainStateOnSize handles SetRetainStateOnSizeMsgID.
func (w *Window) OnSetRetainStateOnSize(wParam uintptr) {
	w.state.SetWindowFlagsInPlace(func(f *WindowFlags) { f.Set(MarkerRetainStateOnSize, wParam != 0) })
}
