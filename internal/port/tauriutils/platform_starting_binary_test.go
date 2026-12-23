// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriutils

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestStartingBinary(t *testing.T) {
	dir := t.TempDir()
	realDir := filepath.Join(dir, "real")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realExe := filepath.Join(realDir, "app")
	if err := os.WriteFile(realExe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantReal, err := filepath.EvalSymlinks(realExe)
	if err != nil {
		t.Fatal(err)
	}

	// Success path without symlinks (all platforms).
	sb := newStartingBinary("linux", false, func() (string, error) { return realExe, nil })
	got, err := sb.Cloned()
	if err != nil || got != wantReal {
		t.Fatalf("Cloned() = (%q, %v), want (%q, nil)", got, err, wantReal)
	}

	// Error path returns a fresh error copy matching the original message.
	origErr := errors.New("exe lookup failed")
	sbErr := newStartingBinary("linux", false, func() (string, error) { return "", origErr })
	_, err1 := sbErr.Cloned()
	_, err2 := sbErr.Cloned()
	if err1 == nil || err2 == nil || err1.Error() != origErr.Error() || err2.Error() != origErr.Error() || err1 == origErr {
		t.Fatalf("expected cloned errors matching %q, got (%v, %v)", origErr, err1, err2)
	}

	// Symlink checks (POSIX only).
	if runtime.GOOS != "windows" {
		linkExe := filepath.Join(dir, "app-link")
		if err := os.Symlink(realExe, linkExe); err != nil {
			t.Fatal(err)
		}
		linkDir := filepath.Join(dir, "dir-link")
		if err := os.Symlink(realDir, linkDir); err != nil {
			t.Fatal(err)
		}
		// macOS disallows symlink exe and symlink ancestor when allowSymlinkMacOS=false.
		for _, p := range []string{linkExe, filepath.Join(linkDir, "app")} {
			s := newStartingBinary("darwin", false, func() (string, error) { return p, nil })
			if _, err := s.Cloned(); err == nil || !strings.Contains(err.Error(), "contains a symlink") {
				t.Errorf("darwin symlink check for %q: got err=%v, want symlink error", p, err)
			}
		}
		// macOS allows symlinks when allowSymlinkMacOS=true; Linux always allows symlinks.
		for _, tc := range []struct {
			goos  string
			allow bool
		}{
			{"darwin", true},
			{"linux", false},
		} {
			s := newStartingBinary(tc.goos, tc.allow, func() (string, error) { return linkExe, nil })
			got, err := s.Cloned()
			if err != nil || got != wantReal {
				t.Errorf("%s (allow=%v): got (%q, %v), want (%q, nil)", tc.goos, tc.allow, got, err, wantReal)
			}
		}
	}

	// CurrentExe and ResourceDir execute without panicking on the test binary.
	exe, err := CurrentExe()
	if err != nil || exe == "" {
		t.Fatalf("CurrentExe() = (%q, %v)", exe, err)
	}
	pkg := PackageInfo{Name: "test-app", Version: "1.0.0", CrateName: "test-app"}
	_, _ = ResourceDir(pkg, Env{})
}

func TestResolveResourceDir(t *testing.T) {
	pkg := PackageInfo{Name: "MyApp", Version: "1.0.0", CrateName: "my-app"}
	cargoDirs := map[string]bool{
		"debug":          true,
		"release":        true,
		"custom-profile": true,
	}
	isCargoTest := func(dir string) bool {
		return cargoDirs[filepath.Base(dir)]
	}

	// Cargo output layouts resolve to executable directory.
	for _, rel := range []string{
		filepath.Join("target", "x86_64-unknown-linux-gnu", "debug"),
		filepath.Join("target", "custom-profile"),
		filepath.Join("target", "release"),
	} {
		exeDir := filepath.Join(t.TempDir(), rel)
		exe := filepath.Join(exeDir, "app")
		got, err := resourceDirFromOS("linux", exe, pkg, Env{}, isCargoTest)
		if err != nil || got != exeDir {
			t.Errorf("resourceDirFromOS(%q) = (%q, %v), want %q", rel, got, err, exeDir)
		}
	}

	// Unknown profile falls back to Linux bundle/system directory instead of exeDir.
	unknownDir := filepath.Join(t.TempDir(), "target", "unknown-profile")
	unknownExe := filepath.Join(unknownDir, "app")
	got, err := resourceDirFromOS("linux", unknownExe, pkg, Env{}, isCargoTest)
	want := "/usr/lib/" + pkg.Name
	if err != nil || got != want {
		t.Errorf("unknown profile: got (%q, %v), want %q", got, err, want)
	}
	// APPDIR fallback when set.
	got, err = resourceDirFromOS("linux", unknownExe, pkg, Env{AppDir: "/opt/appimage"}, isCargoTest)
	wantApp := "/opt/appimage/usr/lib/" + pkg.Name
	if err != nil || got != wantApp {
		t.Errorf("APPDIR fallback: got (%q, %v), want %q", got, err, wantApp)
	}
}
