// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/error.rs.

package notifyrust

import "fmt"

// ErrorKind mirrors notify_rust::error::ErrorKind.
type ErrorKind int

const (
	ErrorKindMsg ErrorKind = iota
	ErrorKindMacNotificationSys
	ErrorKindParse
	ErrorKindSpecVersion
	ErrorKindConversion
	ErrorKindImplementationMissing
)

// Error mirrors notify_rust::error::Error.
type Error struct {
	Kind  ErrorKind
	Msg   string
	Cause error
}

func (e Error) Error() string {
	switch e.Kind {
	case ErrorKindMacNotificationSys:
		if e.Cause != nil {
			return e.Cause.Error()
		}
		return e.Msg
	case ErrorKindParse:
		if e.Cause != nil {
			return fmt.Sprintf("Parsing Error: %s", e.Cause.Error())
		}
		return fmt.Sprintf("Parsing Error: %s", e.Msg)
	case ErrorKindConversion:
		return fmt.Sprintf("Conversion Error: %s", e.Msg)
	case ErrorKindImplementationMissing:
		return `No Dbus implementation available, please compile with either feature ="z" or feature="d"`
	default:
		if e.Cause != nil && e.Msg == "" {
			return e.Cause.Error()
		}
		return e.Msg
	}
}

func (e Error) Unwrap() error {
	return e.Cause
}
