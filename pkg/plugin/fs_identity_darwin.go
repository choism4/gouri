package plugin

import (
	"os"
	"syscall"
)

// identifyFile reads the identity of the file info describes. The error is one of
// fs.ErrNotExist if the file is not at path anymore.
func identifyFile(_ string, info os.FileInfo, _ fsSnapshotEntry) (fileIdentity, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileIdentity{}, nil
	}
	return fileIdentity{volume: uint64(st.Dev), file: st.Ino, born: st.Birthtimespec.Nano()}, nil
}
