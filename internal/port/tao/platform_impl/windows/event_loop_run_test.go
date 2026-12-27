// Tests written for the Go translation; upstream has none for event_loop.rs.

package windows

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao"
)

const (
	loopWindow   HWND   = 0x900
	waitThreadNo uint32 = 77

	wakeupMsg       uint32 = 0xC101
	execMsg         uint32 = 0xC102
	newEventsMsg    uint32 = 0xC103
	waitThreadIDMsg uint32 = 0xC104
	waitUntilMsg    uint32 = 0xC105
	cancelWaitMsg   uint32 = 0xC106
	taskbarMsg      uint32 = 0xC107
)

func goroutineID() string {
	var buf [64]byte
	return strings.Fields(string(buf[:runtime.Stack(buf[:], false)]))[1]
}

// loopFake is a thread with a message queue and windows. The goroutine that installs it
// is that thread.
type loopFake struct {
	fakeUser32
	t     *testing.T
	owner string

	mu      sync.Mutex // the queue and the calls are used from several goroutines
	queue   []MSG
	paint   map[HWND]bool // windows that want a WM_PAINT
	windows map[HWND]func(msg MSG)

	postFails  bool
	until      tao.Instant // the last one sent to the wait thread
	createErr  error
	noAnswer   bool // the wait thread does not say its id
	destroyErr bool // DestroyWindow fails
	// idle runs when there is no message left. If it adds none, WM_QUIT follows.
	idle   func()
	update bool // GetUpdateRect
	raw    *RAWINPUT
	cursor error

	mainThread uint32 // 0 for the one of the owner
	dpiAware   bool
	translated MSG
}

func installLoopFake(t *testing.T) *loopFake {
	t.Helper()
	f := &loopFake{t: t, owner: goroutineID(), paint: map[HWND]bool{}, windows: map[HWND]func(MSG){}}
	oldSys, oldStart := sys, startWaitThread
	sys = f
	startWaitThread = func(func()) { f.record("start wait thread") }
	t.Cleanup(func() { sys, startWaitThread = oldSys, oldStart })
	return f
}

func (f *loopFake) record(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log(format, args...)
}

func (f *loopFake) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fakeUser32.take()
}

func (f *loopFake) post(m MSG) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queue = append(f.queue, m)
}

func (f *loopFake) GetCurrentThreadId() uint32 {
	if goroutineID() == f.owner {
		return 1
	}
	return 2
}
func (f *loopFake) MainThreadId() uint32 {
	if f.mainThread != 0 {
		return f.mainThread
	}
	return 1
}
func (f *loopFake) SetProcessPriorityBoost(disable bool) {
	f.record("SetProcessPriorityBoost(%v) on thread %d", disable, f.GetCurrentThreadId())
}
func (f *loopFake) ThreadEventTargetProc() uintptr { return 0x1234 }
func (f *loopFake) GetInstanceHandle() HINSTANCE   { return 0x400000 }
func (f *loopFake) SetProcessDpiAwarenessContext(uintptr) (bool, bool) {
	f.dpiAware = true
	return true, true
}
func (f *loopFake) GetWindowsBuildVersion() uint32 { return 22621 }
func (f *loopFake) RegisterClassEx(c *WNDCLASSEXW, name []uint16) bool {
	f.record("RegisterClassEx(%s,%#x)", wcharToString(trimNUL(name)), c.LpfnWndProc)
	if c.CbSize != uint32(unsafe.Sizeof(*c)) { // Windows refuses the class
		f.t.Errorf("size %d of the class", c.CbSize)
		return false
	}
	return true
}
func (f *loopFake) CreateWindowEx(ex uint32, class, title []uint16, style uint32, _, _, _, _ int32, _ HWND, _ HMENU, _ HINSTANCE, d *InitData) (HWND, error) {
	f.record("CreateWindowEx(%#x,%s,%#x)", ex, wcharToString(trimNUL(class)), style)
	if f.createErr != nil {
		return 0, f.createErr
	}
	if title != nil || d != nil {
		f.t.Error("the message window has a title or creation data")
	}
	f.windows[loopWindow] = nil
	// Messages of the creation, when the window has no data yet.
	if got := ThreadEventTargetCallback(loopWindow, WM_PAINT, 0, 0); got != 0xDEF {
		f.t.Errorf("result %#x of a message without data", got)
	}
	return loopWindow, nil
}
func (f *loopFake) SetWindowLong(h HWND, index int32, v uint32) {
	f.record("SetWindowLong(%#x,%d,%#x)", h, index, v)
}
func (f *loopFake) DestroyWindow(h HWND) bool {
	f.record("DestroyWindow(%#x)", h)
	if f.destroyErr {
		return false
	}
	if h == loopWindow {
		ThreadEventTargetCallback(h, WM_NCDESTROY, 0, 0)
	}
	delete(f.windows, h)
	f.mu.Lock()
	f.queue = slices.DeleteFunc(f.queue, func(m MSG) bool { return m.Hwnd == h })
	f.mu.Unlock()
	return true
}
func (f *loopFake) UxthemeSetPreferredAppMode(mode int32) { f.record("SetPreferredAppMode(%d)", mode) }
func (f *loopFake) UxthemeRefreshImmersiveColorPolicyState() {
	f.record("RefreshImmersiveColorPolicyState")
}
func (f *loopFake) RegisterRawInputDevices(d []RAWINPUTDEVICE) bool {
	f.record("RegisterRawInputDevices(%+v)", d)
	return true
}
func (f *loopFake) RedrawWindow(h HWND, flags uint32) bool {
	f.record("RedrawWindow(%#x)", h)
	if flags != RDW_INTERNALPAINT {
		f.t.Errorf("RedrawWindow flags %#x", flags)
	}
	f.mu.Lock()
	f.paint[h] = true
	f.mu.Unlock()
	return true
}
func (f *loopFake) GetMessage(msg *MSG, h HWND, lo, hi uint32) bool {
	if lo == waitThreadIDMsg && hi == waitThreadIDMsg {
		f.record("GetMessage(wait thread id)")
		if f.noAnswer {
			return true
		}
		*msg = MSG{Message: waitThreadIDMsg, LParam: uintptr(waitThreadNo)}
		return true
	}
	if h != 0 || lo != 0 || hi != 0 {
		f.t.Errorf("GetMessage(%#x,%d,%d)", h, lo, hi)
	}
	if f.next(msg) {
		return true
	}
	if idle := f.idle; idle != nil {
		idle()
		if f.next(msg) {
			return true
		}
	}
	*msg = MSG{}
	return false
}

// next takes the next message as Windows does: WM_PAINT comes last.
func (f *loopFake) next(msg *MSG) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.queue) > 0 {
		*msg, f.queue = f.queue[0], f.queue[1:]
		return true
	}
	for h := range f.paint {
		delete(f.paint, h)
		*msg = MSG{Hwnd: h, Message: WM_PAINT}
		return true
	}
	return false
}
func (f *loopFake) PeekMessage(msg *MSG, h HWND, lo, hi, remove uint32) bool {
	if remove == PM_REMOVE && h == 0 && lo == 0 && hi == 0 {
		return f.next(msg)
	}
	if remove == PM_NOREMOVE {
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.queue) == 0 {
			return false
		}
		*msg = f.queue[0]
		return true
	}
	f.record("PeekMessage(%#x,%#x-%#x,%#x)", h, lo, hi, remove)
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.paint[h] {
		return false
	}
	delete(f.paint, h)
	*msg = MSG{Hwnd: h, Message: WM_PAINT}
	return true
}
func (f *loopFake) TranslateMessage(m *MSG) { f.translated = *m }
func (f *loopFake) DispatchMessage(m *MSG) {
	if f.translated != *m {
		f.t.Errorf("message %+v is dispatched, but %+v was translated", *m, f.translated)
	}
	if m.Hwnd == loopWindow {
		ThreadEventTargetCallback(m.Hwnd, m.Message, m.WParam, m.LParam)
	} else if proc := f.windows[m.Hwnd]; proc != nil {
		proc(*m)
	}
}
func (f *loopFake) PostMessage(h HWND, msg uint32, w, l uintptr) bool {
	f.record("PostMessage(%#x,%#x)", h, msg)
	if f.postFails {
		return false
	}
	f.post(MSG{Hwnd: h, Message: msg, WParam: w, LParam: l})
	return true
}
func (f *loopFake) PostThreadMessage(id, msg uint32, _, l uintptr) bool {
	f.record("PostThreadMessage(%d,%#x)", id, msg)
	if msg == waitUntilMsg && !f.postFails {
		until, ok := waitUntilInstants.take(l)
		if !ok {
			f.t.Error("no instant")
		}
		f.until = until
	}
	return !f.postFails
}
func (f *loopFake) SendMessage(h HWND, msg uint32, w, l uintptr) {
	f.record("SendMessage(%#x,%#x)", h, msg)
	if proc := f.windows[h]; proc != nil {
		proc(MSG{Hwnd: h, Message: msg, WParam: w, LParam: l})
	}
}
func (f *loopFake) DefWindowProc(_ HWND, msg uint32, _, _ uintptr) uintptr {
	f.record("DefWindowProc(%#x)", msg)
	return 0xDEF
}
func (f *loopFake) ValidateRect(h HWND)     { f.record("ValidateRect(%#x)", h) }
func (f *loopFake) GetUpdateRect(HWND) bool { return f.update }
func (f *loopFake) MapVirtualKey(code, mapType uint32) uint32 {
	if mapType != MAPVK_VK_TO_VSC_EX {
		f.t.Errorf("map type %d", mapType)
	}
	return map[uint32]uint32{0xB3: 0xE022}[code]
}
func (f *loopFake) GetCursorPos() (POINT, error) { return POINT{3, -4}, f.cursor }
func (f *loopFake) GetRawInputData(h uintptr, d *RAWINPUT) uint32 {
	if h == 0 {
		return 0
	}
	if h != 0xAB || f.raw == nil {
		return ^uint32(0)
	}
	*d = *f.raw
	return 48
}

func testAttributes(f *loopFake) PlatformSpecificEventLoopAttributes {
	a := DefaultPlatformSpecificEventLoopAttributes()
	a.ExitProcess = func(code int) { f.record("exit(%d)", code) }
	return a
}

func newLoop(t *testing.T, f *loopFake) *EventLoop {
	t.Helper()
	winVersionOnce, winVersionBuild = sync.Once{}, 0
	l, err := NewEventLoop(testAttributes(f))
	if err != nil {
		t.Fatal(err)
	}
	f.take()
	t.Cleanup(func() {
		if !l.closed {
			f.destroyErr = false
			l.Close()
		}
	})
	return l
}

func TestNewEventLoop(t *testing.T) {
	f := installLoopFake(t)
	winVersionOnce, winVersionBuild = sync.Once{}, 0
	attrs := testAttributes(f)
	light := tao.ThemeLight
	attrs.PreferredTheme = &light
	l, err := NewEventLoop(attrs)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	// The boost comes first: before any message, and on the thread of the loop.
	wantCalls(t, "calls", f.take(),
		"SetProcessPriorityBoost(false) on thread 1",
		"RegisterClassEx(Tao Thread Event Target,0x1234)",
		"CreateWindowEx(0x80800a0,Tao Thread Event Target,0x0)",
		"DefWindowProc(0xf)",
		"SetWindowLong(0x900,-16,0x90000000)",
		"SetPreferredAppMode(1)",
		"RefreshImmersiveColorPolicyState",
		"start wait thread",
		"GetMessage(wait thread id)",
		"RegisterRawInputDevices([{UsUsagePage:1 UsUsage:2 DwFlags:8192 HwndTarget:2304} {UsUsagePage:1 UsUsage:6 DwFlags:8192 HwndTarget:2304}])")
	light = tao.ThemeDark
	if *l.target.preferredTheme.Load() != tao.ThemeLight || l.target.runner.waitThreadID != waitThreadNo {
		t.Error("theme or wait thread")
	}

	for name, tc := range map[string]struct {
		change func(*PlatformSpecificEventLoopAttributes)
		want   error
		calls  int
	}{
		"no exit":          {func(a *PlatformSpecificEventLoopAttributes) { a.ExitProcess = nil }, nil, 0},
		"no window":        {func(*PlatformSpecificEventLoopAttributes) { f.createErr = errFake }, errFake, 3},
		"wait thread mute": {func(*PlatformSpecificEventLoopAttributes) { f.noAnswer = true }, nil, 11},
	} {
		t.Run(name, func(t *testing.T) {
			defer func(owner string) { f.owner = owner }(f.owner)
			f.owner = goroutineID() // t.Run uses another one
			delete(threadMsgTargets, loopWindow)
			f.createErr, f.noAnswer = nil, false
			attrs := testAttributes(f)
			tc.change(&attrs)
			l, err := NewEventLoop(attrs)
			if l != nil || err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("loop %v, error %v", l, err)
			}
			calls := f.take()
			if len(calls) != tc.calls || tc.calls == 11 && calls[9] != "DestroyWindow(0x900)" {
				t.Errorf("calls %q", calls)
			}
		})
	}

	f.createErr, f.noAnswer = nil, false
	other := make(chan error)
	go func() { _, err := NewEventLoop(testAttributes(f)); other <- err }()
	if err := <-other; !errors.Is(err, ErrNotMainThread) {
		t.Errorf("error %v, want ErrNotMainThread", err)
	}
	var backend tao.PlatformEventLoopBackend = EventLoopBackend{}
	if _, err := backend.NewEventLoop(nil); err == nil {
		t.Error("no attributes accepted")
	}
	a := tao.PlatformEventLoopAttributes(testAttributes(f))
	if l, err := backend.NewEventLoop(&a); err != nil || l.WindowTarget() == nil {
		t.Errorf("loop %v, error %v", l, err)
	}
	f.createErr = errFake
	if l, err := backend.NewEventLoop(&a); err == nil || l != nil {
		t.Errorf("loop %v, error %v", l, err)
	}
}

// run runs l and returns the events it gave the handler.
func (f *loopFake) run(l *EventLoop, on func(e string, cf *tao.ControlFlow)) (events []string, code int32) {
	code = l.RunReturn(func(e tao.Event, target *tao.EventLoopWindowTarget, cf *tao.ControlFlow) {
		if target.Platform() != l.WindowTarget() {
			f.t.Error("another window target")
		}
		name := eventName(e)
		events = append(events, name)
		if on != nil {
			on(name, cf)
		}
	})
	return events, code
}

// A loop that is run again leaves the priority boost alone: one call for each loop.
func TestPriorityBoostOnlyOnce(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	for range 2 {
		if events, _ := f.run(l, func(_ string, cf *tao.ControlFlow) { *cf = tao.ControlFlowWait{} }); len(events) == 0 {
			t.Error("the loop did not run")
		}
	}
	for _, call := range f.take() {
		if strings.HasPrefix(call, "SetProcessPriorityBoost") {
			t.Errorf("%s while the loop runs", call)
		}
	}
}

func TestRunOrder(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	proxy := l.CreateProxy()
	turns := 0
	f.idle = func() {
		if turns++; turns == 1 {
			_ = proxy.SendEvent("a")
			_ = proxy.Clone().SendEvent("b")
		}
	}
	events, code := f.run(l, func(_ string, cf *tao.ControlFlow) { *cf = tao.ControlFlowWait{} })
	want := []string{
		"New(Init)", "MainEventsCleared", "RedrawEventsCleared",
		"New(WaitCancelled)", "User(a)", "User(b)", "MainEventsCleared", "RedrawEventsCleared",
		"LoopDestroyed",
	}
	if !slices.Equal(events, want) || code != 0 {
		t.Errorf("code %d, events\n got %v\nwant %v", code, events, want)
	}
	// The loop can run again.
	f.idle = nil
	if events, _ := f.run(l, func(_ string, cf *tao.ControlFlow) { *cf = tao.ControlFlowWait{} }); events[0] != "New(Init)" {
		t.Errorf("second run %v", events)
	}
}

func TestRunExitAndPoll(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	polls := 0
	events, code := f.run(l, func(e string, cf *tao.ControlFlow) {
		if e == "New(Poll)" {
			if polls++; polls == 2 {
				*cf = tao.ControlFlowExitWithCode{Code: 7}
			}
		}
	})
	turn := []string{"MainEventsCleared", "RedrawEventsCleared"}
	want := slices.Concat([]string{"New(Init)"}, turn, []string{"New(Poll)"}, turn, []string{"New(Poll)"}, turn, []string{"LoopDestroyed"})
	if !slices.Equal(events, want) || code != 7 {
		t.Errorf("code %d, events\n got %v\nwant %v", code, events, want)
	}
	f.take()
	f.queue = nil
	l.Run(func(e tao.Event, _ *tao.EventLoopWindowTarget, cf *tao.ControlFlow) {
		*cf = tao.ControlFlowExitWithCode{Code: 5}
	})
	if calls := f.take(); calls[len(calls)-1] != "exit(5)" {
		t.Errorf("ends with %v", calls[len(calls)-1])
	}
}

func TestRunWaitUntil(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	until := f.InstantNow().Add(20 * time.Millisecond)
	f.idle = func() { f.PostMessage(loopWindow, newEventsMsg, 0, 0) } // the wait thread, early
	var reached tao.Instant
	events, _ := f.run(l, func(e string, cf *tao.ControlFlow) {
		switch e {
		case "New(Init)":
			*cf = tao.ControlFlowWaitUntil{Instant: until}
		case "New(ResumeTimeReached)":
			reached = f.InstantNow()
			*cf = tao.ControlFlowExit
		}
	})
	if f.until != until {
		t.Errorf("the wait thread waits %v longer than asked", f.until.Sub(until))
	}
	if reached.Compare(until) < 0 || slices.Contains(events, "New(WaitCancelled)") {
		t.Errorf("resumed %v after the moment, events %v", reached.Sub(until), events)
	}
	calls := f.take()
	set, cancel := slices.Index(calls, "PostThreadMessage(77,0xc105)"), slices.Index(calls, "PostThreadMessage(77,0xc106)")
	if set < 0 || cancel < set {
		t.Errorf("wait thread: %d, %d in %v", set, cancel, calls)
	}
	f.postFails = true
	processControlFlow(&eventLoopRunner{controlFlow: tao.ControlFlowWaitUntil{Instant: until}})
	if len(waitUntilInstants.values) != 0 {
		t.Error("an instant that was not posted stays")
	}
}

// PeekMessageW takes an internal WM_PAINT out of the queue although it was told not to.
func TestNewEventsRestoresAnInternalPaint(t *testing.T) {
	for _, update := range []bool{false, true} {
		f := installLoopFake(t)
		l := newLoop(t, f)
		r := l.target.runner
		r.setEventHandler(func(tao.Event, *tao.ControlFlow) {})
		r.controlFlow = tao.ControlFlowWaitUntil{Instant: f.InstantNow().Add(time.Hour)}
		f.update = update
		f.post(MSG{Hwnd: 0x55, Message: WM_KEYDOWN})
		ThreadEventTargetCallback(loopWindow, newEventsMsg, 0, 0)
		if slices.Contains(f.take(), "RedrawWindow(0x55)") {
			t.Error("painted again for another message")
		}
		f.queue = nil
		f.post(MSG{Hwnd: 0x55, Message: WM_PAINT})
		if got := ThreadEventTargetCallback(loopWindow, newEventsMsg, 0, 0); got != 0 {
			t.Errorf("result %#x", got)
		}
		if got := slices.Contains(f.take(), "RedrawWindow(0x55)"); got == update {
			t.Errorf("update region %v: painted again %v", update, got)
		}
		r.resetRunner()
	}
}

func TestMsgHook(t *testing.T) {
	f := installLoopFake(t)
	attrs := testAttributes(f)
	var seen []uint32
	attrs.MsgHook = func(m *MSG) bool { seen = append(seen, m.Message); return m.Message == wakeupMsg }
	l, err := NewEventLoop(attrs)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_ = l.CreateProxy().SendEvent("kept")
	events, _ := f.run(l, func(_ string, cf *tao.ControlFlow) { *cf = tao.ControlFlowWait{} })
	if slices.Contains(events, "User(kept)") || !slices.Contains(seen, wakeupMsg) || !slices.Contains(seen, WM_PAINT) {
		t.Errorf("seen %#x, events %v", seen, events)
	}
}

func TestRunRaisesPanics(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	_ = l.CreateProxy().SendEvent("bad")
	later := l.Target().Executor()
	got := panicOf(func() {
		f.run(l, func(e string, _ *tao.ControlFlow) {
			if e == "User(bad)" {
				panic(errFake)
			}
		})
	})
	if got != errFake {
		t.Errorf("panic %v, want the original value", got)
	}
	if l.running || !l.target.runner.shouldBuffer() || l.target.runner.runnerState != stateUninitialized {
		t.Error("the runner was not reset")
	}
	// A function that panics does so in the loop, too, and tells who waits for it.
	result := make(chan error, 1)
	go func() { result <- later.ExecuteInThreadAndWait(func() { panic("function") }) }()
	f.waitForQueue(execMsg)
	if got := panicOf(func() { f.run(l, nil) }); got != "function" {
		t.Errorf("panic %v", got)
	}
	if err := <-result; !errors.Is(err, ErrFunctionPanicked) {
		t.Errorf("error %v", err)
	}
	if got := panicOf(func() { f.run(l, func(string, *tao.ControlFlow) { f.run(l, nil) }) }); got == nil {
		t.Error("a run inside a run was accepted")
	}
}

// waitForQueue waits until another goroutine has posted msg.
func (f *loopFake) waitForQueue(msg uint32) {
	for {
		f.mu.Lock()
		found := slices.ContainsFunc(f.queue, func(m MSG) bool { return m.Message == msg })
		f.mu.Unlock()
		if found {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func TestExecutor(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	e := l.Target().Executor()
	ran := 0
	if err := e.ExecuteInThread(func() { ran++ }); err != nil || ran != 1 {
		t.Errorf("own thread: %v, ran %d", err, ran)
	}
	if err := e.ExecuteInThreadAndWait(func() { ran++ }); err != nil || ran != 2 {
		t.Errorf("own thread, waiting: %v, ran %d", err, ran)
	}
	wantCalls(t, "own thread", f.take())

	// From another thread the function is posted, and only waiting waits for it.
	other := func(fn func() error) error {
		c := make(chan error, 1)
		go func() { c <- fn() }()
		return <-c
	}
	if err := other(func() error { return e.ExecuteInThread(func() { ran++ }) }); err != nil || ran != 2 {
		t.Errorf("posted: %v, ran %d", err, ran)
	}
	waited := make(chan error, 1)
	go func() { waited <- e.ExecuteInThreadAndWait(func() { ran += 10 }) }()
	for len(l.target.thread.pending()) < 2 {
		time.Sleep(time.Millisecond)
	}
	// Another process can send the message, too, with any number.
	f.post(MSG{Hwnd: loopWindow, Message: execMsg, WParam: 12345})
	f.run(l, func(_ string, cf *tao.ControlFlow) { *cf = tao.ControlFlowWait{} })
	if err := <-waited; err != nil || ran != 13 {
		t.Errorf("waited: %v, ran %d, want 13", err, ran)
	}

	f.postFails = true
	for _, fn := range []func() error{
		func() error { return e.ExecuteInThread(func() { ran = -1 }) },
		func() error { return e.ExecuteInThreadAndWait(func() { ran = -1 }) },
	} {
		if err := other(fn); !errors.Is(err, ErrMessageQueueFull) || errors.Is(err, ErrThreadGone) {
			t.Errorf("queue full: %v", err)
		}
	}
	f.postFails = false
	if n := len(l.target.thread.pending()); n != 0 {
		t.Errorf("%d functions left", n)
	}

	// Close ends the wait. What was queued never runs.
	_ = other(func() error { return e.ExecuteInThread(func() { ran = -1 }) })
	go func() { waited <- e.ExecuteInThreadAndWait(func() { ran = -1 }) }()
	for len(l.target.thread.pending()) < 2 {
		time.Sleep(time.Millisecond)
	}
	_ = l.CreateProxy().SendEvent("lost")
	l.Close()
	if err := <-waited; !errors.Is(err, ErrThreadGone) || ran != 13 {
		t.Errorf("closed while waiting: %v, ran %d", err, ran)
	}
	f.take()
	for _, fn := range []func() error{
		func() error { return e.ExecuteInThread(func() { ran = -1 }) },
		func() error { return e.ExecuteInThreadAndWait(func() { ran = -1 }) },
		func() error { return l.CreateProxy().SendEvent(4) },
	} {
		err := other(fn)
		var closed tao.EventLoopClosed
		if !errors.Is(err, ErrThreadGone) && !(errors.As(err, &closed) && closed.Event == 4) {
			t.Errorf("after the close: %v", err)
		}
	}
	// The handle can belong to another window now.
	wantCalls(t, "after the close", f.take())
}

func (t *threadTarget) pending() map[uintptr]*queuedFunction {
	t.mu.Lock()
	defer t.mu.Unlock()
	m := map[uintptr]*queuedFunction{}
	for k, v := range t.functions {
		m[k] = v
	}
	return m
}

func TestExecutorAgainstClose(t *testing.T) {
	for range 100 {
		f := installLoopFake(t)
		l := newLoop(t, f)
		e := l.Target().Executor()
		var ran, refused atomic.Int32
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				if err := e.ExecuteInThreadAndWait(func() { ran.Add(1) }); err != nil {
					refused.Add(1)
				}
			})
		}
		f.run(l, func(_ string, cf *tao.ControlFlow) { *cf = tao.ControlFlowWait{} })
		l.Close()
		wg.Wait()
		if ran.Load()+refused.Load() != 4 {
			t.Fatalf("ran %d, refused %d", ran.Load(), refused.Load())
		}
	}
}

func TestUserEvents(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	p := l.CreateProxy()
	f.postFails = true
	var closed tao.EventLoopClosed
	if err := p.SendEvent("x"); !errors.As(err, &closed) || closed.Event != "x" {
		t.Errorf("error %v", err)
	}
	f.postFails = false
	// The refused event does not come with the next wake-up either.
	// A wake-up without an event, as another process can send it, does not block.
	f.post(MSG{Hwnd: loopWindow, Message: wakeupMsg})
	_ = p.SendEvent(nil)
	events, _ := f.run(l, func(_ string, cf *tao.ControlFlow) { *cf = tao.ControlFlowWait{} })
	if got := slices.DeleteFunc(events, func(e string) bool { return !strings.HasPrefix(e, "User") }); !slices.Equal(got, []string{"User(<nil>)"}) {
		t.Errorf("events %v", got)
	}
}

func TestCloseDuringARun(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	f.run(l, func(e string, cf *tao.ControlFlow) {
		*cf = tao.ControlFlowExit
		l.Close()
		if l.closed {
			t.Error("closed under the run")
		}
	})
	if calls := f.take(); !l.closed || !slices.Contains(calls, "DestroyWindow(0x900)") {
		t.Errorf("not closed after the run: %v", calls)
	}
	l.Close()
	wantCalls(t, "second close", f.take())
	if panicOf(func() { f.run(l, nil) }) == nil {
		t.Error("a closed loop runs")
	}
	if len(threadMsgTargets) != 0 {
		t.Error("the data of the message window stays")
	}
	l = newLoop(t, f)
	for _, use := range []func(){l.Close, func() { l.RunReturn(nil) }} {
		c := make(chan any)
		go func() { c <- panicOf(use) }()
		if <-c == nil {
			t.Error("used on another thread")
		}
	}
	// Whoever waits is released even if the window cannot be destroyed.
	f.destroyErr = true
	l.Close()
	if !l.target.thread.closed || len(threadMsgTargets) != 0 {
		t.Errorf("closed %v, data of %d windows", l.target.thread.closed, len(threadMsgTargets))
	}

	// WM_NCDESTROY is skipped while a panic is waiting, here from a wake-up that came
	// after the run.
	f.destroyErr = false
	l = newLoop(t, f)
	f.run(l, func(_ string, cf *tao.ControlFlow) { *cf = tao.ControlFlowExit })
	ThreadEventTargetCallback(loopWindow, newEventsMsg, 0, 0)
	if l.target.runner.panicError == nil {
		t.Fatal("no panic is waiting")
	}
	l.Close()
	if !l.target.thread.closed || len(threadMsgTargets) != 0 {
		t.Errorf("closed %v, data of %d windows", l.target.thread.closed, len(threadMsgTargets))
	}
	// The handle can belong to the next event loop by then. Its data goes with its
	// WM_NCDESTROY, whoever destroyed the window.
	next := newLoop(t, f)
	defer func() {
		ThreadEventTargetCallback(loopWindow, WM_NCDESTROY, 0, 0)
		if len(threadMsgTargets) != 0 || !next.target.thread.closed {
			t.Error("the data of a destroyed window stays")
		}
		next.Close()
	}()
	removeEventTargetWindowData(l.target.thread)
	if threadMsgTargets[loopWindow] == nil {
		t.Error("the data of another event loop is gone")
	}
}

// A function that arrives while a panic is waiting does not run, and whoever waits for it
// is told, in the pump and in a modal loop.
func TestFunctionsSkippedByAPanic(t *testing.T) {
	for _, modal := range []bool{false, true} {
		t.Run(fmt.Sprintf("modal %v", modal), func(t *testing.T) {
			f := installLoopFake(t)
			l := newLoop(t, f)
			if modal {
				_ = l.CreateProxy().SendEvent("bad")
			}
			e := l.Target().Executor()
			ran := false
			result := make(chan error, 1)
			go func() { result <- e.ExecuteInThreadAndWait(func() { ran = true }) }()
			f.waitForQueue(execMsg)
			if modal {
				// The loop of DefWindowProc dispatches both messages before it returns.
				f.windows[0x77] = func(MSG) {
					var m MSG
					for range 2 {
						f.next(&m)
						f.TranslateMessage(&m)
						f.DispatchMessage(&m)
					}
				}
				f.mu.Lock()
				f.queue = append([]MSG{{Hwnd: 0x77, Message: 0xA1}}, f.queue...)
				f.mu.Unlock()
			}
			if p := panicOf(func() {
				f.run(l, func(e string, _ *tao.ControlFlow) {
					if !modal && e == "New(Init)" || e == "User(bad)" {
						panic("app")
					}
				})
			}); p != "app" {
				t.Errorf("panic %v", p)
			}
			// The function has been reported already, without a second run.
			select {
			case err := <-result:
				if !errors.Is(err, ErrFunctionPanicked) || ran {
					t.Errorf("error %v, ran %v", err, ran)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("still waiting")
			}
			// Only the message of a function can take one.
			if err := l.target.thread.postFunction(&queuedFunction{run: func() {}}); err != nil {
				t.Fatal(err)
			}
			id := l.target.thread.nextID
			l.target.runner.panicError = &panicError{"waiting"}
			ThreadEventTargetCallback(loopWindow, wakeupMsg, id, 0)
			if len(l.target.thread.pending()) != 1 {
				t.Error("taken by another message")
			}
			ThreadEventTargetCallback(loopWindow, execMsg, id+1, 0)
			ThreadEventTargetCallback(loopWindow, execMsg, id, 0)
			if len(l.target.thread.pending()) != 0 {
				t.Error("a skipped function stays")
			}
			l.target.runner.takePanicError()
		})
	}
}

// A panic of LoopDestroyed comes after the last message and is not raised, as upstream.
func TestPanicInLoopDestroyed(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	events, code := f.run(l, func(e string, cf *tao.ControlFlow) {
		*cf = tao.ControlFlowExitWithCode{Code: 3}
		if e == "LoopDestroyed" {
			panic("late")
		}
	})
	if code != 3 || events[len(events)-1] != "LoopDestroyed" || l.target.runner.panicError != nil {
		t.Errorf("code %d, events %v", code, events)
	}
}

func TestEndSession(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	events := []string{}
	r := l.target.runner
	r.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) { events = append(events, eventName(e)) })
	r.runnerState = stateIdle
	if got := ThreadEventTargetCallback(loopWindow, WM_ENDSESSION, 0, 0); got != 0 || len(events) != 0 {
		t.Errorf("cancelled shutdown: %d, %v", got, events)
	}
	// Only TRUE itself counts, as upstream.
	if ThreadEventTargetCallback(loopWindow, WM_ENDSESSION, 2, 0); len(events) != 0 {
		t.Errorf("wParam 2: %v", events)
	}
	wantCalls(t, "cancelled", f.take())
	if got := ThreadEventTargetCallback(loopWindow, WM_ENDSESSION, 1, 0); got != 0 {
		t.Errorf("result %d", got)
	}
	wantEvents(t, "shutdown", &events, "LoopDestroyed")
	wantCalls(t, "shutdown", f.take(), "exit(0)")
	r.resetRunner()

	// In a nested message loop the handler is busy: the process ends without the event.
	r.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) {
		events = append(events, eventName(e))
		ThreadEventTargetCallback(loopWindow, WM_ENDSESSION, 1, 0)
	})
	r.runnerState = stateHandlingMainEvents
	r.sendEvent(user(1))
	wantEvents(t, "nested shutdown", &events, "User(1)")
	if !slices.Contains(f.take(), "exit(0)") {
		t.Error("the process goes on")
	}
	r.resetRunner()
}

func TestPaintOfTheMessageWindow(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	r := l.target.runner
	paint := func() uintptr { return ThreadEventTargetCallback(loopWindow, WM_PAINT, 0, 0) }
	r.runnerState = stateIdle
	paint()
	wantCalls(t, "idle", f.take(), "ValidateRect(0x900)", "DefWindowProc(0xf)")

	var nested uintptr
	r.setEventHandler(func(e tao.Event, _ *tao.ControlFlow) {
		if eventName(e) == "User(1)" {
			f.take()
			nested = paint()
			wantCalls(t, "nested", f.take(), "ValidateRect(0x900)", "RedrawWindow(0x900)", "DefWindowProc(0xf)")
		}
	})
	r.sendEvent(user(1))
	if nested != 0xDEF {
		t.Errorf("result %#x", nested)
	}
	r.controlFlow = tao.ControlFlowPoll{}
	paint()
	wantCalls(t, "end of a turn", f.take(), "ValidateRect(0x900)", "PostMessage(0x900,0xc103)", "DefWindowProc(0xf)")
	r.runnerState = stateHandlingRedrawEvents
	if got := paint(); got != ^uintptr(0) || r.takePanicError() == nil {
		t.Errorf("result %#x of a second flush", got)
	}
	r.resetRunner()
}

func TestFlushPaintMessages(t *testing.T) {
	f := installLoopFake(t)
	r, got := newTestRunner(nil)
	for h := HWND(1); h <= 3; h++ {
		r.registerWindow(h, nil)
		f.windows[h] = func(m MSG) {
			// The window procedure of a window that flushes nothing itself.
			if flushPaintMessages(m.Hwnd, r) {
				t.Error("flushed twice")
			}
			r.sendEvent(tao.EventRedrawRequested{WindowId: rootWindowID(m.Hwnd)})
		}
	}
	f.paint[1], f.paint[2] = true, true // 3 has nothing to paint
	r.runnerState = stateHandlingMainEvents
	if !flushPaintMessages(1, r) {
		t.Error("not flushed")
	}
	wantEvents(t, "events", got, "MainEventsCleared", "Redraw(0x2)")
	calls := f.take()
	slices.Sort(calls)
	wantCalls(t, "calls", calls, "PeekMessage(0x2,0xf-0xf,0x200001)", "PeekMessage(0x3,0xf-0xf,0x200001)")

	f.paint = map[HWND]bool{1: true, 2: true, 3: true}
	r.runnerState = stateHandlingMainEvents
	flushPaintMessages(0, r)
	slices.Sort(*got)
	wantEvents(t, "all of them", got, "MainEventsCleared", "Redraw(0x1)", "Redraw(0x2)", "Redraw(0x3)")
}

func TestWindowTarget(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	target := l.Target()
	seen := 0
	f.windows[0x10] = func(MSG) { seen++ }
	target.runner.registerWindow(0x10, nil)
	dark := tao.ThemeDark
	target.SetTheme(&dark)
	dark = tao.ThemeLight
	if got := target.preferredTheme.Load(); got == nil || *got != tao.ThemeDark || seen != 1 {
		t.Errorf("theme %v, %d windows told", got, seen)
	}
	wantCalls(t, "theme", f.take(), "SendMessage(0x10,0xc055)")
	target.SetTheme(nil)
	if target.preferredTheme.Load() != nil {
		t.Error("theme not reset")
	}
	f.take()
	target.SetDeviceEventFilter(tao.DeviceEventFilterAlways)
	target.SetDeviceEventFilter(tao.DeviceEventFilterNever)
	wantCalls(t, "filter", f.take(),
		"RegisterRawInputDevices([{UsUsagePage:1 UsUsage:2 DwFlags:1 HwndTarget:0} {UsUsagePage:1 UsUsage:6 DwFlags:1 HwndTarget:0}])",
		"RegisterRawInputDevices([{UsUsagePage:1 UsUsage:2 DwFlags:8448 HwndTarget:2304} {UsUsagePage:1 UsUsage:6 DwFlags:8448 HwndTarget:2304}])")
	if pos, err := target.CursorPosition(); err != nil || pos.X != 3 || pos.Y != -4 {
		t.Errorf("cursor %v, %v", pos, err)
	}
	f.cursor = errFake
	if _, err := target.CursorPosition(); !errors.Is(err, errFake) {
		t.Errorf("cursor error %v", err)
	}
	target.SetProgressBar(tao.ProgressBarState{})
	w := installW1Fake(t)
	if n := len(target.AvailableMonitors()); n != len(w.list) {
		t.Errorf("%d monitors", n)
	}
	if m, ok := target.PrimaryMonitor(); !ok || m.Size().Width != 1920 {
		t.Errorf("primary %v", m)
	}
	if m, ok := target.MonitorFromPoint(1, 1); !ok || m.Size().Width != 1920 {
		t.Errorf("monitor %v", m)
	}
	w.primary = 0
	if _, ok := target.MonitorFromPoint(1, 1); ok {
		t.Error("a monitor where there is none")
	}
	sys = f
}

// waitFake is the wait thread's side.
type waitFake struct {
	fakeUser32
	t      *testing.T
	script []func(msg *MSG) bool // for GetMessage, then WM_QUIT
	peek   []MSG                 // for PeekMessage
	waits  []uint32              // results of MsgWaitForMultipleObjectsEx

	translated MSG
}

// waitNow is the time of waitFake.
var waitNow = tao.Instant{}.Add(1000 * time.Hour)

func (f *waitFake) InstantNow() tao.Instant    { return waitNow }
func (f *waitFake) GetCurrentThreadId() uint32 { return 5 }
func (f *waitFake) GetMessage(msg *MSG, _ HWND, _, _ uint32) bool {
	f.log("GetMessage")
	if len(f.script) == 0 {
		return false
	}
	next := f.script[0]
	f.script = f.script[1:]
	return next(msg)
}
func (f *waitFake) PeekMessage(msg *MSG, _ HWND, _, _, remove uint32) bool {
	f.log("PeekMessage(%d)", remove)
	if len(f.peek) == 0 || remove == PM_NOREMOVE {
		return false
	}
	*msg, f.peek = f.peek[0], f.peek[1:]
	return true
}
func (f *waitFake) TranslateMessage(m *MSG) { f.translated = *m }
func (f *waitFake) DispatchMessage(m *MSG) {
	if f.translated != *m {
		f.t.Errorf("message %+v is dispatched, but %+v was translated", *m, f.translated)
	}
	f.log("Dispatch(%#x)", m.Message)
}
func (f *waitFake) PostThreadMessage(id, msg uint32, w, l uintptr) bool {
	f.log("PostThreadMessage(%d,%#x,%d,%d)", id, msg, w, l)
	return true
}
func (f *waitFake) PostMessage(h HWND, msg uint32, _, _ uintptr) bool {
	f.log("PostMessage(%#x,%#x)", h, msg)
	return true
}
func (f *waitFake) MsgWaitForMultipleObjectsEx(ms, mask, flags uint32) uint32 {
	f.log("MsgWait(%d,%#x,%d)", ms, mask, flags)
	r := f.waits[0]
	f.waits = f.waits[1:]
	return r
}

func TestWaitThread(t *testing.T) {
	const start = "PostThreadMessage(9,0xc104,0,5)"
	const wake = "PostMessage(0x900,0xc103)"
	hour := "MsgWait(3599999,0x4bf,4)" // 1 ms less, for the loop to wait precisely
	until := func(d time.Duration) func(*MSG) bool {
		return func(m *MSG) bool {
			*m = MSG{Message: waitUntilMsg, LParam: waitUntilInstants.put(waitNow.Add(d))}
			return true
		}
	}
	for name, tc := range map[string]struct {
		script []func(*MSG) bool
		peek   []MSG
		waits  []uint32
		want   []string
	}{
		"the time comes": {
			[]func(*MSG) bool{until(time.Hour)}, nil, []uint32{WAIT_TIMEOUT},
			[]string{start, "GetMessage", "Dispatch(0xc105)", hour, wake, "GetMessage"},
		},
		"it is now": {
			[]func(*MSG) bool{until(0)}, nil, nil,
			[]string{start, "GetMessage", "Dispatch(0xc105)", wake, "GetMessage"},
		},
		"less than 1 ms": {
			[]func(*MSG) bool{until(1)}, nil, []uint32{WAIT_TIMEOUT},
			[]string{start, "GetMessage", "Dispatch(0xc105)", "MsgWait(0,0x4bf,4)", wake, "GetMessage"},
		},
		"it is past": {
			[]func(*MSG) bool{until(-time.Second)}, nil, nil,
			[]string{start, "GetMessage", "Dispatch(0xc105)", wake, "GetMessage"},
		},
		"woken without a message, then cancelled": {
			[]func(*MSG) bool{until(time.Hour)}, []MSG{{}, {Message: cancelWaitMsg}}, []uint32{0, 0},
			[]string{start, "GetMessage", "Dispatch(0xc105)", hour, "PeekMessage(1)", "Dispatch(0x0)", hour, "PeekMessage(1)", "Dispatch(0xc106)", "GetMessage"},
		},
		"an unknown number": {
			[]func(*MSG) bool{func(m *MSG) bool { *m = MSG{Message: waitUntilMsg, LParam: 1 << 30}; return true }}, nil, nil,
			[]string{start, "GetMessage", "Dispatch(0xc105)", "GetMessage"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := &waitFake{t: t, script: tc.script, peek: tc.peek, waits: tc.waits}
			old := sys
			sys = f
			defer func() { sys = old }()
			waitThread(9, loopWindow)
			// The queue is there before the event loop learns where to send messages.
			wantCalls(t, "calls", f.take(), append([]string{"PeekMessage(0)"}, tc.want...)...)
			if len(waitUntilInstants.values) != 0 {
				t.Error("instants left")
			}
		})
	}
	done := make(chan bool)
	startWaitThread(func() { close(done) })
	<-done
}

func TestDur2timeout(t *testing.T) {
	for d, want := range map[time.Duration]uint32{
		0: 0, 1: 1, time.Millisecond: 1, time.Millisecond + 1: 2, time.Second: 1000,
		(1<<32 - 1) * time.Millisecond: 1<<32 - 1, 1 << 32 * time.Millisecond: INFINITE, 1<<63 - 1: INFINITE,
	} {
		if got := dur2timeout(d); got != want {
			t.Errorf("%v: %d, want %d", d, got, want)
		}
	}
}

func TestThreadOfTheEventLoop(t *testing.T) {
	f := installLoopFake(t)
	f.mainThread = 9
	attrs := testAttributes(f)
	if _, err := NewEventLoop(attrs); !errors.Is(err, ErrNotMainThread) {
		t.Errorf("error %v", err)
	}
	attrs.AnyThread = true
	for _, aware := range []bool{false, true} {
		dpiAwarenessOnce = sync.Once{}
		attrs.DpiAware = aware
		l, err := NewEventLoop(attrs)
		if err != nil {
			t.Fatal(err)
		}
		l.Close()
		if f.dpiAware != aware {
			t.Errorf("DPI aware %v, want %v", f.dpiAware, aware)
		}
	}
}

// The run ends at the end of the turn, not in the middle of it.
func TestExitWaitsForTheEndOfTheTurn(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	proxy := l.CreateProxy()
	_ = proxy.SendEvent("a")
	_ = proxy.SendEvent("b")
	events, _ := f.run(l, func(e string, cf *tao.ControlFlow) {
		if e == "User(a)" {
			*cf = tao.ControlFlowExit
		}
	})
	want := []string{"New(Init)", "User(a)", "User(b)", "MainEventsCleared", "RedrawEventsCleared", "LoopDestroyed"}
	if !slices.Equal(events, want) {
		t.Errorf("events\n got %v\nwant %v", events, want)
	}
}

// Every message asks for the WM_PAINT that ends the turn.
func TestMessagesAskForThePaint(t *testing.T) {
	f := installLoopFake(t)
	f.raw = &RAWINPUT{Header: RAWINPUTHEADER{DwType: 9}}
	l := newLoop(t, f)
	r := l.target.runner
	r.setEventHandler(func(tao.Event, *tao.ControlFlow) {})
	r.runnerState = stateHandlingMainEvents
	for _, m := range []MSG{
		{Message: WM_INPUT_DEVICE_CHANGE, WParam: uintptr(GIDC_ARRIVAL)},
		{Message: WM_INPUT, LParam: 0xAB},
		{Message: wakeupMsg},
		{Message: execMsg},
		{Message: newEventsMsg},
		{Message: WM_NCDESTROY},
	} {
		f.take()
		ThreadEventTargetCallback(loopWindow, m.Message, m.WParam, m.LParam)
		if calls := f.take(); !slices.Contains(calls, "RedrawWindow(0x900)") {
			t.Errorf("message %#x: calls %v", m.Message, calls)
		}
	}
	// The last one ends the window for the other threads, too.
	if err := l.CreateProxy().SendEvent("late"); err == nil {
		t.Error("an event for a window that is gone")
	}
	if _, ok := getRawInputData(0); ok {
		t.Error("raw input without data")
	}
}

func TestValueTable(t *testing.T) {
	var table valueTable[string]
	a, b := table.put("a"), table.put("b")
	if a == b || a == 0 || b == 0 {
		t.Errorf("numbers %d and %d", a, b)
	}
	for id, want := range map[uintptr]string{a: "a", b: "b"} {
		if got, ok := table.take(id); !ok || got != want {
			t.Errorf("value %q %v, want %q", got, ok, want)
		}
		if _, ok := table.take(id); ok {
			t.Error("a value twice")
		}
	}
}

func TestUnknownMessage(t *testing.T) {
	f := installLoopFake(t)
	newLoop(t, f)
	if got := ThreadEventTargetCallback(loopWindow, 0x1111, 0, 0); got != 0xDEF {
		t.Errorf("result %#x", got)
	}
	wantCalls(t, "calls", f.take(), "DefWindowProc(0x1111)")
}

func TestExitWhenNestedLoopConsumesInternalPaint(t *testing.T) {
	f := installLoopFake(t)
	l := newLoop(t, f)
	proxy := l.CreateProxy()
	_ = proxy.SendEvent("exit")
	const other HWND = 0x123
	f.windows[other] = func(MSG) {
		// A nested pump can consume RDW_INTERNALPAINT even on a non-removing peek.
		f.mu.Lock()
		delete(f.paint, loopWindow)
		f.mu.Unlock()
	}
	f.post(MSG{Hwnd: other, Message: WM_USER})
	f.idle = func() { t.Error("blocked waiting for a paint after exit") }
	events, code := f.run(l, func(e string, cf *tao.ControlFlow) {
		if e == "User(exit)" {
			*cf = tao.ControlFlowExitWithCode{Code: 17}
		}
	})
	want := []string{"New(Init)", "User(exit)", "MainEventsCleared", "RedrawEventsCleared", "LoopDestroyed"}
	if code != 17 || !slices.Equal(events, want) {
		t.Errorf("code %d, events %v", code, events)
	}
}
