//go:build gouri_port && windows

package runtime

import "github.com/choism4/gouri/internal/desktopadapter"

type platformApp = desktopadapter.WindowsApp

func wrapPlatformApp(app *desktopadapter.App) platformApp {
	return desktopadapter.WindowsApp{App: app}
}
