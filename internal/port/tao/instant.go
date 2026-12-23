// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Not in tao: the part of std::time::Instant that its event loops use.
//
// time.Time cannot take its place. On Windows time.Now moves only with the timer of the
// system, by default every 15.6 ms. A wait of 5 ms that starts again within one such step
// would get the same end as the one before, which is over, and an event loop that waits
// for a moment would be late or keep the processor busy until the next step. Rust reads
// the performance counter there, and so does InstantNow.
//
// Departures: Rust panics if the result of an addition does not fit. Add stops at the
// limit, 292 years away. Sub is negative where duration_since is zero.

package tao

import (
	"cmp"
	"math"
	"time"
)

// Instant is std::time::Instant: a moment on a clock that only goes forward and has
// nothing to do with the time of day. It is comparable with ==. The zero Instant is not
// after any that InstantNow returns.
type Instant struct {
	sinceStart time.Duration // of the clock
}

// InstantNow is Instant::now.
func InstantNow() Instant { return Instant{monotonicClock()} }

// Add returns the moment d after i, or before it if d is negative.
func (i Instant) Add(d time.Duration) Instant {
	sum := i.sinceStart + d
	if d > 0 && sum < i.sinceStart {
		sum = math.MaxInt64
	} else if d < 0 && sum > i.sinceStart {
		sum = math.MinInt64
	}
	return Instant{sum}
}

// Sub returns the time from other to i. It is negative if i is before other.
func (i Instant) Sub(other Instant) time.Duration {
	// Instants before the start of the clock come only from Add, but the difference
	// can still be too large.
	d := i.sinceStart - other.sinceStart
	switch {
	case i.sinceStart >= 0 && other.sinceStart < 0 && d < 0:
		return math.MaxInt64
	case i.sinceStart < 0 && other.sinceStart > 0 && d > 0:
		return math.MinInt64
	}
	return d
}

// Compare returns -1 if i is before other, 0 if they are the same and +1 if it is after.
func (i Instant) Compare(other Instant) int { return cmp.Compare(i.sinceStart, other.sinceStart) }

// Equal reports whether both are the same moment.
func (i Instant) Equal(other Instant) bool { return i == other }

// countsToDuration converts a reading of the performance counter of Windows. The seconds
// go first, as in Rust: counts times a second does not fit in 64 bits for long.
func countsToDuration(counts, frequency int64) time.Duration {
	return time.Duration(counts/frequency)*time.Second +
		time.Duration(counts%frequency)*time.Second/time.Duration(frequency)
}
