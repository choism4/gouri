//go:build !windows

package updater

import (
	"os"
	"syscall"
)

// deviceOf returns the device id of path (not following a final symlink).
func deviceOf(path string, follow bool) (uint64, bool) {
	var (
		info os.FileInfo
		err  error
	)
	if follow {
		info, err = os.Stat(path)
	} else {
		info, err = os.Lstat(path)
	}
	if err != nil {
		return 0, false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Dev), true // Dev is int32 on darwin and uint64 on linux
}
