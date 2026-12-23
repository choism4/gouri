//go:build windows

package windows

import "fmt"

// Theme returns the window's effective theme ("dark" or "light"), matching
// tao 0.37.3 Window::theme() (preferred theme override when set, otherwise
// the OS AppsUseLightTheme setting). Replaced by slice W1.
func (w *Window) Theme() (string, error) {
	w.mu.Lock()
	closed := w.closed || w.hwnd == 0
	pref := w.theme
	w.mu.Unlock()
	if closed {
		return "", ErrWindowClosed
	}
	if pref == "dark" || pref == "light" {
		return pref, nil
	}
	if querySystemDarkMode() {
		return "dark", nil
	}
	return "light", nil
}

// WindowTheme returns the effective theme of the window matching label.
// Replaced by slice W1.
func (a *App) WindowTheme(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	return w.Theme()
}
