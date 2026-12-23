// SPDX-License-Identifier: Apache-2.0

package macos

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// wantPanic checks that exactly one panic was logged, with its value and the function that
// failed, and accepts it.
func (f *fake) wantPanic(value, function string) {
	f.t.Helper()
	const message = "tao: panic in the event loop"
	var found []string
	f.errs = slices.DeleteFunc(f.errs, func(e string) bool {
		logged := strings.HasPrefix(e, message)
		if logged {
			found = append(found, e)
		}
		return logged
	})
	if len(found) != 1 || !strings.Contains(found[0], "panic="+value) || !strings.Contains(found[0], function) {
		f.t.Errorf("logged %d panics, want one with %q in %s: %q", len(found), value, function, found)
	}
}

func ignoreEvents(tao.Event, *tao.EventLoopWindowTarget, *tao.ControlFlow) {}

func panicOf(fn func()) (p any) {
	defer func() { p = recover() }()
	fn()
	return nil
}

// AppKit ends the process after applicationWillTerminate:, so a panic has to be reported and
// to turn into an error code there.
func TestLoopPanicWhileTerminating(t *testing.T) {
	codes := []int{}
	defer func(old func(int)) { exitProcess = old }(exitProcess)
	exitProcess = func(code int) { codes = append(codes, code) }

	saveFails := func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
		if _, ok := e.(tao.EventLoopDestroyed); ok {
			panic("saving failed")
		}
	}
	t.Run("in LoopDestroyed", func(t *testing.T) {
		codes = nil
		kit, f, l := fakeLoop(t)
		f.script = func() { l.launched(); l.willTerminate() }
		if p := panicOf(func() { l.RunReturn(saveFails) }); p != "saving failed" {
			t.Error("resumed with", p)
		}
		kit.wantPanic("saving failed", "TestLoopPanicWhileTerminating")
		if !slices.Equal(codes, []int{2}) {
			t.Error("exit codes", codes)
		}
	})
	t.Run("before", func(t *testing.T) {
		codes = nil
		kit, f, l := fakeLoop(t)
		f.script = func() { l.launched(); l.observe(beforeWaiting); l.willTerminate() }
		panicOf(func() {
			l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
				if _, ok := e.(tao.EventMainEventsCleared); ok {
					panic("first")
				}
			})
		})
		kit.wantPanic("first", "TestLoopPanicWhileTerminating")
		if !slices.Equal(codes, []int{2}) {
			t.Error("exit codes", codes)
		}
	})
	t.Run("none", func(t *testing.T) {
		codes = nil
		_, f, l := fakeLoop(t)
		f.script = func() { l.launched(); l.willTerminate() }
		l.RunReturn(ignoreEvents)
		if len(codes) != 0 {
			t.Error("exit codes", codes)
		}
	})
}

// A handler that asks AppKit to terminate is still running when applicationWillTerminate:
// comes. It must not be called again inside itself.
func TestLoopTerminateInsideTheHandler(t *testing.T) {
	_, f, l := fakeLoop(t)
	f.script = func() { l.launched() }
	depth, destroyed := 0, 0
	l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
		if depth++; depth > 1 {
			t.Error("called inside itself with", e)
		}
		defer func() { depth-- }()
		switch e.(type) {
		case tao.EventNewEvents:
			l.willTerminate()
			if f.stops != 1 {
				t.Error("stops", f.stops)
			}
		case tao.EventLoopDestroyed:
			destroyed++
		}
	})
	if destroyed != 1 {
		t.Error("LoopDestroyed", destroyed)
	}
}

// What the delegate gets while the handler runs waits in the queue. Whatever the handler does
// at that time, also if it runs a dialog whose loop uses up every wake, the events come in the
// same pass, or the loop is woken once after the handler has returned.
func TestLoopDelegateWakesTheLoop(t *testing.T) {
	calls := map[string]func(l *EventLoop){
		"reopen":   func(l *EventLoop) { l.reopen(false) },
		"URLs":     func(l *EventLoop) { l.openURLs([]string{"https://example.org/"}) },
		"activity": func(l *EventLoop) { l.continueActivity("https://example.org/") },
	}
	// The events of one pass, and whether the queued events are still to come then.
	phases := map[string]bool{
		"NewEvents": true, "User": true, "Device": false, "MainEventsCleared": false,
		"RedrawRequested": false, "RedrawEventsCleared": false,
	}
	phase := func(e tao.Event) string {
		return strings.TrimPrefix(fmt.Sprintf("%T", e), "tao.Event")
	}
	for name, call := range calls {
		for at, samePass := range phases {
			t.Run(name+" in "+at, func(t *testing.T) {
				_, f, l := fakeLoop(t)
				proxy := l.CreateProxy()
				asked, inside, delivered := false, false, 0
				after := func(pass string, wantDelivered int, wantWakes int32) {
					if wakes := f.wakes.Swap(0); delivered != wantDelivered || wakes != wantWakes {
						t.Errorf("%s: delivered %d times, %d wakes, want %d and %d", pass, delivered, wakes, wantDelivered, wantWakes)
					}
				}
				f.script = func() {
					l.launched()
					l.observe(beforeWaiting)
					_ = proxy.SendEvent(1)
					l.deviceEvents(1, 0, 0, 0)
					l.QueueRedraw(tao.NewWindowId(Id(1)))
					f.wakes.Store(0)
					asked = true
					l.observe(afterWaiting)
					l.observe(beforeWaiting)
					if samePass {
						after("first pass", 1, 0)
					} else {
						after("first pass", 0, 1)
					}
					l.observe(afterWaiting)
					l.observe(beforeWaiting)
					after("second pass", 1, 0)
				}
				l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
					if inside {
						t.Error("called inside itself with", e)
					}
					inside = true
					defer func() { inside = false }()
					switch e.(type) {
					case tao.EventReopen, tao.EventOpened:
						delivered++
					}
					if asked && phase(e) == at {
						asked = false
						call(l)
						// The loop of a dialog.
						l.observe(beforeWaiting)
						f.wakes.Store(0)
						l.observe(afterWaiting)
						l.observe(beforeWaiting)
					}
				})
				if asked {
					t.Error("the pass has no", at)
				}
			})
		}
	}
}

// A callback can fail while no handler runs. The next run goes on with that panic, as nothing
// would stop it, and the one after it works.
func TestLoopPanicBetweenRuns(t *testing.T) {
	kit, f, l := fakeLoop(t)
	runs := 0
	f.script = func() { runs++ }
	l.RunReturn(ignoreEvents)
	func() {
		defer l.stopAppOnPanic()
		panic("drawing")
	}()
	kit.wantPanic("drawing", "TestLoopPanicBetweenRuns")
	if f.stops != 0 {
		t.Error("stopped an application that does not run")
	}
	if p := panicOf(func() { l.RunReturn(ignoreEvents) }); p != "drawing" || runs != 1 {
		t.Errorf("resumed with %v after %d runs", p, runs)
	}
	if p := panicOf(func() { l.RunReturn(ignoreEvents) }); p != nil || runs != 2 {
		t.Errorf("resumed again with %v, %d runs", p, runs)
	}
}

// Something else can turn the run loop between two runs. User events wait for the next one.
func TestLoopUserEventsBetweenRuns(t *testing.T) {
	_, f, l := fakeLoop(t)
	p := l.CreateProxy()
	f.script = func() { l.ready = true; l.observe(afterWaiting); l.observe(beforeWaiting) }
	var got []any
	collect := func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
		if u, ok := e.(tao.EventUser); ok {
			got = append(got, u.Event)
		}
	}
	l.RunReturn(collect)
	for i := range 3 {
		if err := p.SendEvent(i); err != nil {
			t.Fatal(err)
		}
		l.observe(afterWaiting)
		l.observe(beforeWaiting)
	}
	if len(got) != 0 {
		t.Error("delivered without a handler:", got)
	}
	l.RunReturn(collect)
	if !slices.Equal(got, []any{0, 1, 2}) {
		t.Error("got", got)
	}
}

func TestLoopWakes(t *testing.T) {
	_, f, l := fakeLoop(t)
	p := l.CreateProxy()
	wakes := func(what string, fn func()) {
		t.Helper()
		before := f.wakes.Load()
		if fn(); f.wakes.Load() != before+1 {
			t.Errorf("%s wakes the loop %d times", what, f.wakes.Load()-before)
		}
	}
	wakes("SendEvent", func() { _ = p.SendEvent(1) })
	id := tao.NewWindowId(Id(1))
	wakes("the first redraw", func() { l.QueueRedraw(id) })
	wakes("the same redraw", func() { l.QueueRedraw(id) })
	if len(l.redraw) != 1 {
		t.Error("queued", l.redraw)
	}
}

// A redraw that MainEventsCleared asks for comes in the same pass.
func TestLoopRedrawInTheSamePass(t *testing.T) {
	_, f, l := fakeLoop(t)
	id := tao.NewWindowId(Id(1))
	f.script = func() { l.launched(); l.observe(beforeWaiting) }
	trace := ""
	l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
		switch e.(type) {
		case tao.EventMainEventsCleared:
			trace += "M"
			l.QueueRedraw(id)
		case tao.EventRedrawRequested:
			trace += "R"
		case tao.EventRedrawEventsCleared:
			trace += "C"
		}
	})
	if trace != "MRC" {
		t.Error(trace)
	}
}

// Start is when the loop last went to sleep.
func TestLoopStartTime(t *testing.T) {
	_, f, l := fakeLoop(t)
	var slept [][2]tao.Instant
	sleep := func() {
		from := tao.InstantNow()
		l.observe(beforeWaiting)
		slept = append(slept, [2]tao.Instant{from, tao.InstantNow()})
		time.Sleep(2 * time.Millisecond)
		l.observe(afterWaiting)
	}
	f.script = func() { l.launched(); sleep(); sleep(); sleep() }
	var starts []tao.Instant
	resume := tao.InstantNow()
	l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, c *tao.ControlFlow) {
		v, ok := e.(tao.EventNewEvents)
		if !ok {
			return
		}
		switch cause := v.Cause.(type) {
		case tao.StartCauseInit:
			*c = tao.ControlFlowWait{}
		case tao.StartCauseWaitCancelled:
			starts = append(starts, cause.Start)
			if len(starts) == 2 {
				*c = tao.ControlFlowWaitUntil{Instant: resume}
			}
		case tao.StartCauseResumeTimeReached:
			starts = append(starts, cause.Start)
		}
	})
	if len(starts) != 3 {
		t.Fatal(len(starts), "causes with a start")
	}
	for i, start := range starts {
		if start.Compare(slept[i][0]) < 0 || start.Compare(slept[i][1]) > 0 {
			t.Errorf("sleep %d does not start when the loop goes to sleep", i)
		}
	}
}

// Command and key up goes to the key window alone; everything else only to the superclass.
func TestLoopSendEvent(t *testing.T) {
	_, _, l := fakeLoop(t)
	for name, c := range map[string]struct {
		event  applicationEvent
		window int
		queued int
	}{
		"command key up":   {applicationEvent{kind: 11, flags: NSEventModifierFlagCommand}, 1, 0},
		"key up":           {applicationEvent{kind: 11}, 0, 0},
		"command key down": {applicationEvent{kind: 10, flags: NSEventModifierFlagCommand}, 0, 0},
		"mouse moved":      {applicationEvent{kind: 5, deltaX: 1, deltaY: 2}, 0, 3},
		"mouse down":       {applicationEvent{kind: 1}, 0, 1},
	} {
		l.events = nil
		window, super := 0, 0
		l.sendEvent(c.event, func() { window++ }, func() { super++ })
		if window != c.window || super != 1-c.window || len(l.events) != c.queued {
			t.Errorf("%s: window %d, superclass %d, queued %d", name, window, super, len(l.events))
		}
	}
}

func TestLoopActivationAndDock(t *testing.T) {
	_, f, l := fakeLoop(t)
	l.SetActivationPolicy(Accessory)
	l.SetActivateIgnoringOtherApps(false)
	l.launched()
	if f.chosen != Accessory || f.ignore {
		t.Error("activated with", f.chosen, f.ignore)
	}
	f.foreign = true // someone has set another delegate
	l.target.SetDockVisibility(false)
	if len(f.transforms) != 0 {
		t.Error("changed the Dock for another delegate")
	}
	f.foreign = false
	l.target.SetDockVisibility(false)
	if !slices.Equal(f.transforms, []bool{false}) {
		t.Error(f.transforms)
	}

	// 0 and 2 are the current process. 1 has it in the Dock, 4 does not.
	var modes []int32
	n := &runLoop{cfAPI: &cfAPI{transform: func(psn *[2]uint32, mode int32) int32 {
		if *psn != [2]uint32{0, 2} {
			t.Error("process", *psn)
		}
		modes = append(modes, mode)
		return 0
	}}}
	n.transformProcess(true)
	n.transformProcess(false)
	if !slices.Equal(modes, []int32{1, 4}) {
		t.Error("modes", modes)
	}
}

func TestLoopCloseGivesBack(t *testing.T) {
	kit := newFake(t)
	before := appState
	l, err := newEventLoop(&loopFake{})
	if err != nil {
		t.Fatal(err)
	}
	if appState != AppState(l.loopState) {
		t.Error("the loop does not get the events")
	}
	w := kit.window()
	defer w.Close()
	p := &DpiChangedProxy{window: &ownedRef{sys.Retain(w.NSWindow())}, SuggestedSize: dpi.LogicalSize{Width: 90, Height: 50}, ScaleFactor: 2}
	l.QueueEvent(p)
	l.Close()
	if p.NsWindow() != 0 {
		t.Error("the queued event still holds its window")
	}
	if appState != before {
		t.Error("the previous receiver is not back")
	}
}
