// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-opener 2.7.3, src/error.rs.

package tauripluginopener

import "fmt"

// Error mirrors crate::Error with exact upstream Display strings.
type Error struct {
	Msg   string
	Cause error
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Cause }

func errForbiddenURL(url string, with *string) error {
	suffix := ""
	if with != nil {
		suffix = " with " + *with
	}
	return &Error{Msg: fmt.Sprintf("Not allowed to open url %s%s", url, suffix)}
}

func errForbiddenPath(path string, with *string) error {
	suffix := ""
	if with != nil {
		suffix = " with " + *with
	}
	return &Error{Msg: fmt.Sprintf("Not allowed to open path %s%s", path, suffix)}
}

func errUnsupportedPlatform() error {
	return &Error{Msg: "API not supported on the current platform"}
}

func errNoParent(path string) error {
	return &Error{Msg: fmt.Sprintf("Path doesn't have a parent: %s", path)}
}
