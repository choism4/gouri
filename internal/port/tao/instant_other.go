//go:build !windows

package tao

import "time"

var clockStart = time.Now()

// monotonicClock is the monotonic part of time.Now, whose steps are fine enough here.
func monotonicClock() time.Duration { return time.Since(clockStart) }
