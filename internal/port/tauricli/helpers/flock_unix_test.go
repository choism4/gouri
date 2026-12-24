//go:build unix

// SPDX-License-Identifier: Apache-2.0 OR MIT

package helpers

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestFileLockCloseUnlocksExplicitlyWithDupFD(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "dup.lock")
	lk, err := OpenRW(lockPath, "dup")
	if err != nil {
		t.Fatalf("OpenRW: %v", err)
	}
	dupFD, err := syscall.Dup(int(lk.File().Fd()))
	if err != nil {
		_ = lk.Close()
		t.Fatalf("Dup: %v", err)
	}
	dupFile := os.NewFile(uintptr(dupFD), lockPath)
	defer dupFile.Close()

	other, err := os.OpenFile(lockPath, os.O_RDWR, 0)
	if err != nil {
		_ = lk.Close()
		t.Fatalf("open other: %v", err)
	}
	defer other.Close()

	// Closing lk with dupFile still open only releases the flock if Close()
	// calls unlockFile(f) explicitly rather than relying on fd close (mutation M01).
	if err := lk.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := tryLockExclusive(other); err != nil {
		t.Fatalf("expected explicit unlock on Close even with dup fd open, got %v", err)
	}
	_ = unlockFile(other)
}

func testUnsupportedLockErrors() []error {
	return []error{syscall.ENOTSUP, syscall.EOPNOTSUPP, syscall.ENOSYS}
}

func testContendedLockError() error {
	return syscall.EWOULDBLOCK
}
