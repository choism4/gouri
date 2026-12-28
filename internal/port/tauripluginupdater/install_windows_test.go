// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauripluginupdater

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExtract looks at the installers and starts none.
func TestExtract(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMP", temp)
	t.Setenv("TEMP", temp)
	u := &Update{Version: "2.0.0", context: updaterContext{appName: "the app"}}
	const exe, msi = "MZ exe", "\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1 msi"
	zipped := func(name, content string) string {
		var out bytes.Buffer
		w := zip.NewWriter(&out)
		f, err := w.Create(name)
		if err == nil {
			_, err = f.Write([]byte(content))
		}
		if err == nil {
			err = w.Close()
		}
		if err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	for _, tc := range []struct {
		name, data, file, content string
		msi                       bool
	}{
		{"exe", exe, "the app-2.0.0-installer.exe", exe, false},
		{"msi", msi, "the app-2.0.0-installer.msi", msi, true},
		{"exe in a zip", zipped("setup.exe", exe), "setup.exe", exe, false},
		{"msi in a zip", zipped("setup.msi", msi), "setup.msi", msi, true},
	} {
		path, isMSI, remove, err := u.extract([]byte(tc.data))
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		content, err := os.ReadFile(path)
		if filepath.Base(path) != tc.file || !strings.HasPrefix(filepath.Base(filepath.Dir(path)), "the app-2.0.0-updater-") || isMSI != tc.msi || string(content) != tc.content || err != nil {
			t.Errorf("%s: %s, msi %v, %q, %v", tc.name, path, isMSI, content, err)
		}
		remove()
	}
	for name, want := range map[string]error{"test": ErrInvalidUpdaterFormat, zipped("readme.txt", ""): ErrBinaryNotFoundInArchive} {
		if _, _, _, err := u.extract([]byte(name)); err != want {
			t.Errorf("%q: %v, want %v", name, err, want)
		}
	}
	if _, _, _, err := u.extract([]byte(zipped("../setup.exe", exe))); err == nil {
		t.Error("a zip with a file outside of it")
	}
	u.context.noZip = true
	for _, data := range []string{zipped("setup.exe", exe), zipped("setup.msi", msi)} {
		if _, _, _, err := u.extract([]byte(data)); err != ErrInvalidUpdaterFormat {
			t.Errorf("zip feature disabled: %v", err)
		}
	}
	if _, _, remove, err := u.extract([]byte(exe)); err != nil {
		t.Error(err)
	} else {
		remove()
	}
}

func TestShellExecuteError(t *testing.T) {
	for code, want := range map[int]string{
		0: "the system is out of memory or resources", 26: "a sharing violation occurred", 31: "no application is associated with the installer",
		30: "the DDE transaction failed", 32: "the specified DLL was not found", 7: "ShellExecuteW failed with code 7",
	} {
		if got := shellExecuteError(code).Error(); got != want {
			t.Errorf("%d: %s, want %s", code, got, want)
		}
	}
	if err := shellExecuteError(5); !isPermissionDenied(err) || !strings.HasSuffix(err.Error(), "(os error 5)") {
		t.Errorf("a person who says no: %v", err)
	}
}
