//go:build darwin && !ios

package desktopcontract_test

import (
	"github.com/choism4/gouri/pkg/core"
	desktop "github.com/choism4/gouri/pkg/runtime/darwin"
)

var (
	_ func(...desktop.Option) (*desktop.App, error) = desktop.NewApp
	_ appContract                                   = (*desktop.App)(nil)
	_ windowContract                                = (*desktop.Window)(nil)
	_ core.NativeChildHost                          = (*desktop.App)(nil)
)
