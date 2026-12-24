//go:build !windows

package plugin

import (
	"os"

	"github.com/choism4/gouri/internal/scopedfile"
)

func canonicalRoot(root string) (string, error)                 { return root, nil }
func entryMode(_ string, mode os.FileMode) (os.FileMode, error) { return mode, nil }

// watchEntryInfo stats through scopedfile so a watched parent exchanged for a
// symlink between listing and stat cannot expose metadata from outside.
func watchEntryInfo(path string, _ os.DirEntry) (os.FileInfo, error) {
	return scopedfile.Lstat(path)
}
