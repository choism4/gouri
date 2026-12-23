package plugin

import (
	"os"
	"syscall"
)

// birthTime returns when the file was created, or 0 if that is not known.
func birthTime(_ string, info os.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return st.CreationTime.Nanoseconds()
	}
	return 0
}
