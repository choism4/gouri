// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Go-only headless process tests.

//go:build unix

package util

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestChildPathAndDir(t *testing.T) {
	dir := t.TempDir()
	// Use a shell script instead of symlinking /bin/pwd so multi-call coreutils
	// binaries (e.g. uutils on Linux runners) do not reject the renamed argv[0].
	if err := os.WriteFile(filepath.Join(dir, "mobile-pwd"), []byte("#!/bin/sh\npwd -P\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	c := Cmd(FullEnv(map[string]string{"PATH": dir}), "mobile-pwd")
	c.Dir = dir
	got, err := (Host{}).Read(c)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(dir)
	if err != nil || got != want {
		t.Fatalf("pwd=%q want %q: %v", got, want, err)
	}
}

func TestDetachedSession(t *testing.T) {
	// A Unix session leader's process group is its own pid.
	dir := t.TempDir()
	c := Cmd(AddEnv(nil), "/bin/sh", "-c", `test "$$" -eq "$(ps -o pgid= -p $$)" && touch detached`)
	c.Dir, c.Detach = dir, true
	if _, err := (Host{}).Run(c); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(dir, "detached")); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("detached process did not report its own process group")
}

func TestLinkedExecutable(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.MkdirAll("actual/sub", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("actual/sub", "alias"); err != nil {
		t.Fatal(err)
	}
	for path, value := range map[string]string{"actual/exe": "correct", "exe": "wrong"} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho "+value+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ program, path, dir string }{
		{"alias/../exe", "", "actual"}, {"alias/../exe", "", ""}, {"exe", "alias/..", "."}, {"exe", dir + "/alias/..", "actual"}, {"exe", ".", "alias/.."},
	} {
		c := Cmd(FullEnv(map[string]string{"PATH": tc.path}), tc.program)
		c.Dir = tc.dir
		if got, err := (Host{}).Read(c); err != nil || got != "correct" {
			t.Error("linked lookup", tc.program, tc.dir)
		}
	}
}
