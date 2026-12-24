// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/timeout.rs.

package notifyrust

import (
	"errors"
	"math"
	"time"
)

// TimeoutKind mirrors notify_rust::Timeout variants.
type TimeoutKind int

const (
	TimeoutDefault TimeoutKind = iota
	TimeoutNever
	TimeoutMilliseconds
)

// Timeout mirrors notify_rust::Timeout.
type Timeout struct {
	Kind TimeoutKind
	MS   uint32
}

// TimeoutFromI32 mirrors impl From<i32> for Timeout.
func TimeoutFromI32(v int32) Timeout {
	switch {
	case v > 0:
		return Timeout{Kind: TimeoutMilliseconds, MS: uint32(v)}
	case v < 0:
		return Timeout{Kind: TimeoutDefault}
	default:
		return Timeout{Kind: TimeoutNever}
	}
}

// TimeoutFromDuration mirrors impl From<Duration> for Timeout.
func TimeoutFromDuration(d time.Duration) Timeout {
	if d <= 0 {
		return Timeout{Kind: TimeoutNever}
	}
	ms := d.Milliseconds()
	if ms > math.MaxUint32 {
		return Timeout{Kind: TimeoutDefault}
	}
	return Timeout{Kind: TimeoutMilliseconds, MS: uint32(ms)}
}

// Int32 mirrors impl From<Timeout> for i32.
func (t Timeout) Int32() int32 {
	switch t.Kind {
	case TimeoutNever:
		return 0
	case TimeoutMilliseconds:
		return int32(t.MS)
	default:
		return -1
	}
}

// ParseTimeout mirrors impl FromStr for Timeout.
func ParseTimeout(s string) (Timeout, error) {
	switch s {
	case "default":
		return Timeout{Kind: TimeoutDefault}, nil
	case "never":
		return Timeout{Kind: TimeoutNever}, nil
	default:
		ms, err := parseU32(s)
		return Timeout{Kind: TimeoutMilliseconds, MS: ms}, err
	}
}

// parseU32 is u32::from_str, with the texts of ParseIntError.
func parseU32(s string) (uint32, error) {
	if s == "" {
		return 0, errors.New("cannot parse integer from empty string")
	}
	if len(s) > 1 && s[0] == '+' {
		s = s[1:]
	}
	v := uint64(0)
	for _, c := range []byte(s) {
		if c < '0' || c > '9' {
			return 0, errors.New("invalid digit found in string")
		}
		if v = v*10 + uint64(c-'0'); v > math.MaxUint32 {
			return 0, errors.New("number too large to fit in target type")
		}
	}
	return uint32(v), nil
}
