//go:build !unix

package plugin

import "io/fs"

// fileInoOf reports nothing where a directory listing's FileInfo carries no
// file index (Windows); replacements are then seen through size and modTime.
func fileInoOf(fs.FileInfo) fsFileIno { return fsFileIno{} }
