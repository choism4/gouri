//go:build !windows

package tauripluginopener

import (
	"path/filepath"
	"testing"
)

func TestMissingPath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	_, empty := canonicalize("")
	for _, err := range []error{RevealItemInDir(missing), OpenPath(missing, nil), empty} {
		if err == nil || err.Error() != "No such file or directory (os error 2)" {
			t.Error(err)
		}
	}
}
