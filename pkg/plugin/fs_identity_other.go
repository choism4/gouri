//go:build !darwin && !windows && !(linux && (amd64 || arm64))

package plugin

import "os"

// identifyFile does not know the identity of a file here.
func identifyFile(string, os.FileInfo, fsSnapshotEntry) (fileIdentity, error) {
	return fileIdentity{}, nil
}
