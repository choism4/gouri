// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build linux && !android

package tauripluginupdater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// TestInstallAppimage has the tests of install_appimage upstream.
func TestInstallAppimage(t *testing.T) {
	const installed = "\x7fELF installed AppImage"
	payload := append([]byte("\x7fELF new AppImage"), make([]byte, 64)...)
	compressed := func(name string, content []byte) []byte {
		var out bytes.Buffer
		z := gzip.NewWriter(&out)
		w := tar.NewWriter(z)
		if err := w.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Size: int64(len(content)), Mode: 0o755}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(w.Close(), z.Close()); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"no AppImage", []byte("not an AppImage"), ErrInvalidUpdaterFormat},
		{"an AppImage", payload, nil},
		{"a compressed AppImage", compressed("app.AppImage", payload), nil},
		{"an archive without one", compressed("readme.txt", []byte("hello")), ErrBinaryNotFoundInArchive},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "app.AppImage")
		if err := os.WriteFile(path, []byte(installed), 0o755); err != nil {
			t.Fatal(err)
		}
		// Set the installed application's mode independently of the test
		// process's umask before checking that the installer preserves it.
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := (&Update{extractPath: path}).installInner(tc.data); err != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
		want := installed
		if tc.want == nil {
			want = string(payload)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Errorf("%s: the app is %q, %v", tc.name, got, err)
		}
		if info, err := os.Stat(path); err != nil || info.Mode() != 0o755 {
			t.Errorf("%s: the app is %v, %v", tc.name, info, err)
		}
		if files, _ := os.ReadDir(dir); len(files) != 1 {
			t.Errorf("%s: left behind %v", tc.name, files)
		}
	}
	if err := (&Update{extractPath: filepath.Join(t.TempDir(), "gone")}).installInner(payload); err == nil || err.Error() != "No such file or directory (os error 2)" {
		t.Errorf("an app that is gone: %v", err)
	}
}

// TestInstallPackage: the kind of the installed program decides, and only one that is not known asks the update.
func TestInstallPackage(t *testing.T) {
	dir := t.TempDir()
	// pkexec notes its arguments and stands for the system.
	if err := os.WriteFile(filepath.Join(dir, "pkexec"), []byte("#!/bin/sh\necho \"$1 $2 ${3##*.}\" > "+dir+"/ran\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	app := filepath.Join(dir, "app")
	if err := os.WriteFile(app, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	deb := []byte("!<arch>\ndebian-binary and more")
	rpm := append([]byte("\xED\xAB\xEE\xDB"), make([]byte, 100)...)
	for _, tc := range []struct {
		bundle tauriutils.BundleType
		data   []byte
		want   string
	}{
		{tauriutils.BundleTypeDeb, deb, "dpkg -i deb"},
		{tauriutils.BundleTypeDeb, rpm, ""},
		{tauriutils.BundleTypeRpm, rpm, "rpm -U rpm"},
		{tauriutils.BundleTypeRpm, deb, ""},
		{tauriutils.BundleTypeAppImage, deb, ""},
		{"", deb, "dpkg -i deb"},
		{"", rpm, "rpm -U rpm"},
	} {
		_ = os.Remove(filepath.Join(dir, "ran"))
		setBundleType(t, tc.bundle)
		err := (&Update{extractPath: app}).installInner(tc.data)
		ran, _ := os.ReadFile(filepath.Join(dir, "ran"))
		if got := strings.TrimSpace(string(ran)); got != tc.want || (tc.want == "") != (err == ErrInvalidUpdaterFormat) {
			t.Errorf("%q with %.12q: ran %q, %v", tc.bundle, tc.data, got, err)
		}
	}
	if raw, err := os.ReadFile(app); err != nil || string(raw) != "old" {
		t.Errorf("the program is %q, %v", raw, err)
	}
}
