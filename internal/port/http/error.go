// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/error.rs.

package http

// Error wraps any typed http error (matching http::Error).
type Error struct {
	inner error
}

// Error implements error by delegating to the inner error's Display text.
func (e *Error) Error() string {
	if e == nil || e.inner == nil {
		return ""
	}
	return e.inner.Error()
}

// Unwrap returns the inner typed error (matching Error::get_ref).
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.inner
}

func (e *Error) isEmptyURI() bool {
	if e == nil {
		return false
	}
	inv, ok := e.inner.(InvalidURI)
	return ok && inv.isEmpty()
}

func wrapError(err error) error {
	if err == nil {
		return nil
	}
	if existing, ok := err.(*Error); ok {
		return existing
	}
	return &Error{inner: err}
}
