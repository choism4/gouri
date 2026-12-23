package desktopadapter

import "github.com/choism4/gouri/internal/port/tauri"

// Factory makes the windows of the port. Its Build is a WindowFactory.
type Factory struct {
	// DataDirectory is for the profile of the webviews, as with WithUserDataFolder. Empty stands for
	// the directory of the application.
	DataDirectory string
}

func (f Factory) Build(app *tauri.AppHandle, w Window) (*tauri.WebviewWindow, error) {
	b, err := tauri.WebviewWindowBuilderFromConfig(app, &w.Config)
	if err != nil {
		return nil, err
	}
	if f.DataDirectory != "" {
		b = b.DataDirectory(f.DataDirectory)
	}
	return b.Build()
}
