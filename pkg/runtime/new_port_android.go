//go:build gouri_port && android

package runtime

import (
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/pkg/core"
)

// NewApp reserves the process before returning ErrPortUnavailable on Android,
// where tauriruntimewry.NativeSystem requires Android JNI handles.
func NewApp(opts ...AppOption) (core.App, error) {
	return desktopowner.Construct(func() (core.App, error) {
		_ = collectOptions(opts...)
		return nil, ErrPortUnavailable
	})
}
