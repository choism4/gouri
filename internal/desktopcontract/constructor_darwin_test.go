//go:build darwin && !ios

package desktopcontract_test

import (
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/plugin"
	desktop "github.com/choism4/gouri/pkg/runtime/darwin"
)

var (
	_ plugin.WebviewZoomController                  = (*desktop.App)(nil)
	_ func(...desktop.Option) (*desktop.App, error) = desktop.NewApp
	_ appContract                                   = (*desktop.App)(nil)
	_ windowContract                                = (*desktop.Window)(nil)
	_ core.NativeChildHost                          = (*desktop.App)(nil)
)

// Freeze the desktop option entry points, including platform-only ones.
var (
	_ = desktop.WithActivationPolicy
	_ = desktop.WithAssetProvider
	_ = desktop.WithDevMode
	_ = desktop.WithDirectIPCHandler
	_ = desktop.WithHighRefreshRate
	_ = desktop.WithIPCPolicy
	_ = desktop.WithIcon
	_ = desktop.WithInitScript
	_ = desktop.WithLogger
	_ = desktop.WithMenu
	_ = desktop.WithMenuHandler
	_ = desktop.WithObjCSchemeHandler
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
	if _, ok := app.(core.NativeChildHost); !ok {
		t.Fatal("NativeChildHost")
	}
	if _, ok := app.(plugin.WebviewZoomController); !ok {
		t.Fatal("WebviewZoomController")
	}
}
