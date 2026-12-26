// Copyright (c) 2020 LaunchBadge, LLC
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from sqlx-sqlite 0.8.6, src/connection/establish.rs, src/connection/handle.rs, src/statement/handle.rs and
// src/statement/unlock_notify.rs.

//go:build (darwin && !ios) || (linux && !android) || windows

package sqlx

import (
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// handle is ConnectionHandle. One goroutine at a time may use it and its statements.
type handle struct {
	*api
	db uintptr
}

const (
	busyTimeout           = 5 * time.Second
	fileControlPersistWAL = 10
)

func openHandle(a *api, filename string, flags int) (*handle, error) {
	h := &handle{api: a}
	r, _, _ := purego.SyscallN(a.open, uintptr(unsafe.Pointer(start(filename+"\x00"))), uintptr(unsafe.Pointer(&h.db)), uintptr(flags), 0)
	if h.db == 0 {
		return nil, ioError("SQLite is unable to allocate memory to hold the sqlite3 object")
	}
	if status(r) != resultOK {
		err := databaseError(h.err())
		h.close()
		return nil, err
	}
	purego.SyscallN(a.extendedResultCodes, h.db, 1)
	if r, _, _ := purego.SyscallN(a.busyTimeout, h.db, uintptr(busyTimeout.Milliseconds())); status(r) != resultOK {
		err := databaseError(h.err())
		h.close()
		return nil, err
	}
	// The SQLite of macOS leaves the files -wal and -shm when the last connection is closed, if it is not told otherwise.
	persists := new(int32)
	purego.SyscallN(h.fileControl, h.db, 0, fileControlPersistWAL, uintptr(unsafe.Pointer(persists)))
	return h, nil
}

// close needs all statements to be finalized.
func (h *handle) close() { purego.SyscallN(h.api.close, h.db) }

func (h *handle) err() *SQLiteError {
	code, _, _ := purego.SyscallN(h.extendedErrcode, h.db)
	message, _, _ := purego.SyscallN(h.errmsg, h.db)
	return &SQLiteError{Code: status(code), Message: lossy(text(message))}
}

func (h *handle) lastInsertID() int64 {
	r, _, _ := purego.SyscallN(h.lastInsertRowid, h.db)
	return int64(r) //nolint:gosec // an int64 of C
}

func (h *handle) changed() uint64 {
	r, _, _ := purego.SyscallN(h.changes, h.db)
	return uint64(max(status(r), 0)) //nolint:gosec // not negative
}

// execute is for BEGIN and its like.
func (h *handle) execute(query string) error {
	var since time.Time
	for {
		r, _, _ := purego.SyscallN(h.exec, h.db, uintptr(unsafe.Pointer(start(query+"\x00"))), 0, 0, 0)
		switch status(r) {
		case resultOK:
			return nil
		case resultLockedSharedCache:
			if err := h.waitForUnlock(&since); err != nil {
				return databaseError(err)
			}
		default:
			return databaseError(h.err())
		}
	}
}

// prepareStatement makes a statement of the beginning of query and returns the rest of it. The statement is 0 if there
// was only a comment or nothing.
func (h *handle) prepareStatement(query string, persistent bool) (statement uintptr, rest string, err error) {
	var tail uintptr
	var r uintptr
	p := start(query)
	if h.prepare != 0 {
		flags := uintptr(0)
		if persistent {
			flags = preparePersists
		}
		r, _, _ = purego.SyscallN(h.prepare, h.db, uintptr(unsafe.Pointer(p)), uintptr(len(query)), flags, uintptr(unsafe.Pointer(&statement)), uintptr(unsafe.Pointer(&tail)))
	} else {
		r, _, _ = purego.SyscallN(h.prepareV2, h.db, uintptr(unsafe.Pointer(p)), uintptr(len(query)), uintptr(unsafe.Pointer(&statement)), uintptr(unsafe.Pointer(&tail)))
	}
	if status(r) != resultOK {
		return 0, query, databaseError(h.err())
	}
	used := distance(uintptr(unsafe.Pointer(p)), tail)
	if used == 0 {
		// SQLite stops at a NUL, where sqlx would ask it again without end.
		return statement, "", nil
	}
	return statement, query[used:], nil
}

// distance is how far the second address is behind the first.
//
//go:uintptrescapes
func distance(from, to uintptr) int { return int(to - from) } //nolint:gosec // both are in one string

// stepStatement returns true for a row and false at the end.
func (h *handle) stepStatement(statement uintptr) (bool, error) {
	var since time.Time
	for {
		r, _, _ := purego.SyscallN(h.step, statement)
		switch status(r) {
		case resultRow:
			return true, nil
		case resultDone:
			return false, nil
		case resultMisuse:
			return false, errMisuse
		case resultLockedSharedCache:
			if err := h.waitForUnlock(&since); err != nil {
				return false, databaseError(err)
			}
			purego.SyscallN(h.reset, statement)
		default:
			return false, databaseError(h.err())
		}
	}
}

// The connections that wait for another one, which has locked the cache that they share.
var waiting struct {
	sync.Mutex
	next uintptr
	fire map[uintptr]chan struct{}
}

var unlocked = sync.OnceValue(func() uintptr {
	return purego.NewCallback(func(ids *uintptr, n uintptr) uintptr {
		waiting.Lock()
		defer waiting.Unlock()
		for _, id := range unsafe.Slice(ids, status(n)) {
			if c := waiting.fire[id]; c != nil {
				close(c)
				delete(waiting.fire, id)
			}
		}
		return 0
	})
})

// waitForUnlock is unlock_notify::wait. The SQLite of macOS and of Windows was built without sqlite3_unlock_notify: there
// it only waits a moment, and gives up after the time that a locked file gets.
func (h *handle) waitForUnlock(since *time.Time) *SQLiteError {
	if h.unlockNotify == 0 {
		if since.IsZero() {
			*since = time.Now()
		}
		if time.Since(*since) > busyTimeout {
			return h.err()
		}
		time.Sleep(time.Millisecond)
		return nil
	}
	c := make(chan struct{})
	waiting.Lock()
	waiting.next++
	id := waiting.next
	if waiting.fire == nil {
		waiting.fire = map[uintptr]chan struct{}{}
	}
	waiting.fire[id] = c
	waiting.Unlock()
	if r, _, _ := purego.SyscallN(h.unlockNotify, h.db, unlocked(), id); status(r) != resultOK {
		waiting.Lock()
		delete(waiting.fire, id)
		waiting.Unlock()
		return h.err()
	}
	<-c
	return nil
}
