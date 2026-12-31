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

func windowByLabel(SlimApp, string) core.Window { return nil }

func onMenuEvent(SlimApp, MenuEventHandler) error { return ErrUnsupportedPlatform }
