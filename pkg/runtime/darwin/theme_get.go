//go:build darwin && !ios

package darwin

import (
	"fmt"

	pureobjc "github.com/ebitengine/purego/objc"
)

// Theme returns the native NSWindow appearance ("dark" or "light"), matching
// tao 0.37.3 Window::theme() (bestMatchFromAppearancesWithNames: against
// NSAppearanceNameAqua and NSAppearanceNameDarkAqua). Replaced by slice M1.
func (w *Window) Theme() (string, error) {
	theme := "light"
	err := w.onMainSync(func(nsWin, _ pureobjc.ID) {
		theme = appearanceThemeOnMain(nsWin)
	})
	return theme, err
}

// WindowTheme returns the native appearance theme of the window matching label.
// Replaced by slice M1.
func (a *App) WindowTheme(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	return w.Theme()
}
