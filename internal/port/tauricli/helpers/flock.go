// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from tauri-cli 2.12.6, src/helpers/flock.rs.

package helpers

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
)

type lockState uint8

const (
	lockStateUnlocked lockState = iota
	lockStateShared
	lockStateExclusive
)

// FileLock mirrors crate::helpers::flock::FileLock.
// It holds an open file and an optional advisory OS lock. Call Close to release
// the lock and close the underlying file (safe to call multiple times).
type FileLock struct {
	mu    sync.Mutex
	f     *os.File
	path  string
	state lockState
}

// File returns the underlying *os.File handle, or nil after Close.
func (l *FileLock) File() *os.File {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f
}

// Path returns the path this lock points to.
// Panics if the lock is unlocked, matching upstream's assert_ne!.
func (l *FileLock) Path() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.state == lockStateUnlocked {
		panic("helpers.FileLock.Path called on unlocked lock")
	}
	return l.path
}

// Parent returns the parent directory containing the lock file.
// Panics if the lock is unlocked, matching upstream's assert_ne!.
func (l *FileLock) Parent() string {
	return filepath.Dir(l.Path())
}

// Read delegates to the locked file handle.
func (l *FileLock) Read(p []byte) (int, error) {
	f := l.File()
	if f == nil {
		return 0, os.ErrClosed
	}
	return f.Read(p)
}

// Seek delegates to the locked file handle.
func (l *FileLock) Seek(offset int64, whence int) (int64, error) {
	f := l.File()
	if f == nil {
		return 0, os.ErrClosed
	}
	return f.Seek(offset, whence)
}

// Write delegates to the locked file handle.
func (l *FileLock) Write(p []byte) (int, error) {
	f := l.File()
	if f == nil {
		return 0, os.ErrClosed
	}
	return f.Write(p)
}

// Close releases the advisory lock (if held) and closes the file.
// Calling Close more than once is a no-op returning nil.
func (l *FileLock) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	f := l.f
	state := l.state
	l.f = nil
	l.state = lockStateUnlocked
	l.mu.Unlock()
	if f == nil {
		return nil
	}
	var unlockErr error
	if state != lockStateUnlocked {
		unlockErr = unlockFile(f)
	}
	closeErr := f.Close()
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}

// OpenRW mirrors crate::helpers::flock::open_rw.
// Creates parent directories if missing, opens or creates path for read/write,
// and acquires an exclusive advisory lock. Contention messages are logged with
// the standard log package.
func OpenRW(path, msg string) (*FileLock, error) {
	return OpenRWWithLog(path, msg, nil)
}

// OpenRWWithLog is OpenRW with an optional contention log callback.
func OpenRWWithLog(path, msg string, logf func(string)) (*FileLock, error) {
	return openLock(path, os.O_RDWR|os.O_CREATE, 0o666, lockStateExclusive, msg, logf)
}

// OpenRO mirrors crate::helpers::flock::open_ro.
// Opens an existing file read-only and acquires a shared advisory lock.
func OpenRO(path, msg string) (*FileLock, error) {
	return OpenROWithLog(path, msg, nil)
}

// OpenROWithLog is OpenRO with an optional contention log callback.
func OpenROWithLog(path, msg string, logf func(string)) (*FileLock, error) {
	return openLock(path, os.O_RDONLY, 0, lockStateShared, msg, logf)
}

func openLock(path string, flag int, perm os.FileMode, state lockState, msg string, logf func(string)) (*FileLock, error) {
	f, err := os.OpenFile(path, flag, perm)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && state == lockStateExclusive {
			parent := filepath.Dir(path)
			if mkErr := os.MkdirAll(parent, 0o755); mkErr != nil {
				return nil, fmt.Errorf("failed to create directory %s: %w", parent, mkErr)
			}
			f, err = os.OpenFile(path, flag, perm)
			if err != nil {
				return nil, fmt.Errorf("failed to open file %s: %w", path, err)
			}
		} else {
			return nil, fmt.Errorf("failed to open file %s: %w", path, err)
		}
	}

	var acqErr error
	switch state {
	case lockStateExclusive:
		acqErr = acquireLock(
			msg,
			path,
			isOnNFSMount,
			func() error { return tryLockExclusive(f) },
			func() error { return lockExclusive(f) },
			logf,
		)
	case lockStateShared:
		acqErr = acquireLock(
			msg,
			path,
			isOnNFSMount,
			func() error { return tryLockShared(f) },
			func() error { return lockShared(f) },
			logf,
		)
	}
	if acqErr != nil {
		_ = f.Close()
		return nil, acqErr
	}
	return &FileLock{
		f:     f,
		path:  path,
		state: state,
	}, nil
}

// acquireLock mirrors crate::helpers::flock::acquire.
func acquireLock(
	msg, path string,
	onNFS func(string) bool,
	tryFn func() error,
	blockFn func() error,
	logf func(string),
) error {
	if onNFS != nil && onNFS(path) {
		return nil
	}
	err := tryFn()
	if err == nil {
		return nil
	}
	if errorUnsupported(err) {
		return nil
	}
	if !errorContended(err) {
		return fmt.Errorf("failed to lock file %s: %w", path, err)
	}
	notice := fmt.Sprintf("waiting for file lock on %s", msg)
	if logf != nil {
		logf(notice)
	} else {
		log.Print(notice)
	}
	if err := blockFn(); err != nil {
		return fmt.Errorf("failed to lock file %s: %w", path, err)
	}
	return nil
}

// Ensure FileLock satisfies io.ReadWriteSeeker and io.Closer.
var (
	_ io.Reader = (*FileLock)(nil)
	_ io.Writer = (*FileLock)(nil)
	_ io.Seeker = (*FileLock)(nil)
	_ io.Closer = (*FileLock)(nil)
)
