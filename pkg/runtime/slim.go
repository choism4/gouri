package runtime

import "github.com/choism4/gouri/pkg/core"

// SlimApp is the desktop application interface without BindStruct.
// Choose NewSlimApp instead of NewApp when commands are registered with Bind or
// ipc.Handle* and smaller binaries matter; the only method missing compared to
// core.App is BindStruct. Calling BindStruct anywhere in the program (directly
// or through core.App) links reflect.Method back in and forfeits the size gain.
type SlimApp interface {
	Configure(cfg core.Config) error
	Bind(command string, handler core.InvokeHandler)
	Emit(event string, payload any) error
	CreateWindow(opts core.WindowOptions) (core.Window, error)
	Run() error
	Quit()
}

// NewSlimApp creates the process desktop application without converting it to core.App.
func NewSlimApp(opts ...AppOption) (SlimApp, error) {
	return newPlatformSlimApp(func() AppOptions { return collectOptions(opts...) })
}
