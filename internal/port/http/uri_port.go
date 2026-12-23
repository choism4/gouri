// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from http 1.5.0, src/uri/port.rs.

package http

import "strconv"

// Port represents the port component of a URI (http::uri::Port<&str>).
type Port struct {
	port uint16
	repr string
}

func parsePort(s string) (Port, bool) {
	if len(s) == 0 {
		return Port{}, false
	}
	// Match Rust u16::from_str: optional leading '+' is allowed, '-' is not.
	digits := s
	if digits[0] == '+' {
		digits = digits[1:]
		if len(digits) == 0 {
			return Port{}, false
		}
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return Port{}, false
		}
	}
	v, err := strconv.ParseUint(digits, 10, 16)
	if err != nil {
		return Port{}, false
	}
	return Port{port: uint16(v), repr: s}, true
}

// Uint16 returns the port number as uint16 (Port::as_u16).
func (p Port) Uint16() uint16 { return p.port }

// AsStr returns the original port string (Port::as_str).
func (p Port) AsStr() string { return p.repr }

// String formats the numeric port matching Display for Port (uses u16 Display).
func (p Port) String() string { return strconv.FormatUint(uint64(p.port), 10) }

// Equal compares two Ports by numeric value (ignoring string representation).
func (p Port) Equal(other Port) bool { return p.port == other.port }
