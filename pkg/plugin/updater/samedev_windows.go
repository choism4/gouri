//go:build windows

package updater

import (
	"os"
	"path/filepath"
	"strings"
)

// deviceOf identifies the volume of path by its volume name; renames work within one.
func deviceOf(path string, follow bool) (uint64, bool) {
	if _, err := os.Lstat(path); err != nil {
		return 0, false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return 0, false
	}
	var h uint64 = 14695981039346656037
	for _, c := range strings.ToLower(filepath.VolumeName(abs)) {
		h = (h ^ uint64(c)) * 1099511628211
	}
	return h, true
}
