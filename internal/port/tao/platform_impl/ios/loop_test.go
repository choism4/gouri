// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Headless UIKit and Core Foundation ordering tests.
package ios

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	t "github.com/choism4/gouri/internal/port/tao"
	p "github.com/choism4/gouri/internal/port/tao/platform"
)

// Recycle every address, including the view. A stale write is therefore
// visible on the replacement object even if all three native IDs match.
type kit struct {
	Native
	onKey                             func()
	refs                              map[ID]int
	calls                             []string
	dates                             []float64
	events                            []t.Event
	scene                             ID
	manifest, multi, gpu, wrongThread bool
	scale                             float64
	major                             int
	bounds                            CGRect
	frames                            []CGRect
	badge                             int32
	fail                              ID
}

func (k *kit) log(format string, args ...any) {
	k.calls = append(k.calls, fmt.Sprintf(format, args...))
}

func (k *kit) IsMainThread() bool                { return !k.wrongThread }
func (k *kit) RegisterDelegates()                { k.log("register") }
func (k *kit) Version() NSOperatingSystemVersion { return NSOperatingSystemVersion{Major: k.major} }
func (k *kit) Idiom() p.Idiom                    { return p.Phone }
func (k *kit) Retain(id ID)                      { k.refs[id]++; k.log("+%d", id) }
func (k *kit) Release(id ID) {
	k.refs[id]--
	k.log("-%d", id)
	if k.refs[id] < 0 {
		panic("overrelease")
	}
}

func (k *kit) RetainCount(id ID) int { return k.refs[id] }
func (k *kit) alloc(id ID) ID {
	if id == k.fail {
		return 0
	}
	if k.refs[id] != 0 {
		panic("reuse while retained")
	}
	k.Retain(id)
	return id
}

func (k *kit) NewView(ID, CGRect) ID                  { return k.alloc(1) }
func (k *kit) NewController() ID                      { return k.alloc(2) }
func (k *kit) NewWindow(CGRect) ID                    { return k.alloc(3) }
func (k *kit) GPU(ID) bool                            { return k.gpu }
func (k *kit) SetProperty(_ ID, key Property, v uint) { k.log("prop%d=%d", key, v) }
func (k *kit) SetView(ID, ID)                         { k.log("view") }
func (k *kit) SetRoot(_, v ID)                        { k.log("root%d", v) }
func (k *kit) SetScreen(_, v ID)                      { k.log("screen%d", v) }
func (k *kit) MakeKey(ID) {
	k.log("key")
	if k.onKey != nil {
		k.onKey()
	}
}
func (k *kit) Display(ID)                               { k.log("display") }
func (k *kit) Screen(ID) ID                             { return 4 }
func (k *kit) MainScreen() ID                           { return 4 }
func (k *kit) Scale(ID) float64                         { return k.scale }
func (k *kit) ScreenScale(ID) float64                   { return k.scale }
func (k *kit) Bounds(ID) CGRect                         { return k.bounds }
func (k *kit) Frame(ID) CGRect                          { return CGRect{} }
func (k *kit) Insets(ID) UIEdgeInsets                   { return UIEdgeInsets{Top: 3, Bottom: 4, Left: 1, Right: 2} }
func (k *kit) StatusFrame() CGRect                      { return CGRect{Size: CGSize{Height: 6}} }
func (k *kit) SetFrame(_ ID, r CGRect)                  { k.frames = append(k.frames, r) }
func (k *kit) Convert(_, _ ID, r CGRect, _ bool) CGRect { return r }
func (k *kit) SceneManifest() bool                      { return k.manifest }
func (k *kit) MultipleScenes() bool                     { return k.multi }
func (k *kit) Scenes() []ID {
	if k.scene != 0 {
		return []ID{k.scene}
	}
	return nil
}

func (k *kit) Windows(scene ID) []ID {
	if k.refs[3] > 0 && (scene == 0 || scene == k.scene) {
		return []ID{3}
	}
	return nil
}

func (k *kit) Scene(ID) ID              { return k.scene }
func (k *kit) SceneID(id ID) string     { return fmt.Sprint(id) }
func (k *kit) IsWindowScene(id ID) bool { return id > 0 }
func (k *kit) SetScene(_, id ID)        { k.scene = id; k.log("scene%d", id) }
func (k *kit) DestroySession(id ID)     { k.log("destroy%d", id) }
func (k *kit) Activate(a, b ID, m bool) { k.log("activate%d/%d/%t", a, b, m) }
func (k *kit) SetBadge(b int32)         { k.badge = b }
func (k *kit) Modes(ID) []ID            { return []ID{11, 12, 13} }
func (k *kit) FPS(ID) int               { return 120 }
func (k *kit) ModeSize(id ID) CGSize {
	if id == 12 {
		return CGSize{200, 100}
	}
	return CGSize{100, 50}
}

func (k *kit) handle(e t.Event, _ *t.EventLoopWindowTarget, _ *t.ControlFlow) {
	k.events = append(k.events, e)
	if w, ok := e.(t.EventWindow); ok {
		k.log("%T", w.Event)
	} else {
		k.log("%T", e)
	}
}

func fixture(test *testing.T) (*EventLoop, *kit) {
	k := &kit{refs: map[ID]int{}, scale: 1, major: 17, bounds: CGRect{Size: CGSize{100, 50}}}
	l := NewEventLoop(k, Frameworks{CFAbsoluteTimeGetCurrent: func() float64 { return 100 }, CFRunLoopTimerSetNextFireDate: func(_ ID, date float64) { k.dates = append(k.dates, date) }}, Callbacks{})
	test.Cleanup(func() {
		for _, w := range l.windows {
			w.Close()
		}
		l.Close()
		for id, n := range k.refs {
			if n != 0 {
				test.Errorf("object %d has %d outstanding claims", id, n)
			}
		}
	})
	return l, k
}

func makeWindow(test *testing.T, l *EventLoop) *Window {
	test.Helper()
	w, err := l.NewWindow(l, t.WindowAttributes{}, p.WindowBuilderIOS{})
	if err != nil {
		test.Fatal(err)
	}
	return w.(*Window)
}

func order(test *testing.T, k *kit, want ...string) {
	test.Helper()
	if !slices.Equal(k.calls, want) {
		test.Fatalf("calls %v, want %v", k.calls, want)
	}
	k.calls = nil
}

func TestGraph(test *testing.T) {
	edges := []string{"NL", "LE", "EC", "ER", "ET", "CE", "CR", "RC", "RW", "RP", "WE", "PE"}
	const names = "NLECRWPT"
	for i := range names {
		for j := range names {
			s := appState{phase: phase(i)}
			if slices.Contains(edges, string(names[i])+string(names[j])) {
				s.move(phase(j))
				if s.phase != phase(j) {
					test.Fatal(i, j)
				}
			} else {
				panics(test, func() { s.move(phase(j)) })
				if s.phase != phase(i) {
					test.Fatal("invalid edge changed state")
				}
			}
		}
	}
}

func TestSceneLaunch(test *testing.T) {
	l, k := fixture(test)
	k.manifest = true
	w := makeWindow(test, l)
	l.Key(3, true)
	l.WillLaunch(k.handle)
	l.DidFinishLaunching()
	l.MainEventsCleared()
	l.EventsCleared()
	if l.state.phase != launching || k.refs[3] != 3 {
		test.Fatal("premature launch")
	}
	k.calls = nil
	l.ConnectScene(7, 8)
	order(test, k, "+4", "screen0", "screen4", "-4", "root0", "root2", "key", "-3", "tao.EventNewEvents", "tao.WindowEventFocused", "scene7", "-3")
	l.Resign(0)
	l.Foreground(0)
	l.SceneActive(7)
	l.Resign(7)
	l.Foreground(7)
	l.DisconnectScene(7)
	order(test, k, "tao.WindowEventFocused", "tao.WindowEventFocused", "tao.WindowEventSuspended", "tao.WindowEventResumed", "tao.WindowEventDestroyed")
	l.ConnectScene(7, 8)
	l.ConnectScene(9, 10)
	order(test, k, "+7", "+8", "tao.EventSceneRequested", "-7", "-8", "+9", "+10", "tao.EventSceneRequested", "-9", "-10")
	l.Terminate()
	l.DisconnectScene(7)
	w.RequestRedraw()
	l.Terminate()
	order(test, k, "tao.WindowEventDestroyed", "tao.EventLoopDestroyed")
	w.Close()
	w.Close()
	order(test, k, "+3", "destroy7", "-1", "-2", "-3", "-3")
}

func TestRequestedScene(test *testing.T) {
	l, k := fixture(test)
	k.multi = true
	k.manifest = true
	l.WillLaunch(k.handle)
	l.ConnectScene(1, 2)
	w := makeWindow(test, l)
	if k.refs[3] != 2 || !slices.Contains(k.calls, "activate0/0/true") {
		test.Fatal(k.calls)
	}
	k.calls = nil
	l.ConnectScene(7, 8)
	w.SetFocus()
	k.major = 16
	w.SetFocus()
	order(test, k, "scene7", "-3", "activate0/7/true", "activate0/7/false")
}

func TestReentrantScaleAndReuse(test *testing.T) {
	l, k := fixture(test)
	k.scene = 7
	l.WillLaunch(k.handle)
	l.DidFinishLaunching()
	old := makeWindow(test, l)
	k.calls = nil
	var replacement *Window
	l.handler = func(e t.Event, target *t.EventLoopWindowTarget, flow *t.ControlFlow) {
		k.handle(e, target, flow)
		if ev, ok := e.(t.EventWindow); ok {
			if _, ok := ev.Event.(t.WindowEventScaleFactorChanged); ok {
				*flow = t.ControlFlowWait{}
				old.Close()
				replacement = makeWindow(test, l)
				replacement.RequestRedraw()
				old.Close()
			}
		}
	}
	if err := old.scaleChanged(2); err != nil {
		test.Fatal(err)
	}
	if !replacement.live() || len(k.frames) != 0 || !l.state.flow.Equal(t.ControlFlowPoll{}) {
		test.Fatal("stale DPI or control flow")
	}
	order(test, k, "tao.WindowEventScaleFactorChanged", "+3", "destroy7", "-1", "-2", "-3", "-3", "+1", "+2", "prop0=0", "prop1=26", "prop2=0", "prop3=0", "view", "+3", "scene7", "root2", "key", "display", "tao.WindowEventResized", "tao.WindowEventFocused")
}

func TestSleepAndRedraw(test *testing.T) {
	l, k := fixture(test)
	k.gpu = true
	now := t.Instant{}.Add(100 * time.Second)
	l.now = func() t.Instant { return now }
	var next t.ControlFlow = t.ControlFlowWait{}
	var w *Window
	l.WillLaunch(func(e t.Event, target *t.EventLoopWindowTarget, flow *t.ControlFlow) {
		k.handle(e, target, flow)
		*flow = next
		if _, ok := e.(t.EventRedrawRequested); ok {
			w.RequestRedraw()
		}
	})
	l.DidFinishLaunching()
	w = makeWindow(test, l)
	k.calls = nil
	w.RequestRedraw()
	w.RequestRedraw()
	turn := func() { l.MainEventsCleared(); l.EventsCleared() }
	turn()
	order(test, k, "tao.EventMainEventsCleared", "tao.EventRedrawRequested", "tao.EventRedrawEventsCleared")
	if len(l.state.gpu) != 1 {
		test.Fatal("lost next redraw")
	}
	wake := func() t.StartCause { l.Wakeup(); return k.events[len(k.events)-1].(t.EventNewEvents).Cause }
	if wake().(t.StartCauseWaitCancelled).RequestedResume != nil {
		test.Fatal("unexpected deadline")
	}
	next = t.ControlFlowWaitUntil{Instant: now.Add(time.Second)}
	turn()
	if wake().(t.StartCauseWaitCancelled).RequestedResume == nil {
		test.Fatal("no deadline")
	}
	turn()
	now = now.Add(time.Second)
	if _, ok := wake().(t.StartCauseResumeTimeReached); !ok {
		test.Fatal("expired")
	}
	next = t.ControlFlowPoll{}
	turn()
	next = t.ControlFlowExitWithCode{}
	if _, ok := wake().(t.StartCausePoll); !ok {
		test.Fatal("poll")
	}
	turn()
	if l.state.phase != pollFinished || !slices.Equal(k.dates, []float64{-math.MaxFloat64, math.MaxFloat64, 101, -math.MaxFloat64}) {
		test.Fatal(k.dates)
	}
	wake()
}

func TestTouchLayoutAndLegacy(test *testing.T) {
	l, k := fixture(test)
	l.WillLaunch(k.handle)
	l.DidFinishLaunching()
	w := makeWindow(test, l)
	k.calls = nil
	l.Resign(0)
	l.Foreground(0)
	w.SetPrefersStatusBarHidden(true)
	w.SetPrefersHomeIndicatorHidden(true)
	w.SetValidOrientations(p.Portrait)
	w.SetPreferredScreenEdgesDeferringSystemGestures(p.EdgeTop)
	order(test, k, "tao.WindowEventSuspended", "tao.WindowEventResumed", "prop0=1", "prop2=1", "prop1=2", "prop3=1")
	k.scale = 2
	w.SetBadgeCount(-1)
	size := w.InnerSize()
	if k.badge != -1 || size.Width != 194 || size.Height != 86 {
		test.Fatal(size)
	}
	k.major = 10
	if w.InnerSize().Height != 88 {
		test.Fatal("legacy status bar")
	}
	k.bounds.Size = CGSize{50, 100}
	l.Layout(3)
	if len(k.frames) != 1 || k.frames[0] != k.bounds {
		test.Fatal("rotation")
	}
	var keyboard CGRect
	l.KeyboardFrame = func(_, end CGRect) { keyboard = end }
	l.KeyboardChanged(CGRect{}, k.bounds)
	if keyboard != k.bounds || w.InnerSize().Height != 188 {
		test.Fatal("keyboard changed safe area")
	}
	k.events = nil
	if err := l.Touches(3, []Touch{{ID: 99, Phase: Began, Location: CGPoint{1, 2}, Capability: Available, Type: Pencil, Force: 1, Maximum: 2, Altitude: 3}, {Phase: Moved}, {Phase: Ended}, {Phase: Cancelled}}); err != nil {
		test.Fatal(err)
	}
	for i, phase := range []t.TouchPhase{t.TouchPhaseStarted, t.TouchPhaseMoved, t.TouchPhaseEnded, t.TouchPhaseCancelled} {
		touch := k.events[i].(t.EventWindow).Event.(t.WindowEventTouch).Touch
		if touch.Phase != phase {
			test.Fatal(touch)
		}
		if i == 0 {
			force := touch.Force.(t.ForceCalibrated)
			if touch.Id != 99 || touch.Location.Y != 4 || *force.AltitudeAngle != 3 || force.MaxPossibleForce != 2 {
				test.Fatal(touch)
			}
		} else if touch.Force != nil {
			test.Fatal("unsupported force")
		}
	}
	if l.Touches(3, []Touch{{Phase: Stationary}}) == nil || len(k.events) != 4 {
		test.Fatal("stationary")
	}
	if w.scaleChanged(math.NaN()) == nil {
		test.Fatal("invalid scale")
	}
	if l.OpenURLs("scene:openURLContexts:", []string{"%"}) || !l.OpenURLs("scene:openURLContexts:", []string{"%", "https://example.org/"}) {
		test.Fatal("URLs")
	}
}

func TestNativeFailuresAndModes(test *testing.T) {
	l, k := fixture(test)
	for k.fail = 1; k.fail <= 3; k.fail++ {
		if _, err := l.NewWindow(l, t.WindowAttributes{}, nil); err == nil {
			test.Fatal(k.fail)
		}
	}
	k.wrongThread = true
	panics(test, func() { l.SetBadgeCount(1) })
	k.wrongThread = false
	m := l.monitor(4)
	defer m.Close()
	for _, major := range []int{10, 17} {
		k.major = major
		v := m.VideoModes()
		if len(v) != 2 || v[0].Size().Width != 200 || v[1].Size().Width != 100 || v[0].BitDepth() != 32 || v[0].RefreshRate() != map[int]uint16{10: 60, 17: 120}[major] {
			test.Fatal(v)
		}
		for _, mode := range v {
			owner := mode.Inner().(*VideoMode)
			clone := owner.Clone()
			copy := *owner
			owner.Close()
			copy.Close()
			if clone.nativeID() == 0 {
				test.Fatal("clone lost mode")
			}
			clone.Close()
			panics(test, func() { owner.nativeID() })
		}
	}
}

func TestObserversAndProxy(test *testing.T) {
	l, k := fixture(test)
	a := &l.api
	a.DefaultMode = 11
	a.CommonModes = 12
	a.CFRunLoopGetMain = func() ID { return 20 }
	a.CFRunLoopObserverCreate = func(_ ID, mask uint, repeat uint8, order int, fn, ctx ID) ID {
		if ctx != 0 || repeat != 1 || order != []int{math.MinInt, 0, math.MaxInt}[fn-1] {
			test.Fatal("observer order")
		}
		k.log("observer%d/%d", fn, mask)
		return fn
	}
	a.CFRunLoopTimerCreate = func(_ ID, start, interval float64, _ uint, _ int, fn, _ ID) ID {
		if start != math.MaxFloat64 || interval != 1e-7 {
			test.Fatal("timer")
		}
		return fn
	}
	add := func(_ ID, id, mode ID) { k.log("add%d/%d", id, mode) }
	a.CFRunLoopAddObserver = add
	a.CFRunLoopAddTimer = add
	a.CFRunLoopAddSource = add
	invalidate := func(id ID) { k.log("invalidate%d", id) }
	l.callbacks = Callbacks{1, 2, 3, 4, 5, invalidate}
	a.CFRunLoopSourceInvalidate = invalidate
	a.CFRunLoopTimerInvalidate = invalidate
	a.CFRelease = func(id ID) { k.log("release%d", id) }
	source := ID(4)
	a.CFRunLoopSourceCreate = func(_ ID, order int, c *CFRunLoopSourceContext) ID {
		if order != math.MaxInt-1 || c.Perform != 5 {
			test.Fatal("source")
		}
		source++
		return source
	}
	a.CFRunLoopSourceSignal = func(id ID) {
		if len(l.mailbox.pending) == 0 {
			test.Error("signalled before enqueue")
		}
		k.log("signal%d", id)
	}
	a.CFRunLoopWakeUp = func(ID) { k.log("wake") }
	l.Prepare()
	one := l.CreateProxy().(*Proxy)
	two := one.Clone().(*Proxy)
	order(test, k, "register", "observer1/64", "add1/11", "observer2/160", "add2/11", "observer3/160", "add3/11", "add4/12", "add5/12", "wake", "add6/12", "wake")
	l.WillLaunch(func(e t.Event, target *t.EventLoopWindowTarget, flow *t.ControlFlow) {
		k.handle(e, target, flow)
		switch v := e.(type) {
		case t.EventUser:
			if v.Event == 1 {
				l.OpenURLs("scene:openURLContexts:", []string{"https://example.org/"})
			}
		case t.EventOpened:
			if two.SendEvent(2) != nil {
				test.Fatal("nested send")
			}
		}
	})
	l.DidFinishLaunching()
	done := make(chan error)
	go func() { done <- one.SendEvent(1) }()
	if <-done != nil {
		test.Fatal("send")
	}
	one.Close()
	one.Close()
	l.MainEventsCleared()
	order(test, k, "tao.EventNewEvents", "signal5", "wake", "invalidate5", "release5", "tao.EventUser", "tao.EventOpened", "signal6", "wake", "tao.EventUser", "tao.EventMainEventsCleared")
	l.EventsCleared()
	l.Wakeup()
	l.Terminate()
	order(test, k, "tao.EventNewEvents", "tao.EventLoopDestroyed", "invalidate6", "release6", "invalidate1", "release1", "invalidate2", "release2", "invalidate3", "release3", "invalidate4", "release4")
	if two.SendEvent(3) == nil {
		test.Fatal("send after close")
	}
}

func TestNestedSceneOwnershipAndPanic(test *testing.T) {
	l, k := fixture(test)
	k.manifest = true
	var clone t.EventSceneRequested
	var borrowed t.EventSceneRequested
	l.WillLaunch(func(e t.Event, _ *t.EventLoopWindowTarget, _ *t.ControlFlow) {
		switch v := e.(type) {
		case t.EventNewEvents:
			l.ConnectScene(7, 8)
			if k.refs[7] != 1 || k.refs[8] != 1 {
				test.Fatal("queued request is borrowed")
			}
		case t.EventSceneRequested:
			borrowed = v
			saved, ok := v.CloneStatic()
			if !ok {
				test.Fatal("clone")
			}
			clone = saved.(t.EventSceneRequested)
			panic("handler")
		}
	})
	var failure any
	GuardCallback(func() { l.ConnectScene(1, 2) }, func(v any) { failure = v })
	if failure != "handler" || l.state.phase != processingEvents || clone.Scene() != 7 || clone.Options() != 8 || k.refs[7] != 1 || k.refs[8] != 1 {
		test.Fatal("did not restore handler and release request")
	}
	if _, ok := borrowed.CloneStatic(); ok {
		test.Fatal("revived a released event")
	}
	clone.Close()
	clone.Close()
	order(test, k, "+7", "+8", "+7", "+8", "-7", "-8", "-7", "-8")
}

func TestDrawAndSuggestedSize(test *testing.T) {
	l, k := fixture(test)
	l.WillLaunch(k.handle)
	l.DidFinishLaunching()
	w := makeWindow(test, l)
	k.calls = nil
	l.handler = func(e t.Event, target *t.EventLoopWindowTarget, flow *t.ControlFlow) {
		k.handle(e, target, flow)
		switch ev := e.(type) {
		case t.EventRedrawRequested:
			l.Key(3, true)
		case t.EventWindow:
			if dpi, ok := ev.Event.(t.WindowEventScaleFactorChanged); ok {
				dpi.NewInnerSize.Width = 80
			}
		}
	}
	l.Draw(3)
	order(test, k, "tao.EventRedrawRequested", "tao.EventRedrawEventsCleared", "tao.WindowEventFocused")
	if err := w.scaleChanged(2); err != nil {
		test.Fatal(err)
	}
	resize := k.events[len(k.events)-1].(t.EventWindow).Event.(t.WindowEventResized)
	if k.frames[0].Size.Width != 40 || resize.Size.Width != 200 {
		test.Fatal("DPI suggestion overwrote the independent resize")
	}
}

func TestSharedOwners(test *testing.T) {
	l, k := fixture(test)
	l.WillLaunch(k.handle)
	l.DidFinishLaunching()
	wrapper := t.NewEventLoopFromPlatform(l)
	target := wrapper.WindowTarget()
	w, err := t.NewWindow(l, &target)
	if err != nil {
		test.Fatal(err)
	}
	monitor, _ := w.CurrentMonitor()
	modes := monitor.VideoModes()
	if modes[0].Compare(modes[1]) >= 0 {
		test.Fatal("mode order")
	}
	for i := range modes {
		modes[i].Close()
	}
	monitor.Close()
	if err := w.Close(); err != nil {
		test.Fatal(err)
	}
	if k.refs[4] != 0 {
		test.Fatal("temporary screen retained")
	}
	wrapper.Close()
	l.Wakeup()
	l.MainEventsCleared()
	l.EventsCleared()
}

func TestReadyBeforeScene(test *testing.T) {
	l, k := fixture(test)
	l.WillLaunch(k.handle)
	l.DidFinishLaunching()
	w := makeWindow(test, l)
	k.calls = nil
	k.scene = 9
	l.ConnectScene(7, 8)
	order(test, k, "-3")
	if w.SceneIdentifier() != "9" {
		test.Fatal("replaced an existing UIKit assignment")
	}
	l.Terminate()
	if err := t.WrapWindow(w).Close(); err != nil {
		test.Fatal(err)
	}
}

func TestReentrantKeyDuringCreation(test *testing.T) {
	l, k := fixture(test)
	k.scene = 7
	var replacement *Window
	k.onKey = func() { k.onKey = nil; l.Key(3, true) }
	l.WillLaunch(func(e t.Event, target *t.EventLoopWindowTarget, flow *t.ControlFlow) {
		k.handle(e, target, flow)
		if ev, ok := e.(t.EventWindow); ok {
			if key, ok := ev.Event.(t.WindowEventFocused); ok && key.Focused {
				l.windows[3].Close()
				replacement = makeWindow(test, l)
			}
		}
	})
	l.DidFinishLaunching()
	if _, err := l.NewWindow(l, t.WindowAttributes{}, nil); err == nil || replacement == nil || !replacement.live() {
		test.Fatal("outer creation took ownership of the replacement")
	}
}

func TestObserverFailureAndOutOfTurnRequest(test *testing.T) {
	l, k := fixture(test)
	l.api.CFRunLoopGetMain = func() ID { return 9 }
	l.api.CFRunLoopObserverCreate = func(ID, uint, uint8, int, ID, ID) ID {
		if len(l.observers) == 0 {
			return 1
		}
		return 0
	}
	l.api.CFRunLoopAddObserver = func(ID, ID, ID) {}
	l.callbacks.InvalidateObserver = func(ID) { k.log("invalidate") }
	l.api.CFRelease = func(ID) { k.log("release") }
	panics(test, l.Prepare)
	order(test, k, "register", "invalidate", "release")
	l, k = fixture(test)
	l.WillLaunch(k.handle)
	l.ConnectScene(1, 2)
	l.MainEventsCleared()
	l.EventsCleared()
	panics(test, func() { l.ConnectScene(7, 8) })
	if k.refs[7] != 0 || k.refs[8] != 0 || l.state.phase != pollFinished {
		test.Fatal("failed transition leaked a request or changed phase")
	}
}
