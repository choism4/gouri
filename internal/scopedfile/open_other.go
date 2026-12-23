//go:build !unix && !windows

package scopedfile

import (
	"os"
	"path/filepath"
)

// Open confines any further link resolution to the checked parent.
func Open(path string, flags int, mode os.FileMode) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.OpenFile(filepath.Base(path), flags, mode)
}

const directoryFlag = 0
