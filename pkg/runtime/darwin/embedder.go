//go:build darwin

package darwin

import (
	"fmt"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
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

// WindowURL returns the URL the window's WKWebView currently shows.
func (a *App) WindowURL(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	var out string
	err := w.onMainSync(func(_, webView pureobjc.ID) {
		if u := webView.Send(objc.Sel("URL")); u != 0 {
			out = objc.GoString(u.Send(objc.Sel("absoluteString")))
		}
	})
	return out, err
}

// SetDefaultMenu controls whether Run installs core.DefaultMenu when no menu was
// configured (the default). An embedder whose guest installs its own NSApp main
// menu before Run, as Tauri does, turns it off so Run does not replace that menu.
func (a *App) SetDefaultMenu(install bool) {
	a.noDefaultMenu.Store(!install)
}

// WindowTheme returns the window's effective appearance, "light" or "dark".
func (a *App) WindowTheme(label string) (string, error) {
	w, ok := a.WindowByLabel(label)
	if !ok {
		return "", fmt.Errorf("window %q not found", label)
	}
	var theme string
	err := w.onMainSync(func(_, webView pureobjc.ID) {
		theme = appearanceThemeOnMain(webView)
	})
	return theme, err
}
