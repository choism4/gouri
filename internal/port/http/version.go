// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/version.rs.

package http

import "fmt"

// Version represents an HTTP protocol version (http::Version).
type Version int

// HTTP versions in upstream order.
const (
	HTTP09 Version = iota
	HTTP10
	HTTP11
	HTTP2
	HTTP3
)

// DefaultVersion returns Version::default() (HTTP/1.1).
func DefaultVersion() Version { return HTTP11 }

// String formats v matching http::Version's Debug implementation.
func (v Version) String() string {
	switch v {
	case HTTP09:
		return "HTTP/0.9"
	case HTTP10:
		return "HTTP/1.0"
	case HTTP11:
		return "HTTP/1.1"
	case HTTP2:
		return "HTTP/2.0"
	case HTTP3:
		return "HTTP/3.0"
	default:
		return fmt.Sprintf("Version(%d)", int(v))
	}
}
