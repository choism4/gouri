//go:build !windows

package updater

import (
	"os"
	"path/filepath"
)

// writePrivateCopy writes data to a new temp directory only the current user can
// access and returns its path; cleanup removes it.
func writePrivateCopy(data []byte) (path string, cleanup func(), err error) {
	dir, err := os.MkdirTemp("", "gouri-verified-update-")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	if err := os.Chmod(dir, 0o700); err != nil {
		cleanup()
		return "", nil, err
	}
	path = filepath.Join(dir, "update")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}
