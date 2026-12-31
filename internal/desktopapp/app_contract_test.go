//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import "github.com/choism4/gouri/pkg/core"

// Verify at test-compile time that *App satisfies core.App without forcing
// a global core.App itab into binaries that use SlimApp.
var _ core.App = (*App)(nil)
