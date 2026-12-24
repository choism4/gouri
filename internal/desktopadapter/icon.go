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
