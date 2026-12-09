//go:build linux

package linux

import (
	"fmt"
	"log/slog"
)

// SetWindowShadow is Window.setShadow. Linux has none (GTK leaves window
// shadows to the window manager); Tauri resolves it without changing the
// window, and so does Gouri, so a migrated app does not start throwing.
func (a *App) SetWindowShadow(label string, _ bool) error {
	if _, ok := a.WindowByLabel(label); !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return nil
}

// SetWindowTitleBarStyle is Window.setTitleBarStyle, which is macOS only;
// on Linux Tauri resolves it without changing the window, and so does Gouri.
func (a *App) SetWindowTitleBarStyle(label, _ string) error {
	if _, ok := a.WindowByLabel(label); !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return nil
}

// SetWindowSimpleFullscreen is Window.setSimpleFullscreen: on Linux it is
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
