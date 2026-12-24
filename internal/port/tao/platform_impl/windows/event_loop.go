// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/event_loop.rs: WindowData and
// the window procedure. The branches of public_window_callback_inner that keep
// WindowState in step with the native window are methods of Window. event_loop_run.go
// has the rest of the file.
//
// Ownership. windowData belongs to the thread of its window. windowDatas has it from
// WM_NCCREATE to WM_NCDESTROY, where upstream keeps a pointer in GWL_USERDATA. A call of
// the procedure that is still running then goes on with it, and what it owns is released
// when the last one returns, as upstream.
//
// Departures from upstream:
// - Upstream panics if it cannot read a rectangle or the DPI of its window. Here that is
//   logged, and the message gets the default handling.
// - After an event, or a call in which Windows sends messages, the window can be gone, and
//   its handle can belong to another one. The native calls and the events that would
//   follow are left out, except those that end something. Upstream goes on with the
//   handle.
// - A change of the scale factor during another one wins: the rest of the older one is
//   left out. In upstream the older one, which ends later, sets its rectangle last.
// - A window can end while WM_NCCREATE is handled, when windowDatas does not have it yet.
//   windowCreations has it then, and the creation fails. Upstream registers the drop
//   target before GWL_USERDATA is set, too, and does not notice.
// - WM_NCDESTROY lets go of the window also while a panic waits to be raised again.
//   Upstream then leaves the window registered.
// - A message that must come with a structure but has none is left alone, and so is
//   WM_DPICHANGED with a DPI of 0. Upstream crashes on them.
// - WindowState is not locked during native calls that can send messages, except where a
//   comment says so.

package windows

import (
	"log/slog"
	"math"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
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
// WPARAM and LPARAM are unused.
func ChangeThemeMsgID() uint32 { return changeThemeMsgID() }

var changeThemeMsgID = sync.OnceValue(func() uint32 {
	return sys.RegisterWindowMessage("Tao::ChangeTheme")
})

// OnEnterSizeMove handles WM_ENTERSIZEMOVE.
func (w *Window) OnEnterSizeMove() {
	w.state.SetWindowFlagsInPlace(func(f *WindowFlags) { f.Set(MarkerInSizeMove, true) })
}

// OnExitSizeMove handles WM_EXITSIZEMOVE. The mouse button message after a drag that
// DragWindow or DragResizeWindow started is up to the window procedure.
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

// taskbarRestartMsgID is S_U_TASKBAR_RESTART, the message Explorer sends to every window
// when it has started the taskbar again.
var taskbarRestartMsgID = registeredMessage("TaskbarCreated")

// windowData is WindowData.
type windowData struct {
	window          *Window // window_state
	runner          *eventLoopRunner
	keyEventBuilder *KeyEventBuilder
	fileDropHandler *FileDropHandler // nil for none
	dropRevoked     bool
	userdataRemoved bool
	recurseDepth    int
	preferredTheme  *atomic.Pointer[tao.Theme] // event_loop_preferred_theme
}

// windowDatas has the data of each window of an event loop. windowCreations has the
// windows whose WM_NCCREATE is being handled. An entry is removed only by its owner.
var (
	windowDatasMu   sync.Mutex
	windowDatas     = map[HWND]*windowData{}
	windowCreations = map[HWND]*InitData{}
)

func windowDataOf(window HWND) *windowData {
	windowDatasMu.Lock()
	defer windowDatasMu.Unlock()
	if d := windowDatas[window]; d != nil && !d.window.life.isDestroyed() {
		return d
	}
	return nil
}

// sendEvent does nothing once the window is gone: the event would be about whatever
// window has the handle now.
func (d *windowData) sendEvent(window HWND, event tao.WindowEvent) {
	if d.gone() {
		return
	}
	d.runner.sendEvent(tao.EventWindow{WindowId: rootWindowID(window), Event: event})
}

// drop is Drop for WindowData.
func (d *windowData) drop() {
	d.keyEventBuilder.Close()
	if d.fileDropHandler != nil {
		sys.ReleaseDropTarget(d.fileDropHandler)
		d.fileDropHandler = nil
	}
}

// abandon undoes createWindowData for a window that fails before the window procedure
// has its data, so that WM_DESTROY will not do it. The runner does not know the window yet.
func (d *windowData) abandon() {
	d.revokeDragDrop()
	d.drop()
}

// revokeDragDrop does its work once, and not when the window is gone.
func (d *windowData) revokeDragDrop() {
	if d.dropRevoked || d.gone() {
		return
	}
	d.dropRevoked = true
	// Upstream asks also for windows without a drop target, which does nothing.
	sys.RevokeDragDrop(d.window.hwnd)
}

// structAt is the structure a message parameter points to, nil for 0.
func structAt[T any](param uintptr) *T { return *(**T)(unsafe.Pointer(&param)) }

const lresultFailed = ^uintptr(0) // LRESULT(-1)

// PublicWindowCallback is public_window_callback, the window procedure of the windows
// CreateWindow makes.
//
// Any window whose callback is configured to this function will have its events
// propagated through the events loop of the thread the window was created in.
func PublicWindowCallback(window HWND, msg uint32, wparam, lparam uintptr) uintptr {
	data := windowDataOf(window)
	switch {
	case data == nil && msg == WM_NCCREATE:
		initData := sys.CreateParams(lparam)
		if initData == nil || !initData.createUserdata(window) {
			// Failed to create the window. Windows goes on, since this is not FALSE, and
			// gives up at WM_CREATE.
			return lresultFailed
		}
		return sys.DefWindowProc(window, msg, wparam, lparam)
	case data == nil && msg == WM_CREATE:
		return lresultFailed
	case msg == WM_CREATE:
		initData := sys.CreateParams(lparam)
		if initData == nil || initData.OnCreate() != nil {
			return lresultFailed
		}
		return sys.DefWindowProc(window, msg, wparam, lparam)
	case data == nil:
		if msg == WM_DESTROY || msg == WM_NCDESTROY {
			endCreation(window, msg)
		}
		return sys.DefWindowProc(window, msg, wparam, lparam)
	}

	var result uintptr
	data.recurseDepth++
	data.window.Dispatch(func() { result = data.callbackInner(window, msg, wparam, lparam) })
	data.recurseDepth--

	if data.userdataRemoved && data.recurseDepth == 0 {
		data.drop()
	}
	return result
}

// createUserdata is what public_window_callback does with InitData::on_nccreate. It
// returns false, with nothing left behind, if the window cannot be created.
func (d *InitData) createUserdata(window HWND) (ok bool) {
	if d.Options.target == nil {
		return false
	}
	windowDatasMu.Lock()
	windowCreations[window] = d
	windowDatasMu.Unlock()

	// OnNCCreate keeps a panic for InitWindow. While the runner has one, nothing runs.
	d.Options.target.runner.catchUnwind(func() { ok, _ = d.OnNCCreate(window) })

	windowDatasMu.Lock()
	if windowCreations[window] == d {
		delete(windowCreations, window)
	}
	if ok {
		windowDatas[window] = d.userdata
	}
	windowDatasMu.Unlock()
	if !ok && d.userdata != nil {
		d.userdata.abandon()
	}
	return ok
}

// endCreation notes that a window ends while its WM_NCCREATE is being handled. The
// creation notices it at its next step and undoes what it has done.
func endCreation(window HWND, msg uint32) {
	windowDatasMu.Lock()
	d := windowCreations[window]
	windowDatasMu.Unlock()
	if d == nil {
		return
	}
	if msg == WM_DESTROY {
		if d.userdata != nil {
			d.userdata.revokeDragDrop()
		}
		return
	}
	d.ended = true
	if d.created != nil {
		d.created.OnNCDestroy()
	}
}

func (d *windowData) callbackInner(window HWND, msg uint32, wparam, lparam uintptr) uintptr {
	sys.RedrawWindow(d.runner.threadMsgTarget, RDW_INTERNALPAINT)

	result := ProcResult{Kind: ProcResultDefWindowProc}
	catchUnwind := func(f func()) {
		if !d.runner.catchUnwind(f) {
			result = ProcResult{Kind: ProcResultValue, Value: lresultFailed}
		}
	}

	// Send new modifiers before sending key events.
	catchUnwind(func() {
		switch msg {
		case WM_KEYDOWN, WM_SYSKEYDOWN, WM_KEYUP, WM_SYSKEYUP:
			d.updateModifiers(window)
			result = ProcResult{Kind: ProcResultValue}
		}
	})

	catchUnwind(func() {
		if d.gone() {
			return
		}
		for _, event := range d.keyEventBuilder.ProcessMessage(window, msg, wparam, lparam, &result) {
			d.sendEvent(window, tao.WindowEventKeyboardInput{
				DeviceId:    deviceID,
				Event:       event.Event,
				IsSynthetic: event.IsSynthetic,
			})
		}
	})

	catchUnwind(func() {
		if d.gone() {
			return
		}
		switch handled, value := d.onMessage(window, msg, wparam, lparam); handled {
		case procDefault:
			result = ProcResult{Kind: ProcResultDefWindowProc}
		case procValue:
			result = ProcResult{Kind: ProcResultValue, Value: value}
		}
	})

	if msg == WM_NCDESTROY {
		d.removeUserdata(window)
	}

	if result.Kind == ProcResultDefWindowProc {
		if d.gone() {
			return 0
		}
		return sys.DefWindowProc(window, msg, wparam, lparam)
	}
	return result.Value
}

// removeUserdata is WM_NCDESTROY. If a panic has kept WM_DESTROY from being handled, it
// does that part, too.
func (d *windowData) removeUserdata(window HWND) {
	if d.userdataRemoved {
		return
	}
	d.userdataRemoved = true
	windowDatasMu.Lock()
	if windowDatas[window] == d {
		delete(windowDatas, window)
	}
	windowDatasMu.Unlock()
	if d.runner.windows[window] == d.window {
		d.revokeDragDrop()
		d.runner.removeWindow(window, d.window)
	}
	d.window.OnNCDestroy()
	// A key message that is being handled must not look for the next one of the window.
	d.keyEventBuilder.Close()
}

// gone reports whether the window was destroyed while one of its messages was handled.
func (d *windowData) gone() bool { return d.window.life.isDestroyed() }

// procHandled is what a branch of the window procedure does with the result: it can
// leave it as the keyboard code has set it.
type procHandled int

const (
	procUnchanged procHandled = iota
	procDefault               // ProcResult::DefWindowProc
	procValue                 // ProcResult::Value
)

// updateModifiers emits a ModifiersChanged event whenever modifiers have changed. It
// returns the current modifier state.
func (d *windowData) updateModifiers(window HWND) tao.ModifiersState {
	modifiers := GetAgnosticMods()
	state := &d.window.state
	state.mu.Lock()
	changed := state.modifiersState != modifiers
	state.modifiersState = modifiers
	state.mu.Unlock()
	if changed {
		d.sendEvent(window, tao.WindowEventModifiersChanged{Modifiers: modifiers})
	}
	return modifiers
}

func (d *windowData) gainActiveFocus(window HWND) {
	d.updateModifiers(window)
	d.sendEvent(window, tao.WindowEventFocused{Focused: true})
}

func (d *windowData) loseActiveFocus(window HWND) {
	state := &d.window.state
	state.mu.Lock()
	state.modifiersState = 0
	state.mu.Unlock()
	d.sendEvent(window, tao.WindowEventModifiersChanged{})
	d.sendEvent(window, tao.WindowEventFocused{Focused: false})
}

// captureMouse captures mouse input, allowing the window to receive mouse events when
// the cursor is outside of it.
func (d *windowData) captureMouse(window HWND) {
	state := &d.window.state
	state.mu.Lock()
	state.mouse.CaptureCount++
	state.mu.Unlock()
	sys.SetCapture(window)
}

// releaseMouse releases mouse input, stopping windows on this thread from receiving
// mouse input when the cursor is outside the window.
func (d *windowData) releaseMouse() {
	state := &d.window.state
	state.mu.Lock()
	if state.mouse.CaptureCount > 0 {
		state.mouse.CaptureCount--
	}
	last := state.mouse.CaptureCount == 0
	state.mu.Unlock()
	if last {
		// ReleaseCapture() causes a WM_CAPTURECHANGED where we lock the state.
		sys.ReleaseCapture()
	}
}

func (d *windowData) mouseInput(window HWND, button tao.MouseButton, elementState tao.ElementState) {
	if elementState == tao.ElementStatePressed {
		d.captureMouse(window)
	} else {
		d.releaseMouse()
	}
	if d.gone() {
		return
	}
	modifiers := d.updateModifiers(window)
	d.sendEvent(window, tao.WindowEventMouseInput{
		DeviceId:  deviceID,
		State:     elementState,
		Button:    button,
		Modifiers: modifiers,
	})
}

func normalizePointerPressure(pressure uint32) tao.Force {
	if pressure >= 1 && pressure <= 1024 {
		return tao.ForceNormalized{Force: float64(pressure) / 1024.0}
	}
	return nil
}

// onMessage is the large match of public_window_callback_inner.
func (d *windowData) onMessage(window HWND, msg uint32, wparam, lparam uintptr) (procHandled, uintptr) {
	w := d.window
	state := &w.state

	switch msg {
	case WM_ENTERSIZEMOVE:
		w.OnEnterSizeMove()
		return procValue, 0

	case WM_EXITSIZEMOVE:
		state.mu.Lock()
		dragging := state.dragging
		state.dragging = false
		state.mu.Unlock()
		if dragging {
			sys.PostMessage(window, WM_LBUTTONUP, 0, lparam)
		}
		w.OnExitSizeMove()
		return procValue, 0

	case WM_NCLBUTTONDOWN:
		if wparam == uintptr(HTCAPTION) {
			sys.PostMessage(window, WM_MOUSEMOVE, 0, lparam)
		}
		d.sendEvent(window, tao.WindowEventDecorationsClick{})

	case WM_CLOSE:
		d.sendEvent(window, tao.WindowEventCloseRequested{})
		return procValue, 0

	case WM_DESTROY:
		d.revokeDragDrop()
		d.sendEvent(window, tao.WindowEventDestroyed{})
		d.runner.removeWindow(window, d.window)
		return procValue, 0

	case WM_NCDESTROY:
		return procValue, 0 // the rest is in removeUserdata

	case WM_PAINT:
		if d.runner.shouldBuffer() {
			// This branch can happen in response to UpdateWindow, if win32 decides to
			// redraw the window outside the normal flow of the event loop.
			sys.RedrawWindow(window, RDW_INTERNALPAINT)
		} else {
			managingRedraw := flushPaintMessages(window, d.runner)
			if !d.gone() {
				d.runner.sendEvent(tao.EventRedrawRequested{WindowId: rootWindowID(window)})
			}
			if managingRedraw {
				d.runner.redrawEventsCleared()
				processControlFlow(d.runner)
			}
		}

	case WM_ERASEBKGND:
		state.mu.Lock()
		color := state.backgroundColor
		state.mu.Unlock()
		if color != nil {
			if rc, ok := sys.GetClientRect(window); ok {
				brush := sys.CreateSolidBrush(rgb(color.R, color.G, color.B))
				sys.FillRect(wparam, rc, brush)
				sys.DeleteObject(brush)
				return procValue, 1
			}
		}
		return procDefault, 0

	case WM_WINDOWPOSCHANGING:
		if windowPos := structAt[WINDOWPOS](lparam); windowPos != nil {
			w.OnWindowPosChanging(windowPos)
		}
		return procValue, 0

	// WM_MOVE supplies client area positions, so we send Moved here instead.
	case WM_WINDOWPOSCHANGED:
		if windowPos := structAt[WINDOWPOS](lparam); windowPos != nil && windowPos.Flags&SWP_NOMOVE == 0 {
			d.sendEvent(window, tao.WindowEventMoved{Position: dpi.PhysicalPosition{X: windowPos.X, Y: windowPos.Y}})
		}
		// This is necessary for us to still get sent WM_SIZE.
		return procDefault, 0

	case WM_SIZE:
		w.OnSize(wparam)
		d.sendEvent(window, tao.WindowEventResized{Size: dpi.PhysicalSize{
			Width:  uint32(loword(uint32(lparam))),
			Height: uint32(hiword(uint32(lparam))),
		}})
		return procValue, 0

	case WM_IME_ENDCOMPOSITION:
		imeContext := CurrentImeContext(window)
		defer imeContext.Close()
		if text, ok := imeContext.GetComposedText(); ok {
			d.sendEvent(window, tao.WindowEventReceivedImeText{Text: text})
		}

	// This is necessary for us to maintain minimize/restore state.
	case WM_SYSCOMMAND:
		if w.OnSysCommand(wparam) {
			return procValue, 0
		}
		return procDefault, 0

	case WM_MOUSEMOVE:
		d.onMouseMove(window, lparam)
		return procValue, 0

	case WM_MOUSELEAVE:
		state.mu.Lock()
		_ = state.mouse.SetCursorFlags(window, func(f *CursorFlags) { f.Set(CursorInWindow, false) })
		state.mu.Unlock()
		d.sendEvent(window, tao.WindowEventCursorLeft{DeviceId: deviceID})
		return procValue, 0

	case WM_MOUSEWHEEL:
		value := float32(int16(hiword(uint32(wparam)))) / WHEEL_DELTA
		modifiers := d.updateModifiers(window)
		if d.gone() {
			return procValue, 0
		}
		scrollLines, ok := sys.SystemParameter(SPI_GETWHEELSCROLLLINES)
		if !ok || scrollLines == WHEEL_PAGESCROLL {
			// TODO: figure out how to handle page scrolls
			scrollLines = defaultScrollLinesPerWheelDelta
		}
		d.sendEvent(window, tao.WindowEventMouseWheel{
			DeviceId:  deviceID,
			Delta:     tao.MouseScrollDeltaLineDelta{X: 0, Y: value * float32(scrollLines)},
			Phase:     tao.TouchPhaseMoved,
			Modifiers: modifiers,
		})
		return procValue, 0

	case WM_MOUSEHWHEEL:
		value := float32(int16(hiword(uint32(wparam)))) / WHEEL_DELTA
		modifiers := d.updateModifiers(window)
		if d.gone() {
			return procValue, 0
		}
		scrollCharacters, ok := sys.SystemParameter(SPI_GETWHEELSCROLLCHARS)
		if !ok {
			scrollCharacters = defaultScrollCharactersPerWheelDelta
		}
		d.sendEvent(window, tao.WindowEventMouseWheel{
			DeviceId:  deviceID,
			Delta:     tao.MouseScrollDeltaLineDelta{X: value * float32(scrollCharacters), Y: 0},
			Phase:     tao.TouchPhaseMoved,
			Modifiers: modifiers,
		})
		return procValue, 0

	case WM_KEYDOWN, WM_SYSKEYDOWN:
		if msg == WM_SYSKEYDOWN && wparam == uintptr(VK_F4) {
			return procDefault, 0
		}

	case WM_LBUTTONDOWN:
		d.mouseInput(window, tao.MouseButtonLeft{}, tao.ElementStatePressed)
		return procValue, 0
	case WM_LBUTTONUP:
		d.mouseInput(window, tao.MouseButtonLeft{}, tao.ElementStateReleased)
		return procValue, 0
	case WM_RBUTTONDOWN:
		d.mouseInput(window, tao.MouseButtonRight{}, tao.ElementStatePressed)
		return procValue, 0
	case WM_RBUTTONUP:
		d.mouseInput(window, tao.MouseButtonRight{}, tao.ElementStateReleased)
		return procValue, 0
	case WM_MBUTTONDOWN:
		d.mouseInput(window, tao.MouseButtonMiddle{}, tao.ElementStatePressed)
		return procValue, 0
	case WM_MBUTTONUP:
		d.mouseInput(window, tao.MouseButtonMiddle{}, tao.ElementStateReleased)
		return procValue, 0
	case WM_XBUTTONDOWN:
		d.mouseInput(window, tao.MouseButtonOther{Button: hiword(uint32(wparam))}, tao.ElementStatePressed)
		return procValue, 0
	case WM_XBUTTONUP:
		d.mouseInput(window, tao.MouseButtonOther{Button: hiword(uint32(wparam))}, tao.ElementStateReleased)
		return procValue, 0

	case WM_CAPTURECHANGED:
		// lparam here is a handle to the window which is gaining mouse capture. If it is
		// the same as our window, then we're essentially retaining the capture. This can
		// happen if SetCapture is called on our window when it already has the mouse
		// capture.
		if lparam != window {
			state.mu.Lock()
			state.mouse.CaptureCount = 0
			state.mu.Unlock()
		}
		return procValue, 0

	case WM_TOUCH:
		d.onTouch(window, wparam, lparam)
		return procValue, 0

	case WM_POINTERDOWN, WM_POINTERUPDATE, WM_POINTERUP:
		if sys.HasPointerFrames() {
			d.onPointer(window, uint32(loword(uint32(wparam))))
		}
		return procValue, 0

	case WM_NCACTIVATE:
		isActive := wparam != 0
		if state.SetActive(isActive) {
			if isActive {
				d.gainActiveFocus(window)
			} else {
				d.loseActiveFocus(window)
			}
		}
		return procDefault, 0

	case WM_SETFOCUS:
		if state.SetFocused(true) {
			d.gainActiveFocus(window)
		}
		return procValue, 0

	case WM_KILLFOCUS:
		if state.SetFocused(false) {
			d.loseActiveFocus(window)
		}
		return procValue, 0

	case WM_SETCURSOR:
		// The return value for the preceding WM_NCHITTEST message is conveniently
		// provided through the low-order word of lParam. We use that here since
		// WM_MOUSEMOVE seems to come after WM_SETCURSOR for a given cursor movement.
		if uint32(loword(uint32(lparam))) != HTCLIENT {
			return procDefault, 0
		}
		state.mu.Lock()
		cursor := state.mouse.Cursor
		state.mu.Unlock()
		if handle := sys.LoadCursor(toWindowsCursor(cursor)); handle != 0 {
			sys.SetCursor(handle)
		}
		return procValue, 0

	case WM_GETMINMAXINFO:
		if mmi := structAt[MINMAXINFO](lparam); mmi != nil {
			if err := w.applySizeConstraints(mmi); err != nil {
				slog.Error("tao: the size limits were not applied", "hwnd", window, "err", err)
				return procDefault, 0
			}
		}
		return procValue, 0

	// Only sent on Windows 8.1 or newer. On Windows 7 and older user has to log out to
	// change DPI, therefore all applications are closed while DPI is changing.
	case WM_DPICHANGED:
		if suggestedRect := structAt[RECT](lparam); suggestedRect != nil && loword(uint32(wparam)) != 0 {
			d.onDPIChanged(window, uint32(loword(uint32(wparam))), *suggestedRect)
		}
		return procValue, 0

	case WM_SETTINGCHANGE:
		d.updateTheme(window, true)

	case WM_NCCALCSIZE:
		return d.onNCCalcSize(window, wparam, lparam)

	case WM_NCHITTEST:
		return d.onNCHitTest(window, lparam)

	case WM_SYSCHAR:
		// Handle system shortcut e.g. Alt+Space for window menu
		return procDefault, 0

	case DestroyMsgID():
		w.OnDestroyMsg()
		return procValue, 0

	case SetRetainStateOnSizeMsgID():
		w.OnSetRetainStateOnSize(wparam)
		return procValue, 0

	case ChangeThemeMsgID():
		d.updateTheme(window, false)
		return procValue, 0

	case taskbarRestartMsgID():
		state.mu.Lock()
		skipTaskbar := state.skipTaskbar
		state.mu.Unlock()
		if skipTaskbar {
			if w.hooks.SetSkipTaskbar != nil {
				_ = w.hooks.SetSkipTaskbar(window, true)
			} else {
				_ = defaultSkipTaskbar().applySkipTaskbarHWND(window, true, w.isClosed)
			}
		}
	}
	return procUnchanged, 0
}

const (
	defaultScrollLinesPerWheelDelta      = 3
	defaultScrollCharactersPerWheelDelta = 3
)

func (d *windowData) onMouseMove(window HWND, lparam uintptr) {
	state := &d.window.state
	state.mu.Lock()
	mouseWasOutsideWindow := !state.mouse.CursorFlags().Contains(CursorInWindow)
	_ = state.mouse.SetCursorFlags(window, func(f *CursorFlags) { f.Set(CursorInWindow, true) })
	state.mu.Unlock()

	if mouseWasOutsideWindow {
		d.sendEvent(window, tao.WindowEventCursorEntered{DeviceId: deviceID})

		if d.gone() {
			return
		}

		// Calling TrackMouseEvent in order to receive mouse leave events.
		sys.TrackMouseLeave(window)
	}

	x, y := getXLParam(lparam), getYLParam(lparam)
	position := tao.PhysicalPosition{X: int32(x), Y: int32(y)}

	// handle spurious WM_MOUSEMOVE messages
	// see https://devblogs.microsoft.com/oldnewthing/20031001-00/?p=42343
	// and http://debugandconquer.blogspot.com/2015/08/the-cause-of-spurious-mouse-move.html
	state.mu.Lock()
	cursorMoved := state.mouse.LastPosition == nil || *state.mouse.LastPosition != position
	state.mouse.LastPosition = &position
	state.mu.Unlock()

	if cursorMoved {
		modifiers := d.updateModifiers(window)
		d.sendEvent(window, tao.WindowEventCursorMoved{
			DeviceId:  deviceID,
			Position:  dpi.PhysicalPositionF64{X: float64(x), Y: float64(y)},
			Modifiers: modifiers,
		})
	}
}

// touchPhase returns false for flags that stand for no event.
func touchPhase(flags, down, up, move uint32) (tao.TouchPhase, bool) {
	switch {
	case flags&down != 0:
		return tao.TouchPhaseStarted, true
	case flags&up != 0:
		return tao.TouchPhaseEnded, true
	case flags&move != 0:
		return tao.TouchPhaseMoved, true
	}
	return 0, false
}

func (d *windowData) onTouch(window HWND, wparam, htouch uintptr) {
	defer sys.CloseTouchInputHandle(htouch)
	inputs := make([]TOUCHINPUT, loword(uint32(wparam)))
	if !sys.GetTouchInputInfo(htouch, inputs) {
		return
	}
	for i := range inputs {
		input := &inputs[i]
		if d.gone() {
			return
		}
		location, ok := sys.ScreenToClient(window, POINT{X: input.X / 100, Y: input.Y / 100})
		if !ok {
			continue
		}
		phase, ok := touchPhase(input.DwFlags, TOUCHEVENTF_DOWN, TOUCHEVENTF_UP, TOUCHEVENTF_MOVE)
		if !ok {
			continue
		}
		d.sendEvent(window, tao.WindowEventTouch{Touch: tao.Touch{
			Phase: phase,
			Location: dpi.PhysicalPositionF64{
				X: float64(location.X) + float64(input.X%100)/100,
				Y: float64(location.Y) + float64(input.Y%100)/100,
			},
			Force:    nil, // WM_TOUCH doesn't support pressure information
			Id:       uint64(input.DwID),
			DeviceId: deviceID,
		}})
	}
}

func (d *windowData) onPointer(window HWND, pointerID uint32) {
	var entriesCount, pointersCount uint32
	if !sys.GetPointerFrameInfoHistory(pointerID, &entriesCount, &pointersCount, nil) {
		return
	}
	// Upstream multiplies 32-bit numbers. The array must have room for what is asked for.
	pointerInfos := make([]POINTER_INFO, uint64(entriesCount)*uint64(pointersCount))
	if !sys.GetPointerFrameInfoHistory(pointerID, &entriesCount, &pointersCount, pointerInfos) {
		return
	}

	// https://docs.microsoft.com/en-us/windows/desktop/api/winuser/nf-winuser-getpointerframeinfohistory
	// The information retrieved appears in reverse chronological order, with the most
	// recent entry in the first row of the returned array
	for i := len(pointerInfos) - 1; i >= 0 && !d.gone(); i-- {
		d.onPointerInfo(window, &pointerInfos[i])
	}

	sys.SkipPointerFrameMessages(pointerID)
}

func (d *windowData) onPointerInfo(window HWND, info *POINTER_INFO) {
	deviceRect, displayRect, ok := sys.GetPointerDeviceRects(info.SourceDevice)
	if !ok {
		return
	}

	// For the most precise himetric to pixel conversion we calculate the ratio between
	// the resolution of the display device (pixel) and the touch device (himetric).
	himetricToPixelRatioX := float64(displayRect.Right-displayRect.Left) / float64(deviceRect.Right-deviceRect.Left)
	himetricToPixelRatioY := float64(displayRect.Bottom-displayRect.Top) / float64(deviceRect.Bottom-deviceRect.Top)

	// ptHimetricLocation's origin is 0,0 even on multi-monitor setups. On multi-monitor
	// setups we need to translate the himetric location to the rect of the display device
	// it's attached to.
	x := float64(displayRect.Left) + float64(info.PtHimetricLocation.X)*himetricToPixelRatioX
	y := float64(displayRect.Top) + float64(info.PtHimetricLocation.Y)*himetricToPixelRatioY

	location, ok := sys.ScreenToClient(window, POINT{X: castI32(math.Floor(x)), Y: castI32(math.Floor(y))})
	if !ok {
		return
	}

	var force tao.Force
	switch info.PointerType {
	case PT_TOUCH:
		if touchInfo, ok := sys.GetPointerTouchInfo(info.PointerId); ok {
			force = normalizePointerPressure(touchInfo.Pressure)
		}
	case PT_PEN:
		if penInfo, ok := sys.GetPointerPenInfo(info.PointerId); ok {
			force = normalizePointerPressure(penInfo.Pressure)
		}
	}

	phase, ok := touchPhase(info.PointerFlags, POINTER_FLAG_DOWN, POINTER_FLAG_UP, POINTER_FLAG_UPDATE)
	if !ok {
		return
	}
	d.sendEvent(window, tao.WindowEventTouch{Touch: tao.Touch{
		Phase: phase,
		// The fraction is negative on a display left of or above the primary one.
		Location: dpi.PhysicalPositionF64{
			X: float64(location.X) + (x - math.Trunc(x)),
			Y: float64(location.Y) + (y - math.Trunc(y)),
		},
		Force:    force,
		Id:       uint64(info.PointerId),
		DeviceId: deviceID,
	}})
}

func (d *windowData) onDPIChanged(window HWND, newDPI uint32, suggestedRect RECT) {
	w := d.window
	state := &w.state

	// This message actually provides two DPI values - x and y. However MSDN says that
	// "you only need to use either the X-axis or the Y-axis value when scaling your
	// application since they are the same".
	// https://msdn.microsoft.com/en-us/library/windows/desktop/dn312083(v=vs.85).aspx
	newScaleFactor := dpiToScaleFactor(newDPI)

	state.mu.Lock()
	oldScaleFactor := state.scaleFactor
	state.scaleFactor = newScaleFactor
	windowFlags := state.windowFlags
	allowResize := state.fullscreen == nil && !windowFlags.Contains(Maximized)
	state.mu.Unlock()

	const epsilon = 0x1p-52 // f64::EPSILON
	if math.Abs(newScaleFactor-oldScaleFactor) < epsilon {
		return
	}
	change := state.nextDPIChange()
	// superseded reports that the window is gone or its scale factor has changed again,
	// also if it is back to the one before. The rectangle for that one is set already.
	superseded := func() bool { return d.gone() || state.lastDPIChange() != change }

	style := sys.GetWindowLong(window, GWL_STYLE)
	// if the window isn't decorated, remove WS_SIZEBOX and WS_CAPTION so
	// AdjustWindowRect* functions doesn't account for the hidden caption and borders and
	// calculates a correct size for the client area.
	if !windowFlags.Contains(MarkerDecorations) {
		style &^= WS_CAPTION | WS_SIZEBOX
	}
	styleEx := sys.GetWindowLong(window, GWL_EXSTYLE)

	// The window rect provided is the window's outer size, not it's inner size. However,
	// win32 doesn't provide an UnadjustWindowRectEx function to get the client rect from
	// the outer rect, so we instead adjust the window rect to get the decoration margins
	// and remove them from the outer size.
	adjustedRect, ok := adjustWindowRectWithStyles(window, style, styleEx, suggestedRect)
	if !ok {
		adjustedRect = suggestedRect
	}
	marginLeft := suggestedRect.Left - adjustedRect.Left
	marginTop := suggestedRect.Top - adjustedRect.Top

	// Upstream adds the position of the client area, which its size does not depend on.
	oldInnerRect, _ := sys.GetClientRect(window)
	oldInnerSize := dpi.PhysicalSize{
		Width:  uint32(oldInnerRect.Right - oldInnerRect.Left),
		Height: uint32(oldInnerRect.Bottom - oldInnerRect.Top),
	}

	// allowResize prevents us from re-applying DPI adjustment to the restored size after
	// exiting fullscreen (the restored size is already DPI adjusted). When the "Show
	// window contents while dragging" is turned off, there is no need to adjust the
	// window size.
	newInnerSize := oldInnerSize
	if isShowWindowContentsWhileDraggingEnabled() && allowResize {
		// We calculate our own size because the default suggested rect doesn't do a great
		// job of preserving the window's logical size.
		newInnerSize = rescale(oldInnerSize, oldScaleFactor, newScaleFactor)
	}

	d.sendEvent(window, tao.WindowEventScaleFactorChanged{ScaleFactor: newScaleFactor, NewInnerSize: &newInnerSize})
	if superseded() {
		return
	}

	state.mu.Lock()
	draggingWindow := state.windowFlags.Contains(MarkerInSizeMove)
	state.mu.Unlock()
	// Unset maximized if we're changing the window's size.
	if newInnerSize != oldInnerSize {
		state.SetWindowFlags(window, func(f *WindowFlags) { f.Set(Maximized, false) })
		if superseded() {
			return
		}
	}

	// The suggested position is fine w/o adjustment on Windows 11.
	newOuterRect := suggestedRect
	if winBuildVersion() < 22000 {
		// The window position needs adjustment on Windows 10.
		left, top := suggestedRect.Left+marginLeft, suggestedRect.Top+marginTop
		conservativeRect := RECT{
			Left:   left,
			Top:    top,
			Right:  left + int32(newInnerSize.Width),
			Bottom: top + int32(newInnerSize.Height),
		}
		if rect, ok := adjustWindowRectWithStyles(window, style, styleEx, conservativeRect); ok {
			conservativeRect = rect
		}

		// If we're dragging the window, offset the window so that the cursor's relative
		// horizontal position in the title bar is preserved.
		if draggingWindow {
			cursorPos, _ := sys.GetCursorPos()
			suggestedCursorHorizontalRatio := float64(cursorPos.X-suggestedRect.Left) / float64(suggestedRect.Right-suggestedRect.Left)
			bias := cursorPos.X -
				castI32(suggestedCursorHorizontalRatio*float64(conservativeRect.Right-conservativeRect.Left)) -
				conservativeRect.Left
			conservativeRect.Left += bias
			conservativeRect.Right += bias
		}
		newOuterRect = moveToMonitor(conservativeRect, sys.MonitorFromWindow(window, MONITOR_DEFAULTTONULL))
	}

	sys.SetWindowPos(
		window,
		0,
		newOuterRect.Left,
		newOuterRect.Top,
		newOuterRect.Right-newOuterRect.Left,
		newOuterRect.Bottom-newOuterRect.Top,
		SWP_NOZORDER|SWP_NOACTIVATE,
	)
}

// rescale keeps the logical size. Upstream panics on a scale factor that is not valid,
// which a window does not have.
func rescale(size dpi.PhysicalSize, oldScaleFactor, newScaleFactor float64) dpi.PhysicalSize {
	logical, err := size.ToLogicalF64(oldScaleFactor)
	if err != nil {
		return size
	}
	physical, err := logical.ToPhysicalU32(newScaleFactor)
	if err != nil {
		return size
	}
	return physical
}

// moveToMonitor checks to see if the new window rect is on the monitor with the new DPI
// factor. If it isn't, it offsets the window so that it is.
func moveToMonitor(rect RECT, newDPIMonitor MonitorHandle) RECT {
	wrongMonitor := sys.MonitorFromRect(rect, MONITOR_DEFAULTTONULL)
	if wrongMonitor == newDPIMonitor {
		return rect
	}
	// An empty rectangle stands for a monitor that is not there, as upstream.
	wrongInfo, _ := sys.GetMonitorInfo(wrongMonitor)
	newInfo, _ := sys.GetMonitorInfo(newDPIMonitor)
	wrongMonitorRect, newMonitorRect := wrongInfo.RcMonitor, newInfo.RcMonitor

	// The direction to nudge the window in to get the window onto the monitor with the
	// new DPI factor. We calculate this by seeing which monitor edges are shared and
	// nudging away from the wrong monitor based on those.
	var deltaX, deltaY int32
	if wrongMonitorRect.Left == newMonitorRect.Right {
		deltaX = -1
	} else if wrongMonitorRect.Right == newMonitorRect.Left {
		deltaX = 1
	}
	if wrongMonitorRect.Bottom == newMonitorRect.Top {
		deltaY = 1
	} else if wrongMonitorRect.Top == newMonitorRect.Bottom {
		deltaY = -1
	}

	abortAfterIterations := newMonitorRect.Right - newMonitorRect.Left + newMonitorRect.Bottom - newMonitorRect.Top
	for range abortAfterIterations {
		rect.Left += deltaX
		rect.Right += deltaX
		rect.Top += deltaY
		rect.Bottom += deltaY
		if sys.MonitorFromRect(rect, MONITOR_DEFAULTTONULL) == newDPIMonitor {
			break
		}
	}
	return rect
}

func (d *windowData) onNCCalcSize(window HWND, wparam, lparam uintptr) (procHandled, uintptr) {
	state := &d.window.state
	state.mu.Lock()
	windowFlags := state.windowFlags
	isFullscreen := state.fullscreen != nil
	state.mu.Unlock()

	if windowFlags.Contains(MarkerDecorations) {
		return procDefault, 0
	}
	if isFullscreen || lparam == 0 {
		return procValue, 0
	}

	// Handle both WM_NCCALCSIZE forms consistently to avoid incorrect client sizes.
	// https://learn.microsoft.com/en-us/windows/win32/winmsg/wm-nccalcsize
	// https://github.com/tauri-apps/tao/issues/1359
	var clientRect *RECT
	if wparam == 0 {
		clientRect = structAt[RECT](lparam)
	} else {
		clientRect = &structAt[NCCALCSIZE_PARAMS](lparam).Rgrc[0]
	}

	// adjust the maximized borderless window so it doesn't cover the taskbar
	if maximized, err := isMaximized(window); err == nil && maximized {
		if monitorInfo, err := getMonitorInfo(sys.MonitorFromRect(*clientRect, MONITOR_DEFAULTTONULL)); err == nil {
			rect := monitorInfo.RcWork

			// keep a 1px for taskbar auto-hide to work
			if sys.HasAutoHideBar(ABE_BOTTOM) {
				rect.Bottom--
			}
			if sys.HasAutoHideBar(ABE_LEFT) {
				rect.Left++
			}
			if sys.HasAutoHideBar(ABE_TOP) {
				rect.Top++
			}
			if sys.HasAutoHideBar(ABE_RIGHT) {
				rect.Right--
			}

			*clientRect = rect
		}
	} else if windowFlags.Contains(MarkerUndecoratedShadow) {
		insets, err := calculateWindowInsets(window)
		if err != nil {
			slog.Error("tao: the insets of a window are not known", "hwnd", window, "err", err)
			return procDefault, 0
		}
		clientRect.Left += insets.Left
		clientRect.Top += insets.Top
		clientRect.Right -= insets.Right
		clientRect.Bottom -= insets.Bottom
	}
	return procValue, 0 // return 0 here to make the window borderless
}

func (d *windowData) onNCHitTest(window HWND, lparam uintptr) (procHandled, uintptr) {
	state := &d.window.state
	state.mu.Lock()
	windowFlags := state.windowFlags
	isFullscreen := state.fullscreen != nil
	state.mu.Unlock()

	// Allow resizing unmaximized non-fullscreen undecorated window
	if windowFlags.Contains(MarkerDecorations) || !windowFlags.Contains(Resizable) || isFullscreen {
		return procDefault, 0
	}
	if maximized, err := isMaximized(window); err == nil && maximized {
		return procDefault, 0
	}

	// cursor location
	cx, cy := int32(getXLParam(lparam)), int32(getYLParam(lparam))

	windowDPI, err := HwndDPI(window)
	if err != nil {
		slog.Error("tao: the DPI of a window is not known", "hwnd", window, "err", err)
		return procDefault, 0
	}
	borderY := getSystemMetricsForDPI(SM_CYFRAME, windowDPI)

	// if we have undecorated shadows, we only need to handle the top edge
	if windowFlags.Contains(MarkerUndecoratedShadow) {
		rect, err := clientRect(window)
		if err != nil {
			slog.Error("tao: the client area of a window is not known", "hwnd", window, "err", err)
			return procDefault, 0
		}
		cursorPt, ok := sys.ScreenToClient(window, POINT{X: cx, Y: cy})
		if ok && cursorPt.Y >= 0 && cursorPt.Y <= borderY && cursorPt.X >= 0 && cursorPt.X <= rect.Right {
			return procValue, uintptr(HTTOP)
		}
		return procUnchanged, 0
	}

	// otherwise do full hit testing
	borderX := getSystemMetricsForDPI(SM_CXFRAME, windowDPI)
	rect, err := windowRect(window)
	if err != nil {
		slog.Error("tao: the rectangle of a window is not known", "hwnd", window, "err", err)
		return procDefault, 0
	}
	if direction, ok := tao.HitTest(rect.Left, rect.Top, rect.Right, rect.Bottom, cx, cy, borderX, borderY); ok {
		return procValue, uintptr(resizeDirectionToWin32(direction))
	}
	return procDefault, 0
}

func (d *windowData) updateTheme(window HWND, fromSettingsChangeEvent bool) {
	state := &d.window.state
	state.mu.Lock()
	preferredTheme := state.preferredTheme
	state.mu.Unlock()
	if preferredTheme == nil {
		preferredTheme = d.preferredTheme.Load()
	}
	if fromSettingsChangeEvent && preferredTheme != nil {
		return
	}
	newTheme := tryWindowTheme(window, preferredTheme, !fromSettingsChangeEvent, func() bool { return !d.gone() })

	state.mu.Lock()
	changed := state.currentTheme != newTheme
	state.currentTheme = newTheme
	state.mu.Unlock()
	if changed {
		d.sendEvent(window, tao.WindowEventThemeChanged{Theme: newTheme})
	}
}

func isShowWindowContentsWhileDraggingEnabled() bool {
	enabled, ok := sys.SystemParameter(SPI_GETDRAGFULLWINDOWS)
	return ok && enabled != 0
}
