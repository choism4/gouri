package runtime

import (
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/pkg/core"
)

// newPlatformApp refuses: on Android the application is made by the mobile package, with the handles of the activity.
func newPlatformApp(func() AppOptions) (core.App, error) { return desktopowner.Unavailable[core.App]() }

func newPlatformSlimApp(func() AppOptions) (SlimApp, error) {
	return desktopowner.Unavailable[SlimApp]()
}

func windowByLabel(core.App, string) core.Window { return nil }

func onMenuEvent(core.App, MenuEventHandler) error { return ErrUnsupportedPlatform }
