// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
package tauriutils

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResourceDirStartup(t *testing.T) {
	pkg := PackageInfo{Name: "sample"}
	errLookup := errors.New("no executable")
	bad := func() (string, error) { return "", errLookup }
	if got, err := resourceDir("android", func() (string, error) { panic("called current_exe") }, pkg, Env{}); got != "asset://localhost/" || err != nil {
		t.Fatal(got, err)
	}
	if _, err := resourceDir("linux", bad, pkg, Env{}); err != errLookup {
		t.Fatal(err)
	}
	if _, err := newStartingBinary("linux", bad).cloned(); err == nil || err.Error() != errLookup.Error() {
		t.Fatal(err)
	}
	exe, err := CurrentExe()
	got, e := ResourceDir(pkg, Env{})
	if err != nil {
		if e == nil || e.Error() != err.Error() {
			t.Fatal(err, e)
		}
		return
	}
	want, werr := ResourceDirFrom(exe, pkg, Env{})
	if got != want || (e == nil) != (werr == nil) {
		t.Fatal(runtime.GOOS, got, e, want, werr)
	}
}

func TestStartingBinarySnapshot(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "bin")
	lookup := func() (string, error) { return exe, nil }
	missing := newStartingBinary("linux", lookup)
	if err := os.WriteFile(exe, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := missing.cloned()
	if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	err.(*os.PathError).Path = "changed"
	if _, again := missing.cloned(); again == nil || again.Error() == err.Error() {
		t.Fatal(again)
	}
	before := newStartingBinary("linux", lookup)
	want, err := canonicalStartup(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	if got, err := before.cloned(); err != nil || got != want {
		t.Fatal(got, err)
	}
}

func TestMacStartupLink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip(err)
	}
	lookup := func() (string, error) { return filepath.Join(link, "child"), nil }
	if err := os.WriteFile(filepath.Join(dir, "child"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := newStartingBinary("darwin", lookup).cloned(); err == nil || !errors.Is(err, os.ErrInvalid) || err.Error() != "StartingBinary found current_exe() that contains a symlink on a non-allowed platform: "+link {
		t.Fatal(err)
	}
	want, err := canonicalStartup(filepath.Join(dir, "child"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := newStartingBinary("linux", lookup).cloned(); err != nil || got != want {
		t.Fatal(got, err, want)
	}
}

// src/platform.rs tests::resolve_resource_dir uses a cfg(test) profile list.
func TestResolveResourceDir(t *testing.T) {
	pkg := PackageInfo{Name: "sample"}
	root := filepath.Join(t.TempDir(), "target")
	profile := func(dir string) bool {
		switch filepath.Base(dir) {
		case "debug", "release", "custom-profile":
			return true
		}
		return false
	}
	for _, osName := range []string{"linux", "darwin", "windows"} {
		for _, dir := range []string{filepath.Join("aarch64-apple-darwin", "debug"), "custom-profile", "release", "unknown-profile"} {
			exe := filepath.Join(root, dir, "app")
			got, err := resourceDirFromOS(osName, exe, pkg, Env{}, profile)
			want := filepath.Dir(exe)
			if dir == "unknown-profile" {
				switch osName {
				case "linux":
					want = "/usr/lib/sample"
				case "darwin":
					if err == nil {
						t.Fatal("missing Resources")
					}
					continue
				}
			}
			if err != nil || got != want {
				t.Fatal(osName, dir, got, err)
			}
		}
	}
}

func TestMacStartupLinkBeforeParent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix path traversal")
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "real", "inner"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "real", "program"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink("real/inner", link); err != nil {
		t.Fatal(err)
	}
	path := link + "/../program"
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if got := symlinkAncestor("darwin", path); got != link {
		t.Fatalf("got %q, want %q", got, link)
	}
}
