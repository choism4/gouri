package desktopadapter

import (
	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// defaultWindowIconFromResource is a test hook wrapping
// image.DefaultWindowIconFromAppIconResource, which loads the embedded Windows
// application icon resource (ID 32512).
var defaultWindowIconFromResource = image.DefaultWindowIconFromAppIconResource

func loadDefaultWindowIcon(goos string) *tauriruntime.Icon {
	if goos != "windows" {
		return nil
	}
	img, ok := defaultWindowIconFromResource()
	if !ok {
		return nil
	}
	return &tauriruntime.Icon{
		RGBA:   img.RGBA(),
		Width:  img.Width(),
		Height: img.Height(),
	}
}

// App.Ready installs a separate development icon in the macOS Dock.
// The default window icon is the fallback when codegen has no separate file.
func (app Application) dockIcon() []byte {
	if app.GOOS != "darwin" {
		return nil
	}
	if len(app.DevDockIconData) > 0 {
		return app.DevDockIconData
	}
	if len(app.WindowIconData) > 0 {
		return app.WindowIconData
	}
	return nil
}
