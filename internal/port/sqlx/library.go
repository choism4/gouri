// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build (darwin && !ios) || (linux && !android) || windows

// Package sqlx translates the part of sqlx 0.8.6 that tauri-plugin-sql needs: a pool of connections to SQLite, and
// migrations. SQLite itself is the library that each system has, not a copy in the program.
package sqlx

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// api has the functions of SQLite that are used, by address. purego.SyscallN is called with them directly, since it keeps
// the memory in place whose address stands in its arguments. The functions with a double go through purego.RegisterFunc.
type api struct {
	open, close, extendedResultCodes, busyTimeout, exec, fileControl               uintptr
	extendedErrcode, errmsg                                                        uintptr
	prepare, prepareV2, step, reset, finalize, clearBindings                       uintptr
	changes, lastInsertRowid                                                       uintptr
	bindParameterCount, bindParameterName, bindNull, bindInt64, bindText, bindBlob uintptr
	columnCount, columnName, columnType, columnInt64, columnBytes, columnBlob      uintptr
	unlockNotify                                                                   uintptr // 0 if there is none

	bindDouble   func(statement uintptr, index int32, value float64) int32
	columnDouble func(statement uintptr, index int32) float64
}

func loadAPI(path string) (*api, error) {
	library, err := openLibrary(path)
	if err != nil {
		return nil, fmt.Errorf("SQLite cannot be loaded: %w", err)
	}
	a := new(api)
	var bindDouble, columnDouble uintptr
	for name, place := range map[string]*uintptr{
		"open_v2": &a.open, "close": &a.close, "extended_result_codes": &a.extendedResultCodes, "busy_timeout": &a.busyTimeout,
		"exec": &a.exec, "file_control": &a.fileControl, "extended_errcode": &a.extendedErrcode, "errmsg": &a.errmsg, "prepare_v2": &a.prepareV2, "step": &a.step,
		"reset": &a.reset, "finalize": &a.finalize, "clear_bindings": &a.clearBindings, "changes": &a.changes,
		"last_insert_rowid": &a.lastInsertRowid, "bind_parameter_count": &a.bindParameterCount,
		"bind_parameter_name": &a.bindParameterName, "bind_null": &a.bindNull, "bind_int64": &a.bindInt64,
		"bind_text64": &a.bindText, "bind_blob64": &a.bindBlob, "column_count": &a.columnCount, "column_name": &a.columnName,
		"column_type": &a.columnType, "column_int64": &a.columnInt64, "column_bytes": &a.columnBytes, "column_blob": &a.columnBlob,
		"bind_double": &bindDouble, "column_double": &columnDouble,
	} {
		if *place, err = symbol(library, "sqlite3_"+name); err != nil {
			return nil, fmt.Errorf("SQLite cannot be loaded: %w", err)
		}
	}
	// sqlite3_prepare_v3 came with 3.20. Many systems are built without the other one.
	a.prepare, _ = symbol(library, "sqlite3_prepare_v3")
	a.unlockNotify, _ = symbol(library, "sqlite3_unlock_notify")
	purego.RegisterFunc(&a.bindDouble, bindDouble)
	purego.RegisterFunc(&a.columnDouble, columnDouble)
	return a, nil
}

var libraries struct {
	sync.Mutex
	loaded map[string]*api
}

// libraryAt loads SQLite once. An empty path is that of the system.
func libraryAt(path string) (*api, error) {
	libraries.Lock()
	defer libraries.Unlock()
	if a := libraries.loaded[path]; a != nil {
		return a, nil
	}
	a, err := loadAPI(path)
	if err != nil {
		return nil, err
	}
	if libraries.loaded == nil {
		libraries.loaded = map[string]*api{}
	}
	libraries.loaded[path] = a
	return a, nil
}

// The results of SQLite that mean something here.
const (
	resultOK                = 0
	resultMisuse            = 21
	resultRow               = 100
	resultDone              = 101
	resultLockedSharedCache = 6 | 1<<8
)

// The types of values.
const (
	typeInteger = 1
	typeFloat   = 2
	typeText    = 3
	typeBlob    = 4
	typeNull    = 5
)

const (
	encodingUTF8    = 1
	preparePersists = 1
	transient       = ^uintptr(0) // SQLite copies the value
)

var errMisuse = errors.New("SQLite was misused")

func status(r uintptr) int { return int(int32(r)) } //nolint:gosec // an int of C

// at makes a pointer of an address outside of the memory of Go.
func at(address uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&address)) }

// text copies a string of C.
func text(address uintptr) string {
	if address == 0 {
		return ""
	}
	p := at(address)
	n := 0
	for *(*byte)(unsafe.Add(p, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(p), n))
}

var nothing byte

// start is the address of the first byte, and never nil: SQLite takes nil for NULL.
func start(v string) *byte {
	if v == "" {
		return &nothing
	}
	return unsafe.StringData(v)
}
