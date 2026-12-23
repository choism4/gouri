// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/error.rs.
//
// Go additions: ExternalErrorNotSupported, ExternalErrorOs and OsError
// implement Unwrap() error for compatibility with errors.Is / errors.As.
// Upstream implements Error::source() with its default None return.

package tao

import (
	"fmt"
	"runtime"
)

// ExternalError is an error whose cause is outside Tao's control.
// It is a closed set of ExternalErrorNotSupported and ExternalErrorOs.
type ExternalError interface {
	error
	isExternalError()
}

// ExternalErrorNotSupported is ExternalError::NotSupported(NotSupportedError).
type ExternalErrorNotSupported struct {
	Err NotSupportedError
}

func (ExternalErrorNotSupported) isExternalError() {}

func (e ExternalErrorNotSupported) Error() string { return e.Err.Error() }

func (e ExternalErrorNotSupported) Unwrap() error { return e.Err }

// ExternalErrorOs is ExternalError::Os(OsError).
type ExternalErrorOs struct {
	Err OsError
}

func (ExternalErrorOs) isExternalError() {}

func (e ExternalErrorOs) Error() string { return e.Err.Error() }

func (e ExternalErrorOs) Unwrap() error { return e.Err }

// NotSupportedError is the error type for when the requested operation is not
// supported by the backend.
type NotSupportedError struct {
	_marker struct{}
}

// OsError is the error type for when the OS cannot perform the requested
// operation.
type OsError struct {
	line uint32
	file string
	err  error
}

// NewNotSupportedError constructs a NotSupportedError.
func NewNotSupportedError() NotSupportedError {
	return NotSupportedError{}
}

// NewOsError constructs an OsError with the caller's source location and
// platform error.
func NewOsError(line uint32, file string, err error) OsError {
	return OsError{line: line, file: file, err: err}
}

// NewOsErrorFromCaller is the os_error! macro, capturing the calling file and
// line number.
func NewOsErrorFromCaller(err error) OsError {
	_, file, line, _ := runtime.Caller(1)
	return NewOsError(uint32(line), file, err)
}

func (e OsError) Error() string {
	return fmt.Sprintf("os error at %s:%d: %s", e.file, e.line, e.err)
}

func (e OsError) Unwrap() error { return e.err }

// DebugString matches NotSupportedError's fmt::Debug output.
func (NotSupportedError) DebugString() string {
	return "NotSupportedError"
}

func (NotSupportedError) Error() string {
	return "the requested operation is not supported by Tao"
}
