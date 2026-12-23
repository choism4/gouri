//go:build (!darwin || ios) && !windows && !linux

package notification

import (
	"context"
	"fmt"
	"runtime"

	"github.com/choism4/gouri/pkg/plugin"
)

type stubBackend struct{}

func defaultBackend() Backend {
	return stubBackend{}
}

func (stubBackend) Notify(_ context.Context, _ NotificationOptions) error {
	return fmt.Errorf("%s: native notifications require a platform backend on %s", plugin.ErrCodeUnsupported, runtime.GOOS)
}

func (stubBackend) IsPermissionGranted(_ context.Context) (bool, error) {
	return false, nil
}

func (stubBackend) RequestPermission(_ context.Context) (PermissionState, error) {
	return PermissionDenied, nil
}
