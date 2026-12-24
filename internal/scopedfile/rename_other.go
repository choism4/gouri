//go:build (!darwin || ios) && !linux

package scopedfile

import (
	"os"
	"path/filepath"
)

// Go cannot rename across two different Roots. Recheck both directories
// immediately before the path-based call.
func renameBetween(from *os.File, old string, to *os.File, name string) error {
	for _, dir := range []*os.File{from, to} {
		check, err := Open(dir.Name(), os.O_RDONLY, 0)
		if err != nil {
			return err
		}
		check.Close()
	}
	return os.Rename(filepath.Join(from.Name(), old), filepath.Join(to.Name(), name))
}
