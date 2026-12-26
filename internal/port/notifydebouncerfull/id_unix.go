//go:build unix

package notifydebouncerfull

import (
	"os"
	"syscall"
)

func fileID(_ string, info os.FileInfo) any {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return [2]uint64{uint64(st.Dev), uint64(st.Ino)} //nolint:gosec // keeps its bits
	}
	return nil
}
