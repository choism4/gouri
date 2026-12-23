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
	if err := os.Symlink("/bin/pwd", filepath.Join(dir, "mobile-pwd")); err != nil {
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
