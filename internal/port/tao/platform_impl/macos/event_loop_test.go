// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
package macos

import (
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type loopFake struct {
	indicator  tao.ProgressBarState
	transforms []bool
	loopSystem
	s       *loopState
	stops   int
	wakes   atomic.Int32
	foreign bool // the application has another delegate
	chosen  ActivationPolicy
	ignore  bool
	script  func()
	arms    []float64
}

func (f *loopFake) install(s *loopState) error { f.s = s; return nil }

func (f *loopFake) run() { f.script() }

func (f *loopFake) activate(p ActivationPolicy, ignore bool) { f.chosen, f.ignore = p, ignore }

func (f *loopFake) arm(d float64) { f.arms = append(f.arms, d) }

func (f *loopFake) stopAndPost() { f.stops++ }

func (f *loopFake) dispose() {}

func (f *loopFake) wake() { f.wakes.Add(1) }

func (f *loopFake) newSource() uintptr { return 1 }

func (f *loopFake) signal(uintptr) {}

func (f *loopFake) releaseSource(uintptr) {}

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

func (f *loopFake) absoluteTime() float64 { return 100 }

func (f *loopFake) ownsDelegate() bool { return !f.foreign }

func (f *loopFake) transform(show bool) { f.transforms = append(f.transforms, show) }

func fakeLoop(t *testing.T) (*fake, *loopFake, *EventLoop) {
	kit := newFake(t)
	f := &loopFake{}
	l, err := newEventLoop(f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	return kit, f, l
}

func TestLoopBatches(t *testing.T) {
	kit, f, l := fakeLoop(t)
	w := kit.window()
	defer w.Close()
	for _, e := range l.events {
		e.Close()
	}
	l.events = nil
	id := tao.NewWindowId(w.Id())
	p := l.CreateProxy()
	f.script = func() {
		l.launched()
		l.observe(beforeWaiting)
		l.observe(afterWaiting)
		l.observe(beforeWaiting)
		l.observe(afterWaiting)
		l.observe(beforeWaiting)
		l.observe(loopExit)
	}
	var got string
	code := l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, c *tao.ControlFlow) {
		switch v := e.(type) {
		case tao.EventNewEvents:
			switch v.Cause.(type) {
			case tao.StartCauseInit:
				got += "I"
				*c = tao.ControlFlowWait{}
				l.HandleRedraw(id)
				l.QueueRedraw(id)
			case tao.StartCauseWaitCancelled:
				got += "W"
				*c = tao.ControlFlowWaitUntil{Instant: tao.InstantNow().Add(-1)}
			case tao.StartCauseResumeTimeReached:
				got += "T"
				*c = tao.ControlFlowExitWithCode{Code: 12}
			}
		case tao.EventRedrawRequested:
			got += "R"
			w.Close()
			p.SendEvent(1)
		case tao.EventUser:
			got += "U"
			l.deviceEvents(5, 3, -2, 0)
		case tao.EventDevice:
			got += "E"
			l.observe(beforeWaiting)
		case tao.EventWindow:
			if _, ok := v.Event.(tao.WindowEventDestroyed); ok {
				got += "D"
			}
		case tao.EventMainEventsCleared:
			got += "M"
		case tao.EventRedrawEventsCleared:
			got += "C"
		case tao.EventLoopDestroyed:
			got += "X"
		}
	})
	if got != "IMRCWUDEEEMCTMCX" || code != 12 || !slices.Equal(f.arms, []float64{timerStart, timerStop, timerStart}) {
		t.Fatal(got, code, f.arms)
	}
}

func TestLoopDPIAndDelegate(t *testing.T) {
	kit, f, l := fakeLoop(t)
	w := kit.window()
	defer w.Close()
	p := &DpiChangedProxy{window: &ownedRef{sys.Retain(w.NSWindow())}, SuggestedSize: dpi.LogicalSize{Width: 90, Height: 50}, ScaleFactor: 2}
	l.QueueEvent(p)
	f.script = func() {
		l.launched()
		l.openURLs([]string{"?", "file:///a%20b", "https://BÜCHER.example"})
		if l.continueActivity("") || l.continueActivity("bad") || !l.continueActivity("https://example.org") {
			t.Fatal("activity")
		}
		if l.reopen(false) || !l.reopen(true) {
			t.Fatal("reopen")
		}
		l.observe(beforeWaiting)
		l.terminate()
	}
	var urls []string
	var reopened []bool
	destroyed := 0
	l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, c *tao.ControlFlow) {
		switch v := e.(type) {
		case tao.EventOpened:
			for _, u := range v.URLs {
				urls = append(urls, u.String())
			}
		case tao.EventReopen:
			reopened = append(reopened, v.HasVisibleWindows)
		case tao.EventWindow:
			if d, ok := v.Event.(tao.WindowEventScaleFactorChanged); ok {
				if d.NewInnerSize.Width != 180 || d.NewInnerSize.Height != 100 {
					t.Fatal(d)
				}
				d.NewInnerSize.Width = 360
			}
		case tao.EventLoopDestroyed:
			destroyed++
		}
	})
	if !slices.Equal(urls, []string{"file:///a%20b", "https://xn--bcher-kva.example/", "https://example.org/"}) || !slices.Equal(reopened, []bool{false, true}) || destroyed != 1 || p.NsWindow() != 0 || kit.native(w).frame.Size.Width != 180 {
		t.Fatal(urls, reopened, destroyed, p.NsWindow(), kit.native(w).frame)
	}
}

func TestLoopPanicAndRestart(t *testing.T) {
	kit, f, l := fakeLoop(t)
	f.script = func() { l.ready = true; l.observe(beforeWaiting); l.observe(beforeWaiting) }
	called := 0
	func() {
		defer func() {
			if recover() != "callback" {
				t.Fatal("panic lost")
			}
		}()
		l.RunReturn(func(tao.Event, *tao.EventLoopWindowTarget, *tao.ControlFlow) { called++; panic("callback") })
	}()
	if called != 1 || l.callback != nil || l.inCallback || f.stops != 1 {
		t.Fatal(called, f.stops)
	}
	kit.wantPanic("callback", "TestLoopPanicAndRestart")
	for i := int32(1); i <= 2; i++ {
		if code := l.RunReturn(func(_ tao.Event, _ *tao.EventLoopWindowTarget, c *tao.ControlFlow) {
			*c = tao.ControlFlowExitWithCode{Code: i}
		}); code != 1 {
			t.Fatal("sticky exit", code)
		}
	}
}

func TestLoopProxyClose(t *testing.T) {
	_, f, l := fakeLoop(t)
	p := l.CreateProxy().(*Proxy)
	other := p.Clone()
	copyP := *p
	copyP.Close()
	if p.SendEvent(1) == nil {
		t.Fatal("copied proxy")
	}
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			for i := range 1000 {
				if err := other.SendEvent(i); err != nil {
					return
				}
			}
		})
	}
	f.script = func() {
		l.launched()
		if l.closed {
			t.Fatal("early disposal")
		}
	}
	l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
		if _, ok := e.(tao.EventNewEvents); ok {
			copyLoop := *l
			copyLoop.Close()
		}
	})
	wg.Wait()
	if !l.closed || other.SendEvent(2) == nil || len(l.queue.sources) != 0 {
		t.Fatal("queue survived")
	}
}

func TestLoopDockAndTimer(t *testing.T) {
	_, f, l := fakeLoop(t)
	l.SetDockVisibility(false)
	l.launched()
	l.target.SetDockVisibility(true)
	l.target.SetDockVisibility(false)
	then := tao.InstantNow().Add(-2 * time.Second)
	l.aux.lastShow = &then
	l.target.SetDockVisibility(false)
	if !slices.Equal(f.transforms, []bool{false, true, false}) {
		t.Fatal(f.transforms)
	}
	l.startAt(tao.InstantNow().Add(time.Minute))
	if v := f.arms[len(f.arms)-1]; v < 159 || v > 160 {
		t.Fatal(v)
	}
	a, b, c := progressRects(102, 120)
	if a.Size.Height != 8 || b.Size.Width != 101 || c.Size.Width != 100 {
		t.Fatal(a, b, c)
	}
}

// TestLoopRecording checks what testdata/loop/compare.sh has recorded: the traces of tao and of
// the translation are the same, and they show what the scenario is about.
func TestLoopRecording(t *testing.T) {
	if os.Getenv("GOURI_COMPARE_MACOS_LOOP") != "1" {
		t.Skip("run testdata/loop/compare.sh on a macOS runner")
	}
	read := func(name string) string {
		b, err := os.ReadFile("testdata/loop/target/" + name)
		if err != nil {
			t.Error(err)
		}
		return string(b)
	}
	// Where want is a list of lines, the order of the others is up to AppKit.
	for name, want := range map[string][]string{
		"basic": {"init\nwait\nwait-cancelled\nuser 7\ndeadline\nmain-cleared\nredraw\nredraw-cleared\ndestroyed\nloop-destroyed\nreturn 23\nexit 0\n"},
		// As tao 0.37.3 did on macOS 15: AppKit draws the window before the launch is over. Whether another
		// version does so later, after init, has not been recorded.
		"visible":     {"drawn\ninit\ndisplay\ndisplayed\ndrawn again\nloop-destroyed\nreturn 4\nexit 0\n"},
		"twice":       {"1 init\n1 loop-destroyed\n1 return 1\n2 ", "2 loop-destroyed\n2 return 1\nexit 0\n"},
		"delegate":    {"reopen answers true\n", "init\n", "reopen false\nreopen answers false\n", "opened https://example.org/a%20b file:///tmp/x\nreopen true\nreopen answers true\nopened https://example.org/activity\nactivity answers true\nloop-destroyed\nreturn 0\nexit 0\n"},
		"policy":      {"policy 1\npolicy 0\nreturn 0\nexit 0\n"},
		"terminate":   {"init\nloop-destroyed\nexit 0\n"},
		"command-key": {"key window: true\nkey up, command: true times: 1\nkey up, command: false times: 1\nreturn 0\nexit 0\n"},
	} {
		reference, got := read("tao/"+name+".txt"), read("go/"+name+".txt")
		if reference != got {
			t.Errorf("%s:\ntao %q\ngo  %q", name, reference, got)
		}
		for _, lines := range want {
			if !strings.Contains(reference, lines) {
				t.Errorf("%s: tao does not print %q: %q", name, lines, reference)
			}
		}
	}
	for name, want := range map[string]string{
		"panic":            "recovered handler failed\nuser 8\nreturn 5\nexit 0\n",
		"dialog":           "reopen answers false\ndialog closed\nreopen, soon: true\nreturn 0\nexit 0\n",
		"terminate-panic":  "loop-destroyed\nexit 2\n",
		"terminate-inside": "terminate\nexit 0\n",
	} {
		if got := read("go/" + name + ".txt"); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"panic", "terminate-panic"} {
		if log := read("go/" + name + ".err"); strings.Count(log, "tao: panic in the event loop") != 1 || !strings.Contains(log, "main.failingHandler") {
			t.Errorf("%s: the panic and its place are not reported once: %q", name, log)
		}
	}
}

func (f *loopFake) progress(p tao.ProgressBarState) { f.indicator = p }

func TestLoopProgressAndReentry(t *testing.T) {
	kit, f, l := fakeLoop(t)
	p := uint64(555)
	state := tao.ProgressStatePaused
	l.target.SetProgressBar(tao.ProgressBarState{State: &state, Progress: &p})
	p = 0
	state = tao.ProgressStateNone
	kit.drain()
	if *f.indicator.Progress != 100 || *f.indicator.State != tao.ProgressStatePaused {
		t.Fatal("progress was not copied and clamped")
	}
	var trace string
	f.script = func() { l.launched(); l.observe(beforeWaiting); l.observe(afterWaiting); l.observe(beforeWaiting) }
	until := tao.InstantNow().Add(time.Hour)
	l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, c *tao.ControlFlow) {
		switch v := e.(type) {
		case tao.EventNewEvents:
			if cause, ok := v.Cause.(tao.StartCauseWaitCancelled); ok {
				if cause.RequestedResume == nil || !cause.RequestedResume.Equal(until) {
					t.Fatal(cause)
				}
				trace += "W"
				*c = tao.ControlFlowExit
			} else {
				trace += "I"
				l.reopen(true)
				trace += "i"
				*c = tao.ControlFlowWaitUntil{Instant: until}
			}
		case tao.EventReopen:
			trace += "R"
			l.openURLs([]string{"file:///x"})
		case tao.EventOpened:
			trace += "F"
		case tao.EventLoopDestroyed:
			trace += "X"
		}
	})
	if trace != "IiRWFX" {
		t.Fatal(trace)
	}
}

func TestLoopDeviceButtons(t *testing.T) {
	_, _, l := fakeLoop(t)
	l.deviceEvents(5, 0, 0, 0)
	for _, kind := range []uint{1, 2, 3, 4, 25, 26} {
		l.deviceEvents(kind, 0, 0, 7)
	}
	if len(l.events) != 6 {
		t.Fatal(len(l.events))
	}
	for i, w := range l.events {
		b := w.(StaticEvent).Event.(tao.EventDevice).Event.(tao.DeviceEventButton)
		if b.Button != 7 || (b.State == tao.ElementStatePressed) != (i%2 == 0) {
			t.Fatal(i, b)
		}
	}
}

func TestLoopCommandRelease(t *testing.T) {
	if !commandKeyUp(11, NSEventModifierFlagCommand|NSEventModifierFlagShift) || commandKeyUp(10, NSEventModifierFlagCommand) || commandKeyUp(11, 0) {
		t.Fatal("Command release routing")
	}
}

func TestLoopCloseInsideDPI(t *testing.T) {
	kit, f, l := fakeLoop(t)
	w := kit.window()
	p := &DpiChangedProxy{window: &ownedRef{sys.Retain(w.NSWindow())}, SuggestedSize: dpi.LogicalSize{Width: 90, Height: 50}, ScaleFactor: 2}
	l.QueueEvent(p)
	f.script = func() { l.launched(); l.observe(beforeWaiting); l.observe(beforeWaiting) }
	closed := false
	l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
		if v, ok := e.(tao.EventWindow); ok {
			switch d := v.Event.(type) {
			case tao.WindowEventScaleFactorChanged:
				w.Close()
				d.NewInnerSize.Width = 300
				kit.since()
			case tao.WindowEventDestroyed:
				closed = true
			}
		}
	})
	if !closed || p.NsWindow() != 0 || contains(kit.since(), "WindowSetContentSize") {
		t.Fatal("closed DPI target")
	}
}

// The address of a window is its id. The application closes one and makes the next before the loop
// comes to the Destroyed of the first, which must not look like the end of the second.
func TestLoopDestroyedIsOfTheClosedWindow(t *testing.T) {
	kit, f, l := fakeLoop(t)
	kit.reuse = true
	first := kit.window()
	defer first.Close()
	var second *Window
	defer func() { second.Close() }()
	p := l.CreateProxy()
	p.SendEvent("close")
	p.SendEvent("open")
	f.script = func() { l.launched(); l.observe(beforeWaiting); l.observe(beforeWaiting) }
	var destroyed []tao.WindowId
	content := kit.objects[ID(first.Id().(Id))].content
	l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
		switch v := e.(type) {
		case tao.EventUser:
			if v.Event == "close" {
				first.Close()
				if o := kit.objects[ID(first.Id().(Id))]; o.refs == 0 || o.content != 0 || kit.objects[content].refs != 0 {
					t.Errorf("the closed window has %d references and the view %v, want its address alone", o.refs, o.content)
				}
			} else {
				second = kit.window()
			}
		case tao.EventWindow:
			if _, ok := v.Event.(tao.WindowEventDestroyed); ok {
				destroyed = append(destroyed, v.WindowId)
			}
		}
	})
	if want := []tao.WindowId{tao.NewWindowId(first.Id())}; !slices.Equal(destroyed, want) || second.Id() == first.Id() {
		t.Errorf("destroyed %v, want %v; the open window is %v", destroyed, want, second.Id())
	}
	// With its last event the closed window is gone.
	if kit.objects[ID(first.Id().(Id))].refs != 0 {
		t.Error("the closed window is still held")
	}
}
