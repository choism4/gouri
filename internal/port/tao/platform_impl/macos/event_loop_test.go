// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
package macos

import (
	"github.com/choism4/gouri/internal/port/tao"
	"testing"
)

type loopFake struct {
	loopSystem
	s      *loopState
	stops  int
	script func()
	arms   []float64
}

func (f *loopFake) install(s *loopState) error      { f.s = s; return nil }
func (f *loopFake) run()                            { f.script() }
func (f *loopFake) activate(ActivationPolicy, bool) {}
func (f *loopFake) arm(d float64)                   { f.arms = append(f.arms, d) }
func (f *loopFake) stopAndPost()                    { f.stops++ }
func (f *loopFake) dispose()                        {}
func (f *loopFake) wake()                           {}
func (f *loopFake) newSource() uintptr              { return 1 }
func (f *loopFake) signal(uintptr)                  {}
func (f *loopFake) releaseSource(uintptr)           {}
func TestLoopReturn(t *testing.T) {
	newFake(t)
	f := &loopFake{}
	l, err := newEventLoop(f)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	p := l.CreateProxy()
	f.script = func() { l.launched(); l.observe(beforeWaiting) }
	var got string
	code := l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, c *tao.ControlFlow) {
		switch e.(type) {
		case tao.EventNewEvents:
			got += "I"
			p.SendEvent(42)
		case tao.EventUser:
			got += "U"
			*c = tao.ControlFlowExitWithCode{Code: 17}
		case tao.EventMainEventsCleared:
			got += "M"
			*c = tao.ControlFlowWait{}
		case tao.EventRedrawEventsCleared:
			got += "R"
		case tao.EventLoopDestroyed:
			got += "D"
		}
	})
	if code != 17 || got != "IUMRD" || f.stops != 1 {
		t.Fatal(code, got, f.stops)
	}
}
