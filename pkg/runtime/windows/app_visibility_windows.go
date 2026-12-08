//go:build windows

package windows

import (
	"errors"
	"fmt"
)

// ShowApp is @tauri-apps/api/app show(), which Tauri documents as macOS only.
func (a *App) ShowApp() error {
	return fmt.Errorf("showing the application is macOS only: %w", errors.ErrUnsupported)
}

// HideApp is @tauri-apps/api/app hide(), which Tauri documents as macOS only.
func (a *App) HideApp() error {
	return fmt.Errorf("hiding the application is macOS only: %w", errors.ErrUnsupported)
}

// SetDockVisibility is setDockVisibility, which Tauri documents as macOS only.
func (a *App) SetDockVisibility(bool) error {
	return fmt.Errorf("dock visibility is macOS only: %w", errors.ErrUnsupported)
}
