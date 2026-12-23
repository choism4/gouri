package plugin

import (
	"os"
	"syscall"
)

// birthTime returns when the file was created, or 0 if that is not known.
func birthTime(_ string, info os.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return st.Birthtimespec.Nano()
	}
	return 0
}
