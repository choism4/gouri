//go:build !windows

package scopedfile

import "os"

// Exclusive creation relative to a verified directory already binds the name.
func verifyName(*os.File, string) error { return nil }
