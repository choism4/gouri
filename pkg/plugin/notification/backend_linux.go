//go:build linux

package notification

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/choism4/gouri/pkg/plugin"
)

type linuxBackend struct{}

func defaultBackend() Backend {
	return linuxBackend{}
}

func (linuxBackend) Notify(ctx context.Context, opts NotificationOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if bin, err := exec.LookPath("notify-send"); err == nil {
		args := []string{}
		if icon := strings.TrimSpace(opts.Icon); icon != "" && !strings.HasPrefix(icon, "-") {
			args = append(args, "-i", icon)
		}
		args = append(args, "--", opts.Title)
		if body := buildLinuxNotificationBody(opts); body != "" {
			args = append(args, body)
		}
		cmd := exec.CommandContext(ctx, bin, args...)
		if out, runErr := cmd.CombinedOutput(); runErr != nil {
			return fmt.Errorf("%s: notification notify-send: %v (%s)", plugin.ErrCodeInternal, runErr, strings.TrimSpace(string(out)))
		}
		return nil
	}

	if gdbusBin, err := exec.LookPath("gdbus"); err == nil {
		replacesID := "0"
		if opts.ID > 0 {
			replacesID = strconv.Itoa(opts.ID)
		}
		cmd := exec.CommandContext(ctx, gdbusBin,
			"call", "--session",
			"--dest", "org.freedesktop.Notifications",
			"--object-path", "/org/freedesktop/Notifications",
			"--method", "org.freedesktop.Notifications.Notify",
			"Gouri",
			replacesID,
			strings.TrimSpace(opts.Icon),
			opts.Title,
			buildLinuxNotificationBody(opts),
			"[]",
			"{}",
			"-1",
		)
		if out, runErr := cmd.CombinedOutput(); runErr != nil {
			return fmt.Errorf("%s: notification gdbus: %v (%s)", plugin.ErrCodeInternal, runErr, strings.TrimSpace(string(out)))
		}
		return nil
	}

	return fmt.Errorf("%s: linux notifications require notify-send or gdbus", plugin.ErrCodeUnsupported)
}

func (linuxBackend) IsPermissionGranted(_ context.Context) (bool, error) {
	if _, err := exec.LookPath("notify-send"); err == nil {
		return true, nil
	}
	if _, err := exec.LookPath("gdbus"); err == nil {
		return true, nil
	}
	return false, nil
}

func (linuxBackend) RequestPermission(ctx context.Context) (PermissionState, error) {
	ok, err := (linuxBackend{}).IsPermissionGranted(ctx)
	if err != nil {
		return PermissionDenied, err
	}
	if ok {
		return PermissionGranted, nil
	}
	return PermissionDenied, nil
}

func buildLinuxNotificationBody(opts NotificationOptions) string {
	sub := strings.TrimSpace(opts.Subtitle)
	body := strings.TrimSpace(opts.Body)
	switch {
	case sub != "" && body != "":
		return sub + "\n" + body
	case sub != "":
		return sub
	default:
		return body
	}
}
