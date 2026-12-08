//go:build windows

package notification

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/choism4/gouri/pkg/plugin"
)

type windowsBackend struct{}

func defaultBackend() Backend {
	return windowsBackend{}
}

func findPowerShellBinary() (string, error) {
	for _, candidate := range []string{"powershell.exe", "pwsh.exe"} {
		if bin, err := exec.LookPath(candidate); err == nil {
			return bin, nil
		}
	}
	return "", fmt.Errorf("%s: Windows Toast backend requires powershell.exe or pwsh.exe", plugin.ErrCodeUnsupported)
}

func (windowsBackend) Notify(ctx context.Context, opts NotificationOptions) error {
	bin, err := findPowerShellBinary()
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	encoded := EncodePowerShellUTF16LE(BuildWindowsToastScript(opts))
	cmd := exec.CommandContext(ctx, bin,
		"-NoProfile",
		"-NonInteractive",
		"-WindowStyle", "Hidden",
		"-EncodedCommand", encoded,
	)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%s: windows toast notification failed: %v (%s)", plugin.ErrCodeInternal, runErr, msg)
		}
		return fmt.Errorf("%s: windows toast notification failed: %v", plugin.ErrCodeInternal, runErr)
	}
	return nil
}

func (windowsBackend) IsPermissionGranted(_ context.Context) (bool, error) {
	_, err := findPowerShellBinary()
	return err == nil, nil
}

func (windowsBackend) RequestPermission(ctx context.Context) (PermissionState, error) {
	ok, err := (windowsBackend{}).IsPermissionGranted(ctx)
	if err != nil {
		return PermissionDenied, err
	}
	if ok {
		return PermissionGranted, nil
	}
	return PermissionDenied, nil
}
