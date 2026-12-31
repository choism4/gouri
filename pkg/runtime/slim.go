package runtime

import "github.com/choism4/gouri/pkg/core"

// SlimApp is the desktop application interface without BindStruct reflection.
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
