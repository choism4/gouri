//go:build android

package plugin

import (
	"context"
	"errors"
)

type x11Watcher interface {
	wait(ctx context.Context, noOwner bool) error
	close()
}

var watchX11ClipboardFn = watchX11Clipboard

func watchX11Clipboard() (x11Watcher, error) {
	return nil, errors.New("X11 clipboard watch unavailable on android")
}
