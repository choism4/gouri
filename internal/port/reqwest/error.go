// Copyright (c) 2016-2025 Sean McArthur
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from reqwest 0.13.5, src/error.rs.

package reqwest

import "errors"

// Kind is the start of the text of an Error.
type Kind string

const (
	Builder  Kind = "builder error"
	Sending  Kind = "error sending request"
	Body     Kind = "request or response body error"
	Decode   Kind = "error decoding response body"
	Redirect Kind = "error following redirect"
)

// Error is reqwest::Error. Its text names the address and leaves the cause to its source.
type Error struct {
	Kind  Kind
	URL   string // empty if the error has none
	Cause error
}

func (e *Error) Unwrap() error { return e.Cause }
func (e *Error) Error() string {
	if e.URL == "" {
		return string(e.Kind)
	}
	return string(e.Kind) + " for url (" + e.URL + ")"
}

var (
	ErrBadScheme        = errors.New("URL scheme is not allowed")
	ErrTooManyRedirects = errors.New("too many redirects")
)
