//go:build gouri_port && ((darwin && !ios) || windows || linux)

package runtime

import (
	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/pkg/core"
)

func newPlatformApp(_ AppOptions) (core.App, error) { return desktopadapter.Unavailable[core.App]() }
