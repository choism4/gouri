// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT

package helpers

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOpenRWCreatesParentsAndUnlocksOnClose(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "nested", "sub", "lock.android")

	lk, err := OpenRW(lockPath, "Android")
	if err != nil {
		t.Fatalf("OpenRW: %v", err)
	}
	if lk.Path() != lockPath {
		t.Fatalf("Path = %q, want %q", lk.Path(), lockPath)
	}
	if lk.Parent() != filepath.Dir(lockPath) {
		t.Fatalf("Parent = %q, want %q", lk.Parent(), filepath.Dir(lockPath))
	}
	if _, err := lk.Write([]byte("ok")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := lk.Seek(0, 0); err != nil {
		t.Fatalf("Seek: %v", err)
	}
	buf := make([]byte, 2)
	if n, err := lk.Read(buf); err != nil || n != 2 || string(buf) != "ok" {
		t.Fatalf("Read = (%d, %q, %v)", n, string(buf), err)
	}

	// While held, a non-blocking exclusive lock from another open fd fails with contention.
	other, err := os.OpenFile(lockPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	defer other.Close()
	if err := tryLockExclusive(other); !errorContended(err) {
		t.Fatalf("expected contention while lock held, got %v", err)
	}

	if err := lk.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// Idempotent second Close.
	if err := lk.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	// After Close, the lock must be immediately acquirable.
	if err := tryLockExclusive(other); err != nil {
		t.Fatalf("expected lock released after Close, got %v", err)
	}
	if err := unlockFile(other); err != nil {
		t.Fatalf("unlock other: %v", err)
	}
}

func TestOpenROFailsWhenMissingAndAllowsShared(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope", "lock")
	if _, err := OpenRO(missing, "test"); err == nil || !strings.Contains(err.Error(), "failed to open file") {
		t.Fatalf("expected failed to open file error, got %v", err)
	}
	if _, err := os.Stat(filepath.Dir(missing)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("OpenRO must not create parent dirs, stat err=%v", err)
	}

	existing := filepath.Join(dir, "shared.lock")
	if err := os.WriteFile(existing, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	l1, err := OpenRO(existing, "shared1")
	if err != nil {
		t.Fatalf("first OpenRO: %v", err)
	}
	defer l1.Close()
	l2, err := OpenRO(existing, "shared2")
	if err != nil {
		t.Fatalf("second OpenRO should not block: %v", err)
	}
	defer l2.Close()
}

func TestOpenRWContentionLogsAndWaitsUntilReleased(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "lock.android")
	first, err := OpenRW(lockPath, "Android")
	if err != nil {
		t.Fatalf("first OpenRW: %v", err)
	}

	var mu sync.Mutex
	var logs []string
	acquired := make(chan *FileLock, 1)
	errCh := make(chan error, 1)
	go func() {
		lk, err := OpenRWWithLog(lockPath, "Android", func(msg string) {
			mu.Lock()
			logs = append(logs, msg)
			mu.Unlock()
		})
		if err != nil {
			errCh <- err
			return
		}
		acquired <- lk
	}()

	// Give the second goroutine a moment to hit contention and log.
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := len(logs)
		mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for contention log")
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	gotLog := logs[0]
	mu.Unlock()
	if gotLog != "waiting for file lock on Android" {
		t.Fatalf("contention log = %q, want %q", gotLog, "waiting for file lock on Android")
	}

	// Release first lock (simulating return/error/cancel defer path).
	if err := first.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	select {
	case err := <-errCh:
		t.Fatalf("second OpenRW failed: %v", err)
	case lk := <-acquired:
		_ = lk.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for second OpenRW after release")
	}
}

func TestAcquireLockFallbacksAndErrors(t *testing.T) {
	// NFS mount skips lock calls completely.
	called := false
	err := acquireLock("Android", "/mnt/nfs/lock", func(string) bool { return true }, func() error {
		called = true
		return errors.New("must not run")
	}, func() error {
		called = true
		return errors.New("must not run")
	}, nil)
	if err != nil || called {
		t.Fatalf("NFS skip: err=%v called=%v", err, called)
	}

	// Unsupported filesystem errors return nil.
	for _, unsup := range testUnsupportedLockErrors() {
		err := acquireLock("Android", "/tmp/lock", nil, func() error { return unsup }, func() error {
			return errors.New("must not block")
		}, nil)
		if err != nil {
			t.Fatalf("unsupported %v returned error: %v", unsup, err)
		}
	}

	// Non-contended error returns failed to lock file.
	boom := errors.New("bad fd")
	err = acquireLock("Android", "/tmp/lock", nil, func() error { return boom }, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "failed to lock file /tmp/lock") || !errors.Is(err, boom) {
		t.Fatalf("unexpected non-contended error: %v", err)
	}

	// Contended followed by blocking failure logs and returns error.
	var got string
	blockErr := errors.New("interrupted")
	err = acquireLock("iOS", "/tmp/lock.ios", nil, func() error { return testContendedLockError() }, func() error { return blockErr }, func(m string) { got = m })
	if got != "waiting for file lock on iOS" {
		t.Fatalf("log = %q", got)
	}
	if err == nil || !strings.Contains(err.Error(), "failed to lock file /tmp/lock.ios") || !errors.Is(err, blockErr) {
		t.Fatalf("unexpected blocking error: %v", err)
	}
}

func TestOpenROContentionLogsAndWaitsUntilReleased(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "lock.shared")
	first, err := OpenRW(lockPath, "shared")
	if err != nil {
		t.Fatalf("OpenRW: %v", err)
	}

	var mu sync.Mutex
	var logs []string
	acquired := make(chan *FileLock, 1)
	errCh := make(chan error, 1)
	go func() {
		lk, err := OpenROWithLog(lockPath, "shared-read", func(msg string) {
			mu.Lock()
			logs = append(logs, msg)
			mu.Unlock()
		})
		if err != nil {
			errCh <- err
			return
		}
		acquired <- lk
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := len(logs)
		mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			_ = first.Close()
			t.Fatal("timed out waiting for shared lock contention log")
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	gotLog := logs[0]
	mu.Unlock()
	if gotLog != "waiting for file lock on shared-read" {
		_ = first.Close()
		t.Fatalf("contention log = %q, want %q", gotLog, "waiting for file lock on shared-read")
	}

	if err := first.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	select {
	case err := <-errCh:
		t.Fatalf("OpenROWithLog failed: %v", err)
	case lk := <-acquired:
		if err := lk.Close(); err != nil {
			t.Fatalf("shared Close: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for OpenROWithLog after release")
	}
}

func TestFileLockPathPanicsAfterClose(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "lock")
	lk, err := OpenRW(lockPath, "test")
	if err != nil {
		t.Fatal(err)
	}
	_ = lk.Close()
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic calling Path on closed FileLock")
		}
	}()
	_ = lk.Path()
}
