// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/error.rs.
//
// Reuses muda.OsError so the Windows error-kind table is not duplicated.

package trayicon

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/choism4/gouri/internal/port/muda"
)

// OsError mirrors std::io::Error for OS failures (reusing muda.OsError).
type OsError = muda.OsError

// Sentinel errors matching Error variants in src/error.rs.
var (
	// ErrNotMainThread is Error::NotMainThread.
	ErrNotMainThread = errors.New("not on the main thread")
	// ErrClosed is returned when a closed TrayIcon handle is used (no upstream counterpart;
	// Rust prevents use-after-drop at compile time).
	ErrClosed = errors.New("this tray icon was closed")
	// ErrBusy is returned when a platform borrow conflicts with an active borrow
	// (matching RefCell borrow/borrow_mut conflicts where upstream panics).
	ErrBusy = errors.New("tray icon platform object is already borrowed")
)

// PngEncodingError mirrors Error::PngEncodingError (Linux/BSD and macOS).
type PngEncodingError struct {
	Err error
}

func (e PngEncodingError) Error() string {
	if e.Err == nil {
		return "png encoding error"
	}
	return e.Err.Error()
}

func (e PngEncodingError) Unwrap() error { return e.Err }

// KsniError mirrors Error::Ksni (Linux/BSD ksni feature).
type KsniError struct {
	Err error
}

func (e KsniError) Error() string {
	if e.Err == nil {
		return "ksni error"
	}
	return e.Err.Error()
}

func (e KsniError) Unwrap() error { return e.Err }

// osErrorDebug formats OsError matching Rust std::io::Error's Debug ({:?}) output.
func osErrorDebug(e OsError) string {
	return fmt.Sprintf("Os { code: %d, kind: %s, message: %s }", e.Code, e.Kind, rustDebugString(e.Message))
}

func rustDebugString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case 0:
			b.WriteString(`\0`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		default:
			if r >= 0x20 && r <= 0x7e {
				b.WriteRune(r)
			} else if unicode.IsPrint(r) && !unicode.In(r, unicode.Mn, unicode.Me) {
				b.WriteRune(r)
			} else {
				b.WriteString(`\u{`)
				b.WriteString(strconv.FormatInt(int64(r), 16))
				b.WriteByte('}')
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
