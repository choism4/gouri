// Tests written for the Go translation; upstream has none for runner.rs.

package windows

import (
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

// eventName is a short name of e for comparing sequences.
func eventName(e tao.Event) string {
	switch e := e.(type) {
	case tao.EventNewEvents:
		switch e.Cause.(type) {
		case tao.StartCauseInit:
			return "New(Init)"
		case tao.StartCausePoll:
			return "New(Poll)"
		case tao.StartCauseWaitCancelled:
			return "New(WaitCancelled)"
		case tao.StartCauseResumeTimeReached:
			return "New(ResumeTimeReached)"
		}
	case tao.EventMainEventsCleared:
		return "MainEventsCleared"
	case tao.EventRedrawEventsCleared:
		return "RedrawEventsCleared"
	case tao.EventRedrawRequested:
		return fmt.Sprintf("Redraw(%#x)", hwndOf(e.WindowId))
	case tao.EventLoopDestroyed:
		return "LoopDestroyed"
	case tao.EventUser:
		return fmt.Sprintf("User(%v)", e.Event)
	case tao.EventWindow:
		return fmt.Sprintf("%#x:%T", hwndOf(e.WindowId), e.Event)[len("0x100:tao."):]
	case tao.EventDevice:
		return fmt.Sprintf("Device(%v)", e.Event)
	}
	return fmt.Sprintf("%#v", e)
}

// newTestRunner has a handler that records the events. on runs after the recording.
func newTestRunner(on func(tao.Event, *tao.ControlFlow)) (*eventLoopRunner, *[]string) {
	r := newEventLoopRunner(loopWindow, waitThreadNo)
	events := &[]string{}
	r.setEventHandler(func(e tao.Event, cf *tao.ControlFlow) {
		*events = append(*events, eventName(e))
		if on != nil {
			on(e, cf)
		}
	})
	return r, events
}

func user(v any) tao.Event { return tao.EventUser{Event: v} }

func panicOf(f func()) (v any) {
	defer func() { v = recover() }()
	f()
	return nil
}

func wantEvents(t *testing.T, what string, got *[]string, want ...string) {
	t.Helper()
	if !slices.Equal(*got, want) {
		t.Errorf("%s:\n got %v\nwant %v", what, *got, want)
	}
	*got = nil
}

// Every transition of runner.rs, move_state_to.
func TestRunnerTransitions(t *testing.T) {
	const (
		init     = "New(Init)"
		poll     = "New(Poll)"
		main     = "MainEventsCleared"
		cleared  = "RedrawEventsCleared"
		gone     = "LoopDestroyed"
		mustFail = "panic"
	)
	want := map[runnerState][5][]string{
		//                          Uninitialized  Idle                     HandlingMain     HandlingRedraw   Destroyed
		stateUninitialized:        {nil, {init, main, cleared}, {init}, {init, main}, {init, main, cleared, gone}},
		stateIdle:                 {{mustFail}, nil, {poll}, {poll, main}, {gone}},
		stateHandlingMainEvents:   {{mustFail}, {main, cleared}, nil, {main}, {main, cleared, gone}},
		stateHandlingRedrawEvents: {{mustFail}, {cleared}, {cleared, poll}, nil, {cleared, gone}},
		stateDestroyed:            {{mustFail}, {mustFail}, {mustFail}, {mustFail}, nil},
	}
	for from, row := range want {
		for to, events := range row {
			f := installLoopFake(t)
			r, got := newTestRunner(nil)
			r.runnerState = from
			before := sys.InstantNow().Add(-time.Minute)
			r.lastEventsCleared = before
			if panicOf(func() { r.moveStateTo(runnerState(to)) }) != nil {
				*got = append(*got, mustFail)
			}
			if !slices.Equal(*got, events) {
				t.Errorf("%d to %d: %v, want %v", from, to, *got, events)
			}
			if r.runnerState != runnerState(to) {
				t.Errorf("%d to %d: state %d", from, to, r.runnerState)
			}
			if slices.Contains(events, cleared) != (r.lastEventsCleared.Compare(before) > 0) {
				t.Errorf("%d to %d: the start of the next wait is %v", from, to, r.lastEventsCleared.Sub(before))
			}
			// NewEvents asks for the WM_PAINT that ends the turn.
			paints := 0
			if slices.Contains(events, init) || slices.Contains(events, poll) {
				paints = 1
			}
			if calls := f.take(); len(calls) != paints || paints == 1 && calls[0] != "RedrawWindow(0x900)" {
				t.Errorf("%d to %d: calls %v", from, to, calls)
			}
		}
	}
}

// The messages of upstream's log crate have its name in front, as port/ARCHITECTURE.md
// asks.
func TestRunnerLog(t *testing.T) {
	installLoopFake(t)
	var out strings.Builder
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	r, _ := newTestRunner(nil)
	r.poll()
	r.sendEvent(tao.EventRedrawRequested{WindowId: rootWindowID(1)})
	r.poll()
	r.redrawEventsCleared()
	want := []string{
		`msg="tao: RedrawRequested dispatched without explicit MainEventsCleared"`,
		`msg="tao: NewEvents emitted without explicit RedrawEventsCleared"`,
		`msg="tao: RedrawEventsCleared emitted without explicit MainEventsCleared"`,
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != len(want) {
		t.Fatalf("log %q", lines)
	}
	for i, w := range want {
		if !strings.Contains(lines[i], "level=DEBUG "+w) {
			t.Errorf("line %q, want %s", lines[i], w)
		}
	}
}

func TestRunnerBuffersWhileTheHandlerRuns(t *testing.T) {
	installLoopFake(t)
	var r *eventLoopRunner
	r, got := newTestRunner(func(e tao.Event, _ *tao.ControlFlow) {
		switch eventName(e) {
		case "New(Init)":
			r.sendEvent(user("in NewEvents"))
		case "User(1)":
			r.sendEvent(user("2"))
			r.sendEvent(user("3"))
			if len(r.eventBuffer) != 2 {
				t.Errorf("%d events buffered, want 2", len(r.eventBuffer))
			}
		case "User(2)":
			r.sendEvent(user("4"))
		}
	})
	r.sendEvent(user("1"))
	wantEvents(t, "order", got, "New(Init)", "User(in NewEvents)", "User(1)", "User(2)", "User(3)", "User(4)")
	r.sendEvent(user("5"))
	wantEvents(t, "same turn", got, "User(5)")
	r.redrawEventsCleared()
	wantEvents(t, "end of the turn", got, "MainEventsCleared", "RedrawEventsCleared")
}

func TestRunnerBuffersWithoutAHandler(t *testing.T) {
	installLoopFake(t)
	r := newEventLoopRunner(loopWindow, waitThreadNo)
	r.sendEvent(user("early"))
	got := []string{}
	r.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) { got = append(got, eventName(e)) })
	r.poll()
	wantEvents(t, "events", &got, "New(Init)", "User(early)")
	if panicOf(func() { r.setEventHandler(func(tao.Event, *tao.ControlFlow) {}) }) == nil {
		t.Error("a second handler was accepted")
	}
	r.resetRunner()
	if r.runnerState != stateUninitialized || !r.shouldBuffer() || !r.controlFlow.Equal(tao.ControlFlowPoll{}) {
		t.Errorf("after reset: %+v", r)
	}
	// The reset leaves what is buffered to the next run.
	r.sendEvent(user("between"))
	r.resetRunner()
	r.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) { got = append(got, eventName(e)) })
	r.poll()
	wantEvents(t, "next run", &got, "New(Init)", "User(between)")
}

func TestRunnerRedrawRequested(t *testing.T) {
	installLoopFake(t)
	var r *eventLoopRunner
	r, got := newTestRunner(func(e tao.Event, _ *tao.ControlFlow) {
		if eventName(e) == "User(nested)" {
			r.sendEvent(tao.EventRedrawRequested{WindowId: rootWindowID(0x101)})
		}
	})
	redraw := tao.EventRedrawRequested{WindowId: rootWindowID(0x100)}
	r.sendEvent(redraw)
	r.sendEvent(redraw)
	wantEvents(t, "events", got, "New(Init)", "MainEventsCleared", "Redraw(0x100)", "Redraw(0x100)")
	// A redraw request is never buffered: during a handler it is a panic, as upstream.
	r.sendEvent(user("nested"))
	if p := r.takePanicError(); p == nil || p.value != "either event handler is re-entrant (likely), or no event handler is registered (very unlikely)" {
		t.Errorf("panic %+v", p)
	}
}

func TestRunnerCatchUnwind(t *testing.T) {
	installLoopFake(t)
	r := newEventLoopRunner(0, 0)
	if !r.catchUnwind(func() {}) || r.takePanicError() != nil {
		t.Error("no panic")
	}
	if r.catchUnwind(func() { panic("one") }) {
		t.Error("a panic is a success")
	}
	if r.catchUnwind(func() { t.Error("ran while a panic was waiting") }) {
		t.Error("success while a panic was waiting")
	}
	if p := r.takePanicError(); p == nil || p.value != "one" || r.takePanicError() != nil {
		t.Errorf("panic %+v, want one, once", p)
	}
	// The nested panic takes priority, whether the outer function returns or panics.
	for _, outer := range []func(){func() {}, func() { panic("outer") }} {
		if r.catchUnwind(func() { r.catchUnwind(func() { panic("inner") }); outer() }) {
			t.Error("a nested panic is a success")
		}
		if p := r.takePanicError(); p == nil || p.value != "inner" {
			t.Errorf("panic %+v, want inner", p)
		}
	}
	if r.catchUnwind(func() { panic(nil) }) || r.takePanicError() == nil {
		t.Error("panic(nil) is a success")
	}
}

func TestRunnerHandlerPanics(t *testing.T) {
	installLoopFake(t)
	r, got := newTestRunner(func(e tao.Event, cf *tao.ControlFlow) {
		*cf = tao.ControlFlowWait{}
		if eventName(e) == "User(bad)" {
			panic("handler")
		}
	})
	r.sendEvent(user("bad"))
	wantEvents(t, "events", got, "New(Init)", "User(bad)")
	if !r.shouldBuffer() || !r.controlFlow.Equal(tao.ControlFlowPoll{}) {
		t.Error("handler and control flow must be gone")
	}
	r.sendEvent(user("later"))
	if len(r.eventBuffer) != 1 {
		t.Error("a later event must be buffered")
	}
	if p := r.takePanicError(); p == nil || p.value != "handler" {
		t.Errorf("panic %+v", p)
	}
}

func TestRunnerControlFlow(t *testing.T) {
	installLoopFake(t)
	set := tao.ControlFlow(tao.ControlFlowExitWithCode{Code: 3})
	var r *eventLoopRunner
	r, _ = newTestRunner(func(_ tao.Event, cf *tao.ControlFlow) {
		if !r.controlFlow.Equal(tao.ControlFlowPoll{}) {
			t.Errorf("the runner's control flow is %v during the handler", r.controlFlow)
		}
		*cf = set
	})
	r.poll()
	set = tao.ControlFlowWait{}
	r.sendEvent(user(1))
	if !r.controlFlow.Equal(tao.ControlFlowExitWithCode{Code: 3}) {
		t.Errorf("exit was taken back: %v", r.controlFlow)
	}
	r.controlFlow, set = tao.ControlFlowWait{}, nil
	r.sendEvent(user(2))
	if r.controlFlow == nil || !r.controlFlow.Equal(tao.DefaultControlFlow()) {
		t.Errorf("control flow %v of a handler that sets nil", r.controlFlow)
	}
}

func TestRunnerStartCause(t *testing.T) {
	installLoopFake(t)
	now := sys.InstantNow()
	start := now.Add(-time.Second)
	past, future := now.Add(-time.Millisecond), now.Add(time.Hour)
	for _, tc := range []struct {
		flow tao.ControlFlow
		want tao.StartCause
	}{
		{tao.ControlFlowPoll{}, tao.StartCausePoll{}},
		{tao.ControlFlowWait{}, tao.StartCauseWaitCancelled{Start: start}},
		{tao.ControlFlowExitWithCode{Code: 1}, tao.StartCauseWaitCancelled{Start: start}},
		{tao.ControlFlowWaitUntil{Instant: future}, tao.StartCauseWaitCancelled{Start: start, RequestedResume: &future}},
		{tao.ControlFlowWaitUntil{Instant: past}, tao.StartCauseResumeTimeReached{Start: start, RequestedResume: past}},
	} {
		r := newEventLoopRunner(loopWindow, 0)
		var got tao.StartCause
		r.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) { got = e.(tao.EventNewEvents).Cause })
		r.runnerState, r.controlFlow, r.lastEventsCleared = stateIdle, tc.flow, start
		r.poll()
		if got == nil || !got.Equal(tc.want) {
			t.Errorf("%v: %#v, want %#v", tc.flow, got, tc.want)
		}
	}
}

// A handler that asks for the same wait again gets all of it, however short it is and
// however soon it asks.
func TestRunnerWaitsAgain(t *testing.T) {
	const interval, frames = 5 * time.Millisecond, 100
	f := &clockFake{loopFake: installLoopFake(t)}
	sys = f
	began := f.now
	var r *eventLoopRunner
	r, got := newTestRunner(func(e tao.Event, cf *tao.ControlFlow) {
		if _, ok := e.(tao.EventNewEvents); ok {
			*cf = tao.ControlFlowWaitUntil{Instant: sys.InstantNow().Add(interval)}
		}
	})
	r.poll()
	r.redrawEventsCleared()
	for i := range frames {
		until := r.controlFlow.(tao.ControlFlowWaitUntil).Instant
		if left := until.Sub(f.now); left != interval {
			t.Fatalf("wait %d: %v left of %v", i, left, interval)
		}
		f.now = until
		*got = nil
		r.poll()
		r.redrawEventsCleared()
		if (*got)[0] != "New(ResumeTimeReached)" {
			t.Fatalf("wait %d: %v", i, *got)
		}
	}
	if d := f.now.Sub(began); d != frames*interval {
		t.Errorf("%d waits of %v took %v", frames, interval, d)
	}
}

// A moment that stays the same is not moved by what happens before it.
func TestRunnerKeepsTheMoment(t *testing.T) {
	f := &clockFake{loopFake: installLoopFake(t)}
	l := newLoop(t, f.loopFake)
	sys = f
	until := f.now.Add(time.Second)
	var causes []tao.StartCause
	r := l.target.runner
	r.setEventHandler(func(e tao.Event, cf *tao.ControlFlow) {
		if e, ok := e.(tao.EventNewEvents); ok {
			causes = append(causes, e.Cause)
		}
		*cf = tao.ControlFlowWaitUntil{Instant: until}
	})
	r.poll()
	for _, after := range []time.Duration{0, 1, 300 * time.Millisecond, time.Second - 1, time.Second, time.Hour} {
		r.redrawEventsCleared()
		processControlFlow(r)
		if f.until != until {
			t.Errorf("the wait thread waits %v longer", f.until.Sub(until))
		}
		start := r.lastEventsCleared
		f.now = until.Add(after - time.Second)
		r.sendEvent(tao.EventUser{Event: after}) // an unrelated message
		r.poll()
		want := tao.StartCause(tao.StartCauseWaitCancelled{Start: start, RequestedResume: &until})
		if after >= time.Second {
			want = tao.StartCauseResumeTimeReached{Start: start, RequestedResume: until}
		}
		if got := causes[len(causes)-1]; !got.Equal(want) {
			t.Errorf("after %v: %#v, want %#v", after, got, want)
		}
	}
	// The event loop waits for the last bit itself, and not longer.
	f.now, f.step = until.Add(-5), 1
	r.runnerState = stateHandlingMainEvents // no NewEvents, which would read the clock
	ThreadEventTargetCallback(loopWindow, newEventsMsg, 0, 0)
	if f.now != until.Add(1) {
		t.Errorf("waited until %v after the moment", f.now.Add(-1).Sub(until))
	}
	r.resetRunner()
}

// clockFake has a clock that tests set.
type clockFake struct {
	*loopFake
	now  tao.Instant
	step time.Duration // added by each reading
}

func (f *clockFake) InstantNow() tao.Instant {
	now := f.now
	f.now = f.now.Add(f.step)
	return now
}

func scaleFactorChanged(w HWND, size *dpi.PhysicalSize) tao.Event {
	return tao.EventWindow{WindowId: rootWindowID(w), Event: tao.WindowEventScaleFactorChanged{ScaleFactor: 1.5, NewInnerSize: size}}
}

// A scale factor event that had to wait gets a size of its own, and the size the
// application chooses is set afterwards, if the window it was about is still there.
func TestRunnerBufferedScaleFactor(t *testing.T) {
	for _, tc := range []struct {
		name  string
		size  dpi.PhysicalSize
		after func(*w1Fake, *Window) // runs between the event and its delivery
		want  bool
	}{
		{"unchanged", dpi.PhysicalSize{Width: 10, Height: 20}, nil, false},
		{"changed", dpi.PhysicalSize{Width: 300, Height: 200}, nil, true},
		{"closed", dpi.PhysicalSize{Width: 300, Height: 200}, closers["closed"], false},
		{"destroyed", dpi.PhysicalSize{Width: 300, Height: 200}, closers["destroyed"], false},
		{"its handle has another window", dpi.PhysicalSize{Width: 300, Height: 200}, func(f *w1Fake, w *Window) {
			f.destroy(w)
			if f.open().hwnd != w.hwnd {
				t.Error("want the same handle")
			}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := installW1Fake(t)
			w := f.open()
			var r *eventLoopRunner
			f.style = WS_CAPTION
			size := dpi.PhysicalSize{Width: 10, Height: 20}
			seen := false
			r = newEventLoopRunner(loopWindow, 0)
			r.registerWindow(w.hwnd, w)
			r.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) {
				switch e := e.(type) {
				case tao.EventUser:
					r.sendEvent(scaleFactorChanged(w.hwnd, &size))
					size.Width = 99 // the sender goes on with its own copy
					if tc.after != nil {
						tc.after(f, w)
					}
				case tao.EventWindow:
					s := e.Event.(tao.WindowEventScaleFactorChanged)
					if *s.NewInnerSize != (dpi.PhysicalSize{Width: 10, Height: 20}) || s.ScaleFactor != 1.5 {
						t.Errorf("event %+v %v", s, *s.NewInnerSize)
					}
					seen = true
					f.take()
					*s.NewInnerSize = tc.size
				}
			})
			f.windows[loopWindow] = &fakeHWND{}
			r.sendEvent(user(1))
			if p := r.takePanicError(); p != nil {
				t.Fatalf("panic %v", p.value)
			}
			if !seen || size.Width != 99 {
				t.Errorf("seen %v, the sender's size %v", seen, size)
			}
			// The size is that of the inside: the frame comes on top.
			var want []string
			if tc.want {
				want = []string{"AdjustWindowRect with a caption", fmt.Sprintf("SetWindowPos(0,0,%dx%d,0x4216)", int32(tc.size.Width)+f.adjDelta.Right-f.adjDelta.Left, int32(tc.size.Height)+f.adjDelta.Bottom-f.adjDelta.Top)}
			}
			var got []string
			for _, c := range f.take() {
				if strings.HasPrefix(c, "SetWindowPos") {
					got = append(got, c)
				} else if strings.HasPrefix(c, "AdjustWindowRect") {
					var style uint32
					_, _ = fmt.Sscanf(c[strings.Index(c, "style="):], "style=%v", &style)
					if style&WS_CAPTION != 0 {
						c = "AdjustWindowRect with a caption"
					}
					got = append(got, c)
				}
			}
			wantCalls(t, "resized", got, want...)
		})
	}
}

// The window of a scale factor event is also known while the windows are painted, when
// ownedWindowsSet is empty.
func TestRunnerScaleFactorDuringTheRedraw(t *testing.T) {
	for _, reused := range []bool{false, true} {
		f := installW1Fake(t)
		w := f.open()
		f.windows[loopWindow] = &fakeHWND{}
		r := newEventLoopRunner(loopWindow, 0)
		r.registerWindow(w.hwnd, w)
		size := dpi.PhysicalSize{Width: 10, Height: 20}
		r.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) {
			switch e := e.(type) {
			case tao.EventRedrawRequested:
				r.sendEvent(scaleFactorChanged(w.hwnd, &size))
			case tao.EventWindow:
				e.Event.(tao.WindowEventScaleFactorChanged).NewInnerSize.Width = 300
			}
		})
		r.runnerState = stateHandlingRedrawEvents
		r.ownedWindows(func(h HWND) { r.sendEvent(tao.EventRedrawRequested{WindowId: rootWindowID(h)}) })
		if reused {
			f.destroy(w)
			r.removeWindow(w.hwnd, w)
			if next := f.open(); next.hwnd != w.hwnd {
				t.Fatal("want the same handle")
			} else {
				r.registerWindow(next.hwnd, next)
			}
		}
		f.take()
		r.redrawEventsCleared()
		r.poll()
		resized := slices.ContainsFunc(f.take(), func(c string) bool { return strings.HasPrefix(c, "SetWindowPos") })
		if resized == reused {
			t.Errorf("handle reused %v: resized %v", reused, resized)
		}
		if p := r.takePanicError(); p != nil {
			t.Errorf("panic %v", p.value)
		}
	}
	r := newEventLoopRunner(0, 0)
	r.registerWindow(1, nil)
	r.removeWindow(1, &Window{})
	if len(r.windows) != 1 || len(r.ownedWindowsSet) != 1 {
		t.Error("removed by another owner")
	}
	r.removeWindow(1, nil)
	if len(r.windows) != 0 {
		t.Error("a removed window stays")
	}
}

func TestRunnerOwnedWindows(t *testing.T) {
	f := installW1Fake(t)
	first, second := f.open(), f.open()
	r := newEventLoopRunner(0, 0)
	r.registerWindow(first.hwnd, first)
	r.registerWindow(second.hwnd, second)
	r.registerWindow(0x500, nil)
	visit := func(f func(HWND)) (seen []HWND) {
		r.ownedWindows(func(h HWND) {
			seen = append(seen, h)
			if f != nil {
				f(h)
			}
		})
		slices.Sort(seen)
		return seen
	}
	if got := visit(nil); !reflect.DeepEqual(got, []HWND{0x100, 0x101, 0x500}) {
		t.Errorf("visited %#x", got)
	}
	// What is removed during a visit stays, as upstream; what is added is kept.
	visit(func(h HWND) { r.removeWindow(h, r.windows[h]); r.registerWindow(0x600, nil) })
	if got := visit(nil); !reflect.DeepEqual(got, []HWND{0x100, 0x101, 0x500, 0x600}) {
		t.Errorf("visited %#x", got)
	}
	// A window that goes away during a visit is neither visited nor kept.
	got := visit(func(HWND) {
		for _, w := range []*Window{first, second} {
			if f.alive(w.hwnd) != nil {
				f.DestroyWindow(w.hwnd)
			}
		}
	})
	if len(got) > 3 {
		t.Errorf("visited %#x after both were destroyed", got)
	}
	if len(r.ownedWindowsSet) != 2 {
		t.Errorf("windows %v: those that are gone stay", r.ownedWindowsSet)
	}
	if got := visit(nil); !reflect.DeepEqual(got, []HWND{0x500, 0x600}) {
		t.Errorf("visited %#x", got)
	}
	r.removeWindow(0x600, nil)
	if got := visit(nil); !reflect.DeepEqual(got, []HWND{0x500}) {
		t.Errorf("visited %#x", got)
	}
	if panicOf(func() { visit(func(HWND) { panic("visit") }) }) != "visit" || len(visit(nil)) != 0 {
		t.Error("a panic must pass, and the set is lost, as upstream")
	}
}

func TestIDs(t *testing.T) {
	if hwndOf(rootWindowID(0x42)) != 0x42 || !rootWindowID(1).Equal(rootWindowID(1)) || rootWindowID(1).Equal(rootWindowID(2)) {
		t.Error("window id")
	}
	if WindowID(1).Compare(WindowID(2)) >= 0 || WindowID(5).String() != "WindowId(5)" || WindowID(1).Compare(nil) != -1 {
		t.Error("window id order")
	}
	if DeviceID(1).Compare(DeviceID(2)) >= 0 || !DeviceID(3).Equal(DeviceID(3)) || DeviceID(3).String() != "DeviceId(3)" || DeviceID(1).Compare(nil) != -1 {
		t.Error("device id")
	}
	if !deviceID.Equal(wrapDeviceID(0)) {
		t.Error("the constant device id is not 0")
	}
	if _, ok := DeviceID(0).PersistentIdentifier(); ok {
		t.Error("device 0 has a name")
	}
}

var errFake = errors.New("fake failure")
