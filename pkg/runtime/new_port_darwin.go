//go:build gouri_port && darwin && !ios

package runtime

import "github.com/choism4/gouri/internal/desktopadapter"

type platformApp = desktopadapter.DarwinApp

func wrapPlatformApp(app *desktopadapter.App) platformApp {
	return desktopadapter.DarwinApp{App: app}
}
