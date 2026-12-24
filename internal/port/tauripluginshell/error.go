// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-shell 2.6.0, src/error.rs.

package tauripluginshell

import "fmt"

// Error mirrors crate::Error with exact upstream Display strings.
type Error struct {
	Msg   string
	Cause error
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Cause }

func errCurrentExeHasNoParent() error {
	return &Error{Msg: "current executable path has no parent"}
}

func errUnknownProgramName(name string) error {
	return &Error{Msg: fmt.Sprintf("unknown program %s", name)}
}

func errSidecarNotAllowed(program string) error {
	return &Error{Msg: fmt.Sprintf("sidecar not configured under `tauri.conf.json > bundle > externalBin`: %s", program)}
}

func errProgramNotAllowed(program string) error {
	return &Error{Msg: fmt.Sprintf("program not allowed on the configured shell scope: %s", program)}
}

func errUnknownEncoding(encoding string) error {
	return &Error{Msg: fmt.Sprintf("unknown encoding %s", encoding)}
}
