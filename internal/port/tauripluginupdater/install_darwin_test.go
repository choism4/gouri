// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build darwin && !ios

package tauripluginupdater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func archive(t *testing.T, headers ...*tar.Header) []byte {
	t.Helper()
	var out bytes.Buffer
	compressed := gzip.NewWriter(&out)
	w := tar.NewWriter(compressed)
	for _, h := range headers {
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(h.Linkname)) // the content, in a place of its own
		}
		content := h.Linkname
		if h.Typeflag == tar.TypeReg {
			h.Linkname = ""
		}
		h.ModTime = time.Unix(1700000000, 0)
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := w.Write([]byte(content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := errors.Join(w.Close(), compressed.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func newBundle(t *testing.T) []byte {
	return archive(t,
		&tar.Header{Name: "New.app/", Typeflag: tar.TypeDir, Mode: 0o700},
		&tar.Header{Name: "New.app/version", Typeflag: tar.TypeReg, Mode: 0o644, Linkname: "new"},
		&tar.Header{Name: "New.app/Contents/MacOS/app", Typeflag: tar.TypeReg, Mode: 0o4755, Linkname: "program"},
		&tar.Header{Name: "New.app/Contents/Current", Typeflag: tar.TypeSymlink, Linkname: "MacOS"},
	)
}

func TestInstall(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", filepath.Join(dir, "missing")) // so that the temp dirs are next to the app
	target := bundle(t, filepath.Join(dir, "Old.app"), "old")
	if err := os.WriteFile(filepath.Join(target, "removed"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	u := &Update{extractPath: target}
	if err := u.installInner(newBundle(t)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0o755 || versionOf(target) != "new" || exists(filepath.Join(target, "removed")) {
		t.Errorf("the app is %v, %v with version %s", info, err, versionOf(target))
	}
	program, err := os.Stat(filepath.Join(target, "Contents/Current/app"))
	if err != nil || program.Mode() != 0o755 || program.ModTime().Unix() != 1700000000 {
		t.Errorf("the program is %v, %v", program, err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("left behind: %v", files)
	}

	for name, data := range map[string][]byte{
		"no archive": []byte("test"),
		"cut":        newBundle(t)[:100],
		"a file":     archive(t, &tar.Header{Name: "app.AppImage", Typeflag: tar.TypeReg, Mode: 0o755, Linkname: "program"}),
		"a link":     archive(t, &tar.Header{Name: "New.app", Typeflag: tar.TypeSymlink, Linkname: "/"}),
		"outside":    archive(t, &tar.Header{Name: "New.app/../../x", Typeflag: tar.TypeReg, Mode: 0o644, Linkname: "x"}),
	} {
		if err := u.installInner(data); err == nil {
			t.Errorf("%s: installed", name)
		}
		if files, _ := os.ReadDir(dir); len(files) != 1 || versionOf(target) != "new" {
			t.Errorf("%s: left behind %v with version %s", name, files, versionOf(target))
		}
	}
	u.extractPath = filepath.Join(dir, "Gone.app")
	if err := u.installInner(newBundle(t)); err == nil || err.Error() != "No such file or directory (os error 2)" {
		t.Errorf("an app that is gone: %v", err)
	}
}

func TestInstallWithPrivileges(t *testing.T) {
	// The app cannot be renamed in a directory that is not writable, and the temp dirs are elsewhere.
	dir := t.TempDir()
	parent := filepath.Join(dir, "Applications")
	target := bundle(t, filepath.Join(parent, "Old.app"), "old")
	if err := os.Chmod(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })
	t.Setenv("TMPDIR", dir)
	asked := false
	u := &Update{extractPath: target}
	// The script would ask for a password: it is not run.
	u.context.runOnMainThread = func(func()) error { asked = true; return errors.New("cancelled") }
	if err := u.installInner(newBundle(t)); err == nil || err.Error() != "Failed to move the new app into place" || !asked || versionOf(target) != "old" {
		t.Errorf("%v, asked %v, version %s", err, asked, versionOf(target))
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("left behind: %v", files)
	}
}

func isAPFS(t *testing.T, path string) bool {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		t.Fatal(err)
	}
	return stat.Fstypename[0] == 'a' && stat.Fstypename[1] == 'p' && stat.Fstypename[2] == 'f' && stat.Fstypename[3] == 's'
}

func TestSwapBundle(t *testing.T) {
	dir := t.TempDir()
	if !isAPFS(t, dir) {
		t.Skip("the file system cannot swap")
	}
	target, staged := bundle(t, filepath.Join(dir, "App.app"), "old"), bundle(t, filepath.Join(dir, "staged"), "new")
	if err := swapBundle(target, staged); err != nil || versionOf(target) != "new" || versionOf(staged) != "old" {
		t.Errorf("%v: %s, %s", err, versionOf(target), versionOf(staged))
	}
	if err := swapBundle(target, filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a bundle that is missing: %v", err)
	}
}

// TestPrivilegedInstallCommand runs the command as the person who runs the test, with paths that a shell or
// AppleScript would read as something else.
func TestPrivilegedInstallCommand(t *testing.T) {
	for name, run := range map[string]func(command string) error{
		"sh": func(command string) error { return exec.Command("sh", "-c", command).Run() },
		"osascript": func(command string) error {
			return exec.Command("osascript", "-e", "do shell script "+applescriptString(command)).Run()
		},
		"OSAKit": func(command string) error { return executeAppleScript("do shell script " + applescriptString(command)) },
	} {
		dir := filepath.Join(t.TempDir(), "it's \"a\" \\ $(touch pwned) `dir`\n")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		target, staged, backup := bundle(t, filepath.Join(dir, `Bob's "App".app`), "old"), bundle(t, filepath.Join(dir, "staged"), "new"), filepath.Join(dir, "backup")
		if err := run(privilegedInstallCommand(target, staged, backup)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if versionOf(target) != "new" || exists(staged) || exists(backup) || exists(filepath.Join(dir, "pwned")) {
			t.Errorf("%s: version %s", name, versionOf(target))
		}
	}
	if err := executeAppleScript(`do shell script "exit 3"`); err == nil {
		t.Error("a script that fails has no error")
	}
	if err := executeAppleScript(`do shell`); err == nil {
		t.Error("a script that is wrong has no error")
	}
}
