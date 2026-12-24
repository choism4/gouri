//go:build !gouri_port || ((!darwin || ios) && !windows && !linux)

package runtime

import "github.com/choism4/gouri/pkg/core"

// NewApp constructs the native OS runtime implementing core.App for the active GOOS.
func NewApp(opts ...AppOption) (core.App, error) {
	return newPlatformApp(collectOptions(opts...))
}
