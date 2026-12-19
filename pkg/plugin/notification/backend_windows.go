//go:build windows

package notification

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/choism4/gouri/pkg/plugin"
)

var (
	notifShell32DLL                           = syscall.NewLazyDLL("shell32.dll")
	notifOle32DLL                             = syscall.NewLazyDLL("ole32.dll")
	procGetCurrentProcessExplicitAppUserModel = notifShell32DLL.NewProc("GetCurrentProcessExplicitAppUserModelID")
	procCoTaskMemFree                         = notifOle32DLL.NewProc("CoTaskMemFree")
)

type windowsBackend struct {
	mu    sync.RWMutex
	appID string
}

func defaultBackend() Backend {
	return &windowsBackend{}
}

func (b *windowsBackend) SetIdentifier(identifier string) {
	b.mu.Lock()
	b.appID = strings.TrimSpace(identifier)
	b.mu.Unlock()
}

func (b *windowsBackend) resolveAppUserModelID() string {
	b.mu.RLock()
	id := b.appID
	b.mu.RUnlock()
	if id != "" {
		return id
	}
	if procID := queryCurrentProcessAppUserModelID(); procID != "" {
		return procID
	}
	return ""
}

func queryCurrentProcessAppUserModelID() string {
	if procGetCurrentProcessExplicitAppUserModel.Find() != nil {
		return ""
	}
	var raw *uint16
	hr, _, _ := procGetCurrentProcessExplicitAppUserModel.Call(uintptr(unsafe.Pointer(&raw)))
	if int32(hr) < 0 || raw == nil {
		return ""
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(raw)))
	var units []uint16
	for i := 0; ; i++ {
		u := *(*uint16)(unsafe.Add(unsafe.Pointer(raw), uintptr(i)*2))
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	return strings.TrimSpace(string(utf16.Decode(units)))
}

func findPowerShellBinary() (string, error) {
	for _, candidate := range []string{"powershell.exe", "pwsh.exe"} {
		if bin, err := exec.LookPath(candidate); err == nil {
			return bin, nil
		}
	}
	return "", fmt.Errorf("%s: Windows Toast backend requires powershell.exe or pwsh.exe", plugin.ErrCodeUnsupported)
}

func (b *windowsBackend) Notify(ctx context.Context, opts NotificationOptions) error {
	bin, err := findPowerShellBinary()
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	encoded := EncodePowerShellUTF16LE(BuildWindowsToastScriptWithAppID(opts, b.resolveAppUserModelID()))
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

func (*windowsBackend) IsPermissionGranted(_ context.Context) (bool, error) {
	_, err := findPowerShellBinary()
	return err == nil, nil
}

func (b *windowsBackend) RequestPermission(ctx context.Context) (PermissionState, error) {
	ok, err := b.IsPermissionGranted(ctx)
	if err != nil {
		return PermissionDenied, err
	}
	if ok {
		return PermissionGranted, nil
	}
	return PermissionDenied, nil
}
