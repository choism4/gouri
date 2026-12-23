//go:build !darwin || ios

package path

import "os"

func platformTempDir() string {
	return os.TempDir()
}
