//go:build !darwin && !windows && !(linux && (amd64 || arm64))

package plugin

import "os"

// fileIdentifier reads the identities for one scan.
type fileIdentifier struct{}

// identify does not know the identity of a file here.
func (*fileIdentifier) identify(string, os.FileInfo, fsSnapshotEntry) (fileIdentity, error) {
	return fileIdentity{}, nil
}
