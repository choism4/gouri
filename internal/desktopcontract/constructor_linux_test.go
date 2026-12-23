//go:build linux

package desktopcontract_test

import (
	desktop "github.com/choism4/gouri/pkg/runtime/linux"
)

var (
	_ func(...desktop.Option) (*desktop.App, error) = desktop.NewApp
	_ appContract                                   = (*desktop.App)(nil)
	_ windowContract                                = (*desktop.Window)(nil)
)
