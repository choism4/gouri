//go:build !darwin && !windows && !(linux && (amd64 || arm64))

package plugin

import "os"

// birthTime returns when the file was created, or 0 if that is not known.
func birthTime(string, os.FileInfo) int64 { return 0 }
