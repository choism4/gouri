// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/mod.rs: the operating system
// error. The device ID comes with the view (slice M5).

package macos

import (
	"errors"
	"fmt"

	"github.com/choism4/gouri/internal/port/tao"
)

// OsError is OsError::CGError.
type OsError struct{ CGError int32 }

func (e OsError) Error() string { return fmt.Sprintf("CGError %d", e.CGError) }

// cgResult turns a CGError into the error of a window method, nil for success.
func cgResult(code int32) tao.ExternalError {
	if code == kCGErrorSuccess {
		return nil
	}
	return tao.ExternalErrorOs{Err: tao.NewOsErrorFromCaller(OsError{CGError: code})}
}

// Not in upstream: what a method returns where upstream panics or cannot be called.
var (
	// ErrThreadGone is returned when an operation never ran because the main thread does
	// not run its loop anymore.
	ErrThreadGone = errors.New("the main thread does not run its loop anymore")
	// ErrWindowClosed is returned by a method of a window that is closed, and when a window
	// was closed while it was being created or changed.
	ErrWindowClosed = errors.New("the window is closed")
	// ErrMonitorGone is returned for a monitor that is not connected anymore.
	ErrMonitorGone = errors.New("the monitor is gone")
	// ErrVideoModeClosed is returned for a video mode its owner has closed.
	ErrVideoModeClosed = errors.New("the video mode is closed")

	errNotMainThread = errors.New("windows can only be created on the main thread on macOS")
	errNoScreen      = errors.New("there is no screen")
)
