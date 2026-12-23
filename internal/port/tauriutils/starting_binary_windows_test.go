// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriutils

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsStartingBinaryVerbatim(t *testing.T) {
	exe, err := CurrentExe()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := ResourceDir(PackageInfo{}, Env{})
	if err != nil || !strings.HasPrefix(exe, `\\?\`) || dir != filepath.Dir(exe) {
		t.Fatalf("exe=%q dir=%q err=%v", exe, dir, err)
	}
	t.Log("executable and resource directory both retain the verbatim Windows prefix")
}
