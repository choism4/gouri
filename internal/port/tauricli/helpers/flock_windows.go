//go:build windows

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-cli 2.12.6, src/helpers/flock.rs (mod sys, windows).
// Uses kernel32 LockFileEx/UnlockFile directly with zero Cgo.

package helpers

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

const (
	lockfileFailImmediately = 0x00000001
	lockfileExclusiveLock   = 0x00000002
	errorInvalidFunction    = syscall.Errno(1)
	errorLockViolation      = syscall.Errno(33)
	lockAllBytes            = 0xFFFFFFFF
)

var (
	modKernel32    = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx = modKernel32.NewProc("LockFileEx")
	procUnlockFile = modKernel32.NewProc("UnlockFile")
)

func lockShared(f *os.File) error {
	return lockFileWindows(f, 0)
}

func lockExclusive(f *os.File) error {
	return lockFileWindows(f, lockfileExclusiveLock)
}

func tryLockShared(f *os.File) error {
	return lockFileWindows(f, lockfileFailImmediately)
}

func tryLockExclusive(f *os.File) error {
	return lockFileWindows(f, lockfileExclusiveLock|lockfileFailImmediately)
}

func errorContended(err error) bool {
	return errors.Is(err, errorLockViolation)
}

func errorUnsupported(err error) bool {
	return errors.Is(err, errorInvalidFunction)
}

func unlockFile(f *os.File) error {
	r1, _, callErr := procUnlockFile.Call(
		f.Fd(),
		0,
		0,
		lockAllBytes,
		lockAllBytes,
	)
	if r1 == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return callErr
		}
		return syscall.EINVAL
	}
	return nil
}

func lockFileWindows(f *os.File, flags uint32) error {
	var overlapped syscall.Overlapped
	r1, _, callErr := procLockFileEx.Call(
		f.Fd(),
		uintptr(flags),
		0,
		lockAllBytes,
		lockAllBytes,
		uintptr(unsafe.Pointer(&overlapped)),
	)
	if r1 == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return callErr
		}
		return syscall.EINVAL
	}
	return nil
}
