//go:build windows

package windows

// ShowApp is @tauri-apps/api/app show(), which is macOS only; elsewhere
// Tauri resolves it without doing anything, and so does Gouri, so a
// migrated app does not start throwing.
func (a *App) ShowApp() error { return nil }

// HideApp is @tauri-apps/api/app hide(), which is macOS only; elsewhere
// Tauri resolves it without doing anything, and so does Gouri.
func (a *App) HideApp() error { return nil }

// SetDockVisibility is setDockVisibility, which is macOS only; elsewhere
// Tauri resolves it without doing anything, and so does Gouri.
func (a *App) SetDockVisibility(bool) error { return nil }
