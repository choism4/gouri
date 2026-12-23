//go:build !windows

package plugin

import "os"

func canonicalRoot(root string) (string, error)                 { return root, nil }
func entryMode(_ string, mode os.FileMode) (os.FileMode, error) { return mode, nil }
