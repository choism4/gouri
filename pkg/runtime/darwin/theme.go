//go:build darwin

package darwin

import (
	"fmt"

	pureobjc "github.com/ebitengine/purego/objc"
)

// WindowTheme implements plugin.WindowThemeGetter: the NSWindow's effective
// appearance (its own appearance from set_theme, else the system's), as
// tao's macOS Window::theme.
func (a *App) WindowTheme(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	var theme string
	err := w.onMainSync(func(nsWin, _ pureobjc.ID) {
		theme = appearanceThemeOnMain(nsWin)
	})
	return theme, err
}
