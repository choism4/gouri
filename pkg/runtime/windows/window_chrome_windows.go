//go:build windows

package windows

import (
	"errors"
	"fmt"
	"log/slog"
	"unsafe"
)

const (
	dwmwaNCRenderingPolicy  = 2
	dwmwaWindowCornerPref   = 33
	dwmncrpUseWindowStyle   = 0
	dwmncrpEnabled          = 2
	dwmwcpDefault           = 0
	dwmwcpDoNotRound        = 1
	dwmwcpRound             = 2
	shadowFrameMarginPixels = 1
)

var procDwmExtendFrameIntoClientArea = dwmapiDLL.NewProc("DwmExtendFrameIntoClientArea")

// dwmMargins is MARGINS.
type dwmMargins struct {
	Left, Right, Top, Bottom int32
}

// SetWindowShadow is Window.setShadow on Windows (tao set_undecorated_shadow):
// a decorated window always keeps its DWM shadow, so the value only takes
// effect while the window is undecorated, now or after setDecorations(false).
func (a *App) SetWindowShadow(label string, enable bool) error {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	w.mu.Lock()
	if w.closed || w.hwnd == 0 {
		w.mu.Unlock()
		return ErrWindowClosed
	}
	w.shadow = enable
	w.mu.Unlock()
	var err error
	w.app.dispatchMainSync(func() { err = w.applyUndecoratedShadowOnMain() })
	return err
}

// applyUndecoratedShadowOnMain gives an undecorated (WS_POPUP) window the DWM
// shadow by enabling non-client rendering and extending the frame 1px into
// the client area, the way tao does for undecorated windows; on Windows 11
// the window also gets rounded corners. A decorated window goes back to the
// style's own rendering. UI thread.
func (w *Window) applyUndecoratedShadowOnMain() error {
	w.mu.Lock()
	hwnd := w.hwnd
	enable := w.shadow
	w.mu.Unlock()
	if hwnd == 0 {
		return ErrWindowClosed
	}
	if procDwmExtendFrameIntoClientArea.Find() != nil || procDwmSetWindowAttribute.Find() != nil {
		return fmt.Errorf("window shadow: dwmapi is unavailable: %w", errors.ErrUnsupported)
	}
	if w.IsFullscreen() {
		// Fullscreen borrows WS_POPUP; the value applies when it ends.
		return nil
	}
	undecorated := getWindowLongStyle(hwnd)&WS_POPUP != 0
	policy, margin, corner := uint32(dwmncrpUseWindowStyle), int32(0), uint32(dwmwcpDefault)
	if undecorated {
		if enable {
			policy, margin, corner = dwmncrpEnabled, shadowFrameMarginPixels, dwmwcpRound
		} else {
			corner = dwmwcpDoNotRound
		}
	}
	if hr, _, _ := procDwmSetWindowAttribute.Call(hwnd, dwmwaNCRenderingPolicy, uintptr(unsafe.Pointer(&policy)), unsafe.Sizeof(policy)); !SucceededHRESULT(hr) {
		return fmt.Errorf("window shadow: DwmSetWindowAttribute(NCRENDERING_POLICY): HRESULT 0x%08x", uint32(hr))
	}
	m := dwmMargins{margin, margin, margin, margin}
	if hr, _, _ := procDwmExtendFrameIntoClientArea.Call(hwnd, uintptr(unsafe.Pointer(&m))); !SucceededHRESULT(hr) {
		return fmt.Errorf("window shadow: DwmExtendFrameIntoClientArea: HRESULT 0x%08x", uint32(hr))
	}
	// Corner preference exists from Windows 11; Windows 10 rejects the
	// attribute and keeps square corners, which is what tao gets there too.
	if hr, _, _ := procDwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPref, uintptr(unsafe.Pointer(&corner)), unsafe.Sizeof(corner)); !SucceededHRESULT(hr) {
		slog.Debug("window shadow: corner preference not applied (pre-Windows 11)", "window", w.id, "hresult", fmt.Sprintf("0x%08x", uint32(hr)))
	}
	return nil
}

// SetWindowTitleBarStyle is Window.setTitleBarStyle, which is macOS only:
// on Windows Tauri resolves it without changing the window, and so does
// Gouri, so a migrated app does not start throwing.
func (a *App) SetWindowTitleBarStyle(label, _ string) error {
	if _, ok := a.WindowByLabel(label); !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return nil
}

// SetWindowSimpleFullscreen is Window.setSimpleFullscreen: on Windows it is
// the same as setFullscreen, as in Tauri.
func (a *App) SetWindowSimpleFullscreen(label string, enable bool) error {
	return a.SetWindowFullscreen(label, enable)
}

// emitCreated announces a new window to every page, as Tauri does when a
// WebviewWindow is built: tauri://webview-created, then tauri://window-created,
// both with {label}.
func (a *App) emitCreated(label string) {
	payload := map[string]string{"label": label}
	for _, event := range []string{"tauri://webview-created", "tauri://window-created"} {
		if err := a.Emit(event, payload); err != nil {
			slog.Warn("created event not emitted", "event", event, "window", label, "error", err)
		}
	}
}
