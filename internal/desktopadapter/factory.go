package desktopadapter

import "github.com/choism4/gouri/internal/port/tauri"

// Factory makes the windows of the port. Its Build is a WindowFactory.
type Factory struct {
	// DataDirectory is for the profile of the webviews, as with WithUserDataFolder. Empty stands for
	// the directory of the application.
	DataDirectory string
	// Prepare changes the builder of each window.
	Prepare func(app *tauri.AppHandle, b *tauri.WebviewWindowBuilder) (*tauri.WebviewWindowBuilder, error)
	// Made gets the webview of each window before its page can run a script.
	Made func(view tauri.PlatformWebview)
}

// Build does not look at Window.GlobalTauri, which belongs to the scripts of step 7, nor at
// Window.MacOSPrivateAPI: the port switches background throttling off with a public setting of WebKit.
func (f Factory) Build(app *tauri.AppHandle, w Window) (*tauri.WebviewWindow, error) {
	b, err := tauri.WebviewWindowBuilderFromConfig(app, &w.Config)
	if err != nil {
		return nil, err
	}
	if f.DataDirectory != "" {
		b = b.DataDirectory(f.DataDirectory)
	}
	if f.Prepare != nil {
		if b, err = f.Prepare(app, b); err != nil {
			return nil, err
		}
	}
	window, err := b.Build()
	if err == nil && f.Made != nil {
		err = window.WithWebview(f.Made)
	}
	return window, err
}
