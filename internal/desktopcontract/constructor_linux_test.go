//go:build linux

package desktopcontract_test

import (
	"testing"

	"github.com/choism4/gouri/pkg/core"
	desktop "github.com/choism4/gouri/pkg/runtime/linux"
)

var (
	_ func(...desktop.Option) (*desktop.App, error) = desktop.NewApp
	_ appContract                                   = (*desktop.App)(nil)
	_ windowContract                                = (*desktop.Window)(nil)
)

// Freeze the desktop option entry points, including platform-only ones.
var (
	_ = desktop.WithAssetProvider
	_ = desktop.WithBinaryRegistry
	_ = desktop.WithDevMode
	_ = desktop.WithDirectIPCHandler
	_ = desktop.WithIPCPolicy
	_ = desktop.WithIcon
	_ = desktop.WithInitScript
	_ = desktop.WithLocalFileRoot
	_ = desktop.WithLogger
	_ = desktop.WithMenu
	_ = desktop.WithMenuHandler
	_ = desktop.WithOnDownload
	_ = desktop.WithOnExitRequested
	_ = desktop.WithOnNavigation
	_ = desktop.WithOnOpenURLs
	_ = desktop.WithOnPageLoad
	_ = desktop.WithOnReopen
	_ = desktop.WithOnWebContentProcessTerminate
	_ = desktop.WithOnWindowCloseRequested
	_ = desktop.WithOnWindowDPIChanged
	_ = desktop.WithOnWindowDestroyed
	_ = desktop.WithOnWindowFocusChanged
	_ = desktop.WithOnWindowLiveResize
	_ = desktop.WithOnWindowResized
	_ = desktop.WithOnWindowMoved
	_ = desktop.WithRawIPCHandler
	_ = desktop.WithRouter
	_ = desktop.WithSchemeHandler
	_ = desktop.WithSmokeTest
	_ = desktop.WithUserAgent
	_ = desktop.WithWindowLifecycleHooks
)

func checkPlatform(t *testing.T, app core.App) {
	t.Helper()
}
