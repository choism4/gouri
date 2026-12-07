//go:build !darwin

package notification

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/choism4/gouri/pkg/plugin"
)

type stubBackend struct{}

func defaultBackend() Backend {
	return stubBackend{}
}

func (stubBackend) Notify(ctx context.Context, opts NotificationOptions) error {
	if runtime.GOOS == "linux" {
		if path, err := exec.LookPath("notify-send"); err == nil {
			if ctx == nil {
				ctx = context.Background()
			}
			args := []string{opts.Title}
			if strings.TrimSpace(opts.Body) != "" {
				args = append(args, opts.Body)
			}
			cmd := exec.CommandContext(ctx, path, args...)
			if out, runErr := cmd.CombinedOutput(); runErr != nil {
				return fmt.Errorf("notification notify-send: %w: %s", runErr, strings.TrimSpace(string(out)))
			}
			return nil
		}
	}
	return fmt.Errorf("%s: native notifications require a platform backend on %s", plugin.ErrCodeUnsupported, runtime.GOOS)
}

func (stubBackend) IsPermissionGranted(_ context.Context) (bool, error) {
	if runtime.GOOS == "linux" {
		_, err := exec.LookPath("notify-send")
		return err == nil, nil
	}
	return false, nil
}

func (stubBackend) RequestPermission(ctx context.Context) (PermissionState, error) {
	ok, err := (stubBackend{}).IsPermissionGranted(ctx)
	if err != nil {
		return PermissionDenied, err
	}
	if ok {
		return PermissionGranted, nil
	}
	return PermissionDenied, nil
}
