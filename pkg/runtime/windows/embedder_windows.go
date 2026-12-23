//go:build windows

package windows

import (
	"fmt"
	"unsafe"
)

// SetQuitOnLastWindowClosed controls whether the App ends its event loop when the
// last window closes (the default). An embedder that applies its own exit policy,
// such as Tauri's preventable RunEvent::ExitRequested, turns it off and calls Quit.
func (a *App) SetQuitOnLastWindowClosed(quit bool) {
	a.stayRunning.Store(!quit)
}

func (a *App) lastWindowClosed(remaining int) {
	if remaining == 0 && a.running.Load() && !a.stayRunning.Load() {
		a.Quit()
	}
}

// SetMessageHook installs a function that sees every message the UI loop
// retrieves before it is translated, and returns true to consume it (tao
// with_msg_hook, used for menu accelerators). msg is a *MSG. Call it on the UI
// thread before Run.
func (a *App) SetMessageHook(fn func(msg uintptr) bool) {
	a.messageHook = fn
}

func (a *App) runMessageHook(msg *MSG) bool {
	return a.messageHook != nil && a.messageHook(uintptr(unsafe.Pointer(msg)))
}

// WindowURL returns the URL the window's WebView2 currently shows, or the URL it
// will load once its controller exists.
func (a *App) WindowURL(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	var out string
	a.dispatchMainSync(func() {
		w.mu.Lock()
		webView, pending := w.webView, w.pendingURL
		w.mu.Unlock()
		if webView != nil {
			out = webView.GetSource()
		}
		if out == "" {
			out = pending
		}
	})
	return out, nil
}

// WindowWebView2 returns the window's ICoreWebView2Controller and
// ICoreWebView2Environment as borrowed COM pointers, or zeros while the
// controller is still being created. Use them on the UI thread only.
func (a *App) WindowWebView2(label string) (controller, environment uintptr) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return 0, 0
	}
	w.mu.Lock()
	ctrl := w.controller
	w.mu.Unlock()
	a.envMu.Lock()
	env := a.env
	a.envMu.Unlock()
	if ctrl == nil || env == nil {
		return 0, 0
	}
	return uintptr(unsafe.Pointer(ctrl)), uintptr(unsafe.Pointer(env))
}

// WindowTheme returns the window's effective theme, "light" or "dark".
func (a *App) WindowTheme(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.darkMode {
		return "dark", nil
	}
	return "light", nil
}
