package runtime

import "github.com/choism4/gouri/pkg/core"

// SlimApp is the desktop application surface without BindStruct reflection.
// Programs using SlimApp with ipc.Handle allow the Go linker to dead-code
// eliminate unused runtime methods across internal/port.
type SlimApp interface {
	Configure(cfg core.Config) error
	Bind(command string, handler core.InvokeHandler)
	Emit(event string, payload any) error
	CreateWindow(opts core.WindowOptions) (core.Window, error)
	Run() error
	Quit()
}

// NewSlimApp creates the process desktop application without converting it to
// core.App, keeping reflect.Type.Method unreachable when BindStruct is not used.
func NewSlimApp(opts ...AppOption) (SlimApp, error) {
	return newPlatformSlimApp(func() AppOptions { return collectOptions(opts...) })
}
