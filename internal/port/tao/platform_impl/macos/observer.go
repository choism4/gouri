// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Translated from tao 0.37.3, src/platform_impl/macos/observer.rs.
package macos

import (
	"errors"
	"math"

	"github.com/choism4/gouri/internal/port/tao"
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

type cfAPI struct {
	main                                                                         func() uintptr
	wake, release, invalidateObserver, invalidateTimer, invalidateSource, signal func(uintptr)
	addObserver, addTimer, addSource                                             func(uintptr, uintptr, uintptr)
	createObserver                                                               func(uintptr, uintptr, uint8, int, uintptr, *[5]uintptr) uintptr
	createTimer                                                                  func(uintptr, float64, float64, uintptr, int, uintptr, uintptr) uintptr
	createSource                                                                 func(uintptr, int, *[10]uintptr) uintptr
	now                                                                          func() float64
	setFire                                                                      func(uintptr, float64)
	transform                                                                    func(*[2]uint32, int32) int32
	common, observer, timer, source                                              uintptr
}
type runLoop struct {
	*cfAPI
	rl, begin, end, clock uintptr
}

// transformProcess shows the application in the Dock or removes it from there.
func (n *runLoop) transformProcess(show bool) {
	const (
		kCurrentProcess                          = 2
		kProcessTransformToForegroundApplication = 1
		kProcessTransformToUIElementApplication  = 4
	)
	mode := int32(kProcessTransformToForegroundApplication)
	if !show {
		mode = kProcessTransformToUIElementApplication
	}
	n.cfAPI.transform(&[2]uint32{0, kCurrentProcess}, mode)
}

func (n *runLoop) setupObservers() error {
	a := n.cfAPI
	n.rl = a.main()
	var context [5]uintptr
	n.begin = a.createObserver(0, afterWaiting, 1, math.MinInt, a.observer, &context)
	if n.begin == 0 {
		return errors.New("could not create after-wait observer")
	}
	a.addObserver(n.rl, n.begin, a.common)
	n.end = a.createObserver(0, beforeWaiting|loopExit, 1, math.MaxInt, a.observer, &context)
	if n.end == 0 {
		return errors.New("could not create before-wait observer")
	}
	a.addObserver(n.rl, n.end, a.common)
	return nil
}

func (n *runLoop) setupTimer() error {
	a := n.cfAPI
	n.clock = a.createTimer(0, timerStop, 0.0000001, 0, 0, a.timer, 0)
	if n.clock == 0 {
		return errors.New("could not create run loop timer")
	}
	a.addTimer(n.rl, n.clock, a.common)
	return nil
}

func (n *runLoop) disposeCF() {
	if n.clock != 0 {
		n.invalidateTimer(n.clock)
		n.release(n.clock)
	}
	for _, ref := range []uintptr{n.begin, n.end} {
		if ref != 0 {
			n.invalidateObserver(ref)
			n.release(ref)
		}
	}
}

func (n *runLoop) arm(date float64) { n.setFire(n.clock, date) }

func (n *runLoop) absoluteTime() float64 { return n.now() }

func (n *runLoop) wake() { n.cfAPI.wake(n.rl) }

func (n *runLoop) newSource() uintptr {
	ctx := [10]uintptr{9: n.source}
	src := n.createSource(0, math.MaxInt-1, &ctx)
	if src == 0 {
		panic("could not create event loop source")
	}
	n.addSource(n.rl, src, n.common)
	return src
}

func (n *runLoop) signal(src uintptr) { n.cfAPI.signal(src) }

func (n *runLoop) releaseSource(src uintptr) { n.invalidateSource(src); n.release(src) }
