//go:build gouri_port && ((darwin && !ios) || windows || (linux && !android))

package runtime

import (
	"errors"

	"github.com/choism4/gouri/pkg/core"
)

var errPortRuntimeUnavailable = errors.New("runtime: gouri_port requires the Tauri application and tauriruntimewry adapter")

// This factory replaces the platform constructors at build time. Keep the
// tagged build closed until it can construct a real owner with all options.
func newPlatformApp(_ AppOptions) (core.App, error) {
	return nil, errPortRuntimeUnavailable
}
