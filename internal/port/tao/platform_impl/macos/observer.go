// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Translated from tao 0.37.3, src/platform_impl/macos/observer.rs.
package macos

import (
	"github.com/choism4/gouri/internal/port/tao"
	"math"
)

const (
	timerStart    = -math.MaxFloat64
	timerStop     = math.MaxFloat64
	beforeWaiting = 1 << 5
	afterWaiting  = 1 << 6
	loopExit      = 1 << 7
)

func (s *loopState) startAt(at tao.Instant) {
	d := at.Sub(tao.InstantNow())
	if d <= 0 {
		s.native.arm(timerStart)
	} else {
		s.native.arm(s.native.absoluteTime() + d.Seconds())
	}
}
func (s *loopState) observe(activity uintptr) {
	defer s.stopAppOnPanic()
	switch activity {
	case afterWaiting:
		s.wakeup()
	case beforeWaiting:
		s.cleared()
	case loopExit:
	default:
		panic("unexpected run loop activity")
	}
}
