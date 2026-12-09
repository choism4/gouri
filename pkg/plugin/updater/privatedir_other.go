//go:build !windows

package updater

import "os"

// privateDir creates a new temp directory only the current user can access.
func privateDir(prefix string) (string, error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

// lockDir is a no-op: the 0700 directory already keeps other users out.
func lockDir(string) error { return nil }

// holdFiles is a no-op outside Windows.
func holdFiles(string) (func(), error) { return func() {}, nil }
