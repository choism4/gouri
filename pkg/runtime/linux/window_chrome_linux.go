//go:build linux

package linux

import (
	"errors"
	"fmt"
	"log/slog"
)

// SetWindowShadow is Window.setShadow, which Tauri documents as unsupported
// on Linux: GTK leaves window shadows to the window manager.
func (a *App) SetWindowShadow(label string, _ bool) error {
	if _, ok := a.WindowByLabel(label); !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return fmt.Errorf("window shadow is not supported on Linux: %w", errors.ErrUnsupported)
}

// SetWindowTitleBarStyle is Window.setTitleBarStyle, which Tauri documents
// as macOS only.
func (a *App) SetWindowTitleBarStyle(label, _ string) error {
	if _, ok := a.WindowByLabel(label); !ok {
		return fmt.Errorf("window %q not found", label)
	}
	return fmt.Errorf("title bar style is macOS only: %w", errors.ErrUnsupported)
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
