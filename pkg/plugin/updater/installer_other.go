//go:build !windows && !linux

package updater

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
)

// platformInstaller has nothing to offer beyond the macOS .app swap handled by
// defaultInstaller; other systems need updater.WithInstaller.
func platformInstaller(*Plugin) InstallerFunc { return nil }

// relaunchInstallerAvailable is false: InstallAndRelaunch always does the .app
// bundle install here.
const relaunchInstallerAvailable = false

func installForRelaunch(swapConfig, string, string, func()) (string, error) {
	return "", errors.New("updater: no installer for this system")
}

func exitForRelaunch() {}

// defaultRelaunchRunner starts targetApp with `open -n` once currentPID has exited.
func defaultRelaunchRunner(targetApp string, currentPID int) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("detached .app relaunch requires macOS (current OS: %s)", runtime.GOOS)
	}
	// Spawn a detached POSIX helper that waits for currentPID to exit and then runs `open -n <targetApp>`.
	script := `pid="$1"; app="$2"; while kill -0 "$pid" 2>/dev/null; do sleep 0.1; done; open -n "$app"`
	cmd := exec.Command("/bin/sh", "-c", script, "_", strconv.Itoa(currentPID), targetApp)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return err
	}
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	return nil
}
