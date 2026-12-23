package plugin

import (
	"os"
	"syscall"
)

// fileIdentifier reads the identities for one scan.
type fileIdentifier struct{}

// identify returns the identity of the file info describes. It is part of info, so nothing is read.
func (*fileIdentifier) identify(_ string, info os.FileInfo, _ fsSnapshotEntry) (fileIdentity, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileIdentity{}, nil
	}
	return fileIdentity{volume: uint64(st.Dev), file: st.Ino, born: st.Birthtimespec.Nano()}, nil
}
