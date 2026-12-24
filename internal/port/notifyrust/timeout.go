// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/timeout.rs.

package notifyrust

import (
	"math"
	"strconv"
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
		v, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			return Timeout{}, err
		}
		return Timeout{Kind: TimeoutMilliseconds, MS: uint32(v)}, nil
	}
}
