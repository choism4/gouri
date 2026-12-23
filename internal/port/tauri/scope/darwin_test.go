// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build darwin

package scope

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestDarwinFIFOAndUnreadableFileCase(t *testing.T) {
	tmp := t.TempDir()
	realTmp, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		t.Fatal(err)
	}
	// 1. Named pipe without writer must not block AllowFile or IsAllowed.
	fifo := filepath.Join(realTmp, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() {
		s := newEmptyForOS(false)
		if err := s.AllowFile(fifo); err != nil {
			t.Error(err)
			done <- false
			return
		}
		done <- s.IsAllowed(fifo)
	}()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("FIFO AllowFile/IsAllowed returned false")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("FIFO AllowFile/IsAllowed blocked")
	}

	// 2. Unreadable ordinary file (chmod 0000) must preserve canonical on-disk casing.
	secret := filepath.Join(realTmp, "café.txt")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(secret, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(secret, 0o600)
	s := newEmptyForOS(false)
	if err := s.AllowFile(secret); err != nil {
		t.Fatal(err)
	}
	if !s.IsAllowed(filepath.Join(realTmp, "CAFÉ.TXT")) {
		t.Fatal("unreadable file on APFS lost canonical casing")
	}
}
