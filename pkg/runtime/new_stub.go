//go:build (!darwin || ios) && !windows && !linux

package runtime

import (
	"fmt"
	goruntime "runtime"

	"github.com/choism4/gouri/pkg/core"
)

func newPlatformApp(func() AppOptions) (core.App, error) {
	return nil, fmt.Errorf("%w: %s", ErrUnsupportedPlatform, goruntime.GOOS)
}

func newPlatformSlimApp(func() AppOptions) (SlimApp, error) {
	return nil, fmt.Errorf("%w: %s", ErrUnsupportedPlatform, goruntime.GOOS)
}

func windowByLabel(core.App, string) core.Window { return nil }

func onMenuEvent(core.App, MenuEventHandler) error { return ErrUnsupportedPlatform }
