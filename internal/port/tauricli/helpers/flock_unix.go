//go:build unix

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-cli 2.12.6, src/helpers/flock.rs (mod sys, unix).

package helpers

import (
	"errors"
	"os"
	"syscall"
)

func lockShared(f *os.File) error {
	return flockOp(f, syscall.LOCK_SH)
}

func lockExclusive(f *os.File) error {
	return flockOp(f, syscall.LOCK_EX)
}

func tryLockShared(f *os.File) error {
	return flockOp(f, syscall.LOCK_SH|syscall.LOCK_NB)
}

func tryLockExclusive(f *os.File) error {
	return flockOp(f, syscall.LOCK_EX|syscall.LOCK_NB)
}

func unlockFile(f *os.File) error {
	return flockOp(f, syscall.LOCK_UN)
}

func errorContended(err error) bool {
	return errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN)
}

func errorUnsupported(err error) bool {
	return errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.ENOSYS)
}
