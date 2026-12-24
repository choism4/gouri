//go:build gouri_port && linux && !android

package runtime

import "github.com/choism4/gouri/internal/desktopadapter"

type platformApp = desktopadapter.LinuxApp

func wrapPlatformApp(app *desktopadapter.App) platformApp {
	return desktopadapter.LinuxApp{App: app}
}
