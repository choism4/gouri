//go:build windows

package windows

import (
	"fmt"
	"log/slog"
	"unsafe"
)

const (
	wmSetCursor = 0x0020
	htClient    = 1
)

var (
	procSetCursor    = user32DLL.NewProc("SetCursor")
	procSetCursorPos = user32DLL.NewProc("SetCursorPos")
	procClipCursor   = user32DLL.NewProc("ClipCursor")
)

func (a *App) liveCursorWindow(label string) (*Window, uintptr, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return nil, 0, fmt.Errorf("window %q not found", label)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.hwnd == 0 {
		return nil, 0, ErrWindowClosed
	}
	return w, w.hwnd, nil
}

// SetCursorIcon sets the client-area cursor to a Tauri CursorIcon, kept
// through WM_SETCURSOR like tao. Web content sets its own CSS cursor over
// the WebView2 child windows, as in Tauri.
func (a *App) SetCursorIcon(label, icon string) error {
	idc, ok := CursorResource(icon)
	if !ok {
		return fmt.Errorf("windows: unknown cursor icon %q", icon)
	}
	w, _, err := a.liveCursorWindow(label)
	if err != nil {
		return err
	}
	w.mu.Lock()
	w.cursorIcon = idc
	hidden := w.cursorHidden
	w.mu.Unlock()
	if !hidden {
		w.app.dispatchMainSync(func() { applyCursor(idc, false) })
	}
	return nil
}

// SetCursorVisible hides the cursor in the window's client area (tao: only
// within the window) through WM_SETCURSOR.
func (a *App) SetCursorVisible(label string, visible bool) error {
	w, _, err := a.liveCursorWindow(label)
	if err != nil {
		return err
	}
	w.mu.Lock()
	w.cursorHidden = !visible
	idc := w.cursorIcon
	w.mu.Unlock()
	w.app.dispatchMainSync(func() { applyCursor(idc, !visible) })
	return nil
}

func applyCursor(idc uintptr, hidden bool) {
	if hidden {
		_, _, _ = procSetCursor.Call(0)
		return
	}
	if idc == 0 {
		idc = IDC_ARROW
	}
	cursor, _, _ := procLoadCursorW.Call(0, idc)
	_, _, _ = procSetCursor.Call(cursor)
}

// handleSetCursor answers WM_SETCURSOR for the client area when an icon was
// set or the cursor is hidden; otherwise DefWindowProc runs.
func (w *Window) handleSetCursor(lParam uintptr) bool {
	if lParam&0xFFFF != htClient {
		return false
	}
	w.mu.Lock()
	idc, hidden := w.cursorIcon, w.cursorHidden
	w.mu.Unlock()
	if idc == 0 && !hidden {
		return false
	}
	applyCursor(idc, hidden)
	return true
}

// SetCursorGrab confines the cursor to the client area with ClipCursor
// while the window is in the foreground, as tao does; refreshCursorClip
// follows moves, resizes and activation.
func (a *App) SetCursorGrab(label string, grab bool) error {
	w, _, err := a.liveCursorWindow(label)
	if err != nil {
		return err
	}
	w.mu.Lock()
	w.cursorGrabbed = grab
	w.mu.Unlock()
	w.app.dispatchMainSync(func() { err = w.refreshCursorClip() })
	return err
}

// refreshCursorClip applies or releases the grab's clip rectangle. Window
// thread.
func (w *Window) refreshCursorClip() error {
	w.mu.Lock()
	hwnd, grabbed, clipped := w.hwnd, w.cursorGrabbed, w.cursorClipped
	w.mu.Unlock()
	if hwnd == 0 {
		return ErrWindowClosed
	}
	fg, _, _ := procGetForegroundWindow.Call()
	if grabbed && fg == hwnd {
		rect, err := clientRectOnScreen(hwnd)
		if err != nil {
			return err
		}
		if ok, _, callErr := procClipCursor.Call(uintptr(unsafe.Pointer(&rect))); ok == 0 {
			return fmt.Errorf("windows: ClipCursor: %v", callErr)
		}
		w.mu.Lock()
		w.cursorClipped = true
		w.mu.Unlock()
		return nil
	}
	if clipped {
		if ok, _, callErr := procClipCursor.Call(0); ok == 0 {
			return fmt.Errorf("windows: ClipCursor(NULL): %v", callErr)
		}
		w.mu.Lock()
		w.cursorClipped = false
		w.mu.Unlock()
	}
	return nil
}

func clientRectOnScreen(hwnd uintptr) (RECT, error) {
	var rc RECT
	if ok, _, callErr := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok == 0 {
		return rc, fmt.Errorf("windows: GetClientRect: %v", callErr)
	}
	tl := POINT{X: rc.Left, Y: rc.Top}
	br := POINT{X: rc.Right, Y: rc.Bottom}
	if ok, _, callErr := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&tl))); ok == 0 {
		return rc, fmt.Errorf("windows: ClientToScreen: %v", callErr)
	}
	if ok, _, callErr := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&br))); ok == 0 {
		return rc, fmt.Errorf("windows: ClientToScreen: %v", callErr)
	}
	return RECT{Left: tl.X, Top: tl.Y, Right: br.X, Bottom: br.Y}, nil
}

// SetCursorPosition moves the cursor to (x, y) physical pixels from the
// client top-left (tao: ClientToScreen + SetCursorPos).
func (a *App) SetCursorPosition(label string, x, y int) error {
	w, hwnd, err := a.liveCursorWindow(label)
	if err != nil {
		return err
	}
	w.app.dispatchMainSync(func() {
		pt := POINT{X: int32(x), Y: int32(y)}
		if ok, _, callErr := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt))); ok == 0 {
			err = fmt.Errorf("windows: ClientToScreen: %v", callErr)
			return
		}
		if ok, _, callErr := procSetCursorPos.Call(uintptr(pt.X), uintptr(pt.Y)); ok == 0 {
			err = fmt.Errorf("windows: SetCursorPos: %v", callErr)
		}
	})
	return err
}

// followCursorGrab re-applies or releases the grab after a move, resize or
// activation change. Window thread.
func (w *Window) followCursorGrab() {
	w.mu.Lock()
	active := w.cursorGrabbed || w.cursorClipped
	w.mu.Unlock()
	if !active {
		return
	}
	if err := w.refreshCursorClip(); err != nil {
		slog.Warn("windows: cursor grab", "error", err)
	}
}
