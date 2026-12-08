//go:build !darwin

package updater

import "errors"

var errSwapUnsupported = errors.New("atomic bundle swap is only available on macOS")

// swapPaths reports that the atomic swap is unavailable, so InstallBundle uses renames.
func swapPaths(_, _ string) error { return errSwapUnsupported }

// runPrivilegedShell is only implemented on macOS.
func runPrivilegedShell(string) error {
	return errors.New("installing with administrator privileges is only supported on macOS")
}
