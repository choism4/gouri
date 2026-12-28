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
		name  string
		data  []byte
		noZip bool
		want  error
	}{
		{"no AppImage", []byte("not an AppImage"), false, ErrInvalidUpdaterFormat},
		{"an AppImage", payload, false, nil},
		{"a compressed AppImage", compressed("app.AppImage", payload), false, nil},
		{"an archive without one", compressed("readme.txt", []byte("hello")), false, ErrBinaryNotFoundInArchive},
		{"a compressed AppImage without zip", compressed("app.AppImage", payload), true, ErrInvalidUpdaterFormat},
		{"a raw AppImage without zip", payload, true, nil},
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
		var builder UpdaterBuilder
		if tc.noZip {
			builder.NoZip()
		}
		if err := (&Update{extractPath: path, context: builder.context}).installInner(tc.data); err != tc.want {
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

func TestLinuxInstaller(t *testing.T) {
	const (
		app = tauriutils.BundleTypeAppImage
		deb = tauriutils.BundleTypeDeb
		rpm = tauriutils.BundleTypeRpm
	)
	for _, tc := range []struct {
		version          string
		bundle           tauriutils.BundleType
		owned, checkDpkg bool
		want             tauriutils.BundleType
	}{
		{"2.0.0", deb, true, false, app},
		{"2.1.0", rpm, true, true, deb},
		{"2.9.0", deb, false, true, app},
		{"2.9.0", "", true, true, deb},
		{"2.10.0", "", true, false, app},
		{"2.10.0", rpm, true, false, rpm},
		{"2.14.1", deb, false, false, deb},
		{"2.14.1", "", false, false, app},
		{"", "", true, false, app},
		{"", rpm, false, false, rpm},
	} {
		u := &Update{context: updaterContext{fromTauri: true, api: apiForVersion(tc.version)}, extractPath: "/usr/bin/test app"}
		checked := false
		got := u.linuxInstaller(tc.bundle, []byte("!<arch>\ndebian-binary"), func(path string) bool {
			checked = true
			if path != u.extractPath {
				t.Error(path)
			}
			return tc.owned
		})
		if got != tc.want || checked != tc.checkDpkg {
			t.Errorf("%q / %q: installer %q, checked dpkg %v, want %q, %v", tc.version, tc.bundle, got, checked, tc.want, tc.checkDpkg)
		}
	}
}

func TestDebPackageOwnership(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	// Check the exact path and argv without calling the host package manager.
	if err := os.WriteFile(filepath.Join(dir, "dpkg"), []byte(`#!/bin/sh
[ "$#" = 2 ] && [ "$1" = "-S" ] && [ "$2" = "/usr/bin/sample app" ]
`), 0o755); err != nil {
		t.Fatal(err)
	}
	_, dpkgErr := os.Stat("/var/lib/dpkg")
	_, aptErr := os.Stat("/etc/apt")
	if got, want := isDebPackage("/usr/bin/sample app"), dpkgErr == nil && aptErr == nil; got != want {
		t.Errorf("owned program: got %v, want %v", got, want)
	}
	for _, path := range []string{"/usr/bin/untracked", "/usr/bin/\xff", "/opt/sample app"} {
		if isDebPackage(path) {
			t.Errorf("unexpected dpkg package for %q", path)
		}
	}
}

func TestMigratedAppWithoutBundleMarker(t *testing.T) {
	setBundleType(t, "")
	dir := t.TempDir()
	// The package manager must never run for an unmarked Tauri program.
	t.Setenv("PATH", dir)
	app := filepath.Join(dir, "app")
	if err := os.WriteFile(app, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"", "2.0.0", "2.9.0", "2.10.0", "2.14.1"} {
		u := &Update{extractPath: app, context: updaterContext{fromTauri: true, api: apiForVersion(version)}}
		for _, data := range [][]byte{[]byte("!<arch>\ndebian-binary and more"), append([]byte("\xED\xAB\xEE\xDB"), make([]byte, 100)...)} {
			if err := u.installInner(data); err != ErrInvalidUpdaterFormat {
				t.Errorf("%q: %v", version, err)
			}
		}
	}
	if got, err := os.ReadFile(app); err != nil || string(got) != "old" {
		t.Fatalf("application changed: %q, %v", got, err)
	}
}

// TestInstallPackage covers native Go applications with and without a bundle marker.
func TestInstallPackage(t *testing.T) {
	dir := t.TempDir()
	// pkexec notes its arguments and stands for the system.
	if err := os.WriteFile(filepath.Join(dir, "pkexec"), []byte("#!/bin/sh\necho \"$1 $2 ${3##*.}\" > "+dir+"/ran\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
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
