// Tests of the event loop with the real functions of Windows. The only window is the
// hidden one for the messages of the thread: nothing appears on the screen, and no input
// is sent.

package windows

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao"
)

// nativeSys is user32 and notes when the event loop begins to wait for the exact moment
// of a WaitUntil: just before that it tells the wait thread to stop.
//
// In a window station without a screen, like that of a service or of ssh, no window is
// visible and Windows sends no WM_PAINT. There nativeSys makes the one that ends a turn.
type nativeSys struct {
	user32
	waiting atomic.Pointer[tao.Instant]

	loopThread uint32
	// Only the thread of the event loop uses these.
	noScreen bool
	paint    HWND // wants a WM_PAINT
	painted  int  // WM_PAINT messages that Windows has made
}

func (n *nativeSys) RedrawWindow(hwnd HWND, flags uint32) bool {
	n.paint = hwnd
	return n.user32.RedrawWindow(hwnd, flags)
}

func (n *nativeSys) GetMessage(msg *MSG, hwnd HWND, msgMin, msgMax uint32) bool {
	if n.GetCurrentThreadId() == n.loopThread && n.noScreen && n.paint != 0 &&
		!n.PeekMessage(msg, 0, 0, 0, PM_NOREMOVE) {
		*msg = MSG{Hwnd: n.paint, Message: WM_PAINT}
		n.paint = 0
		return true
	}
	return n.user32.GetMessage(msg, hwnd, msgMin, msgMax)
}

// Count real paints at the common dispatch point. The running loop uses
// GetMessage, but once exit was requested it drains with PeekMessage.
// A peek without removal or a synthetic paint must not satisfy this check.
func (n *nativeSys) DispatchMessage(msg *MSG) {
	if msg.Message == WM_PAINT && n.GetCurrentThreadId() == n.loopThread && !n.noScreen {
		n.painted++
	}
	n.user32.DispatchMessage(msg)
}

func (n *nativeSys) PostThreadMessage(threadID, msg uint32, wParam, lParam uintptr) bool {
	if msg == cancelWaitUntilMsgID() {
		now := n.InstantNow()
		n.waiting.Store(&now)
	}
	return n.user32.PostThreadMessage(threadID, msg, wParam, lParam)
}

// withNativeLoop runs f with a real event loop, on a thread of its own that ends with it.
func withNativeLoop(t *testing.T, f func(n *nativeSys, l *EventLoop)) {
	t.Helper()
	// Other tests give these messages numbers of their own.
	ids := []*func() uint32{&userEventMsgID, &execMsgID, &processNewEventsMsgID, &sendWaitThreadIDMsgID, &waitUntilMsgID, &cancelWaitUntilMsgID}
	names := []string{"Tao::WakeupMsg", "Tao::ExecMsg", "Tao::ProcessNewEvents", "Tao::SendWaitThreadId", "Tao::WaitUntil", "Tao::CancelWaitUntil"}
	oldSys, oldStart := sys, startWaitThread
	n := &nativeSys{}
	sys = n
	winVersionOnce, winVersionBuild = sync.Once{}, 0
	for i, id := range ids {
		old := *id
		*id = registeredMessage(names[i])
		defer func() { *id = old }()
	}
	waitThreadEnded := make(chan struct{})
	startWaitThread = func(f func()) {
		oldStart(func() {
			defer close(waitThreadEnded)
			f()
		})
	}
	defer func() {
		sys, startWaitThread = oldSys, oldStart
		winVersionOnce, winVersionBuild = sync.Once{}, 0
	}()

	done, created := make(chan struct{}), true
	oldStart(func() {
		defer close(done)
		n.loopThread = n.GetCurrentThreadId()
		l, err := NewEventLoop(PlatformSpecificEventLoopAttributes{
			AnyThread:   true,
			ExitProcess: func(code int) { t.Errorf("the process would end with %d", code) },
		})
		if err != nil {
			t.Errorf("no event loop: %v", err)
			created = false
			return
		}
		defer func() {
			waitThreadID := l.target.runner.waitThreadID
			l.Close()
			// Nothing of OLE is left on this thread, which ends now. 1 is the apartment of other threads.
			var kind, qualifier int32
			r, _, _ := ole32DLL.NewProc("CoGetApartmentType").Call(uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&qualifier)))
			if int32(r) >= 0 && kind != 1 {
				t.Errorf("the thread ends with an apartment of the type %d", kind)
			}
			// The wait thread must not see the sys of the next test.
			const WM_QUIT = 0x0012
			for _, msg := range []uint32{cancelWaitUntilMsgID(), WM_QUIT} {
				if !n.user32.PostThreadMessage(waitThreadID, msg, 0, 0) {
					t.Errorf("message %#x to the wait thread failed", msg)
				}
			}
		}()
		if !n.IsWindowVisible(l.target.thread.hwnd) {
			// On the desktop of a CI runner the window has to be visible, or a missing
			// WS_VISIBLE would go unnoticed.
			if os.Getenv("GOURI_GUI_TESTS") == "1" {
				t.Error("the message window is not visible on a desktop")
			}
			n.noScreen = true
			t.Log("no screen: the test makes the WM_PAINT messages")
		}
		f(n, l)
		if !n.noScreen && n.painted == 0 {
			t.Error("Windows has sent no WM_PAINT")
		}
	})
	for _, c := range []chan struct{}{done, waitThreadEnded} {
		if c == waitThreadEnded && !created {
			break
		}
		select {
		case <-c:
		case <-time.After(2 * time.Minute):
			t.Fatal("the event loop or its wait thread hangs")
		}
	}
}

// runNative runs l, which waits after each turn unless the handler says otherwise.
func runNative(l *EventLoop, handler func(e tao.Event, cf *tao.ControlFlow)) int32 {
	return l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, cf *tao.ControlFlow) {
		if _, ok := e.(tao.EventNewEvents); ok {
			if _, polling := (*cf).(tao.ControlFlowPoll); polling {
				*cf = tao.ControlFlowWait{}
			}
		}
		handler(e, cf)
	})
}

// The Go runtime has switched the priority boost of the process off. An event loop
// switches it on again.
func TestNativePriorityBoost(t *testing.T) {
	disabled := func() bool {
		process, _, _ := procGetCurrentProcess.Call()
		var value int32
		if r, _, err := kernel32DLL.NewProc("GetProcessPriorityBoost").Call(process, uintptr(unsafe.Pointer(&value))); r == 0 {
			t.Fatal(err)
		}
		return value != 0
	}
	user32{}.SetProcessPriorityBoost(true) // an earlier test had a loop
	if !disabled() {
		t.Fatal("the priority boost is on")
	}
	withNativeLoop(t, func(n *nativeSys, l *EventLoop) {
		if disabled() {
			t.Error("the priority boost is off")
		}
		runNative(l, func(_ tao.Event, cf *tao.ControlFlow) {
			if n.painted > 0 || n.noScreen {
				*cf = tao.ControlFlowExit
			}
		})
	})
}

// A panic does not cross DispatchMessageW, and is raised again by RunReturn with its
// value. The event loop can run again.
func TestNativePanicInTheCallback(t *testing.T) {
	withNativeLoop(t, func(_ *nativeSys, l *EventLoop) {
		proxy, executor := l.CreateProxy(), l.Target().Executor()
		for i := range 3 {
			_ = proxy.SendEvent("bad")
			if p := panicOf(func() {
				runNative(l, func(e tao.Event, _ *tao.ControlFlow) {
					if eventName(e) == "User(bad)" {
						panic(errFake)
					}
				})
			}); p != errFake {
				t.Errorf("run %d: panic %v, want the value of the handler", i, p)
			}

			// A function that panics is reported to its caller, too.
			result := make(chan error, 1)
			go func() { result <- executor.ExecuteInThreadAndWait(func() { panic("function") }) }()
			if p := panicOf(func() { runNative(l, func(tao.Event, *tao.ControlFlow) {}) }); p != "function" {
				t.Errorf("run %d: panic %v", i, p)
			}
			if err := <-result; !errors.Is(err, ErrFunctionPanicked) {
				t.Errorf("run %d: error %v", i, err)
			}

			// In a message loop inside the handler's thread, like that of a dialog, a
			// function after the panic is skipped and its caller is told.
			result = make(chan error, 1)
			var ran atomic.Bool
			go func() { result <- executor.ExecuteInThreadAndWait(func() { ran.Store(true) }) }()
			for len(l.target.thread.pending()) == 0 {
				time.Sleep(time.Millisecond)
			}
			l.target.runner.catchUnwind(func() { panic("earlier") })
			var msg MSG
			for sys.PeekMessage(&msg, l.target.thread.hwnd, execMsgID(), execMsgID(), PM_REMOVE) {
				sys.DispatchMessage(&msg)
			}
			if err := <-result; !errors.Is(err, ErrFunctionPanicked) || ran.Load() {
				t.Errorf("run %d: error %v, ran %v", i, err, ran.Load())
			}
			l.target.runner.takePanicError()
		}
		_ = proxy.SendEvent("exit")
		if code := runNative(l, func(e tao.Event, cf *tao.ControlFlow) {
			if eventName(e) == "User(exit)" {
				*cf = tao.ControlFlowExitWithCode{Code: 7}
			}
		}); code != 7 {
			t.Errorf("exit code %d", code)
		}
	})
}

// The wait thread wakes the event loop for a WaitUntil. The numbers in the log are what a
// change of the clock or the wait has to be judged by. Only the time spent waiting with a
// busy processor has a bound, and a wide one: how late Windows wakes a thread depends on
// its timer and on the load.
func TestNativeWaitUntil(t *testing.T) {
	const frames = 100
	for _, interval := range []time.Duration{5 * time.Millisecond, 16 * time.Millisecond, 33 * time.Millisecond} {
		withNativeLoop(t, func(n *nativeSys, l *EventLoop) {
			var late, busy []time.Duration
			var asked, began, ended tao.Instant
			runNative(l, func(e tao.Event, cf *tao.ControlFlow) {
				now := n.InstantNow()
				start, ok := e.(tao.EventNewEvents)
				if !ok {
					return
				}
				switch start.Cause.(type) {
				case tao.StartCauseInit:
					began = now
				case tao.StartCauseResumeTimeReached:
					late = append(late, now.Sub(asked)-interval)
					busy = append(busy, now.Sub(*n.waiting.Load()))
				default:
					return // another message; the wait goes on
				}
				if len(late) == frames {
					ended = now
					*cf = tao.ControlFlowExit
					return
				}
				asked = tao.InstantNow()
				*cf = tao.ControlFlowWaitUntil{Instant: asked.Add(interval)}
			})
			if len(late) != frames {
				t.Errorf("%v: %d frames", interval, len(late))
				return
			}
			// No wait is shorter than asked, whatever the timer of Windows does.
			if slices.Min(late) < 0 || ended.Sub(began) < frames*interval {
				t.Errorf("%d waits of %v took %v, one of them %v less than asked", frames, interval, ended.Sub(began), -slices.Min(late))
			}
			t.Logf("WaitUntil %v, %d times: late %s; busy %s", interval, frames, spread(late), spread(busy))
			if m := median(busy); m > 5*time.Millisecond {
				t.Errorf("%v: the event loop is busy for %v before it resumes", interval, m)
			}
		})
	}
}

func median(d []time.Duration) time.Duration {
	return slices.Sorted(slices.Values(d))[len(d)/2]
}

func spread(d []time.Duration) string {
	s := slices.Sorted(slices.Values(d))
	var sum time.Duration
	for _, v := range s {
		sum += v
	}
	r := func(v time.Duration) time.Duration { return v.Round(10 * time.Microsecond) }
	return fmt.Sprintf("min %v, median %v, 95%% %v, max %v, sum %v", r(s[0]), r(s[len(s)/2]), r(s[len(s)*95/100]), r(s[len(s)-1]), r(sum))
}

// Functions and events of several threads arrive on the thread of the event loop, once
// and in the order of each sender.
func TestNativeOtherThreads(t *testing.T) {
	const senders, each = 4, 250
	withNativeLoop(t, func(n *nativeSys, l *EventLoop) {
		loopThread := n.GetCurrentThreadId()
		proxy, executor := l.CreateProxy(), l.Target().Executor()
		var functions [senders][]int // only the thread of the event loop uses it
		var wg sync.WaitGroup
		for s := range senders {
			wg.Go(func() {
				for i := range each {
					f := func() {
						if got := n.GetCurrentThreadId(); got != loopThread {
							t.Errorf("function on thread %d, not %d", got, loopThread)
						}
						functions[s] = append(functions[s], i)
					}
					var err error
					if i%2 == 0 {
						err = executor.ExecuteInThread(f)
					} else {
						err = executor.ExecuteInThreadAndWait(f)
					}
					if err := errors.Join(err, proxy.Clone().SendEvent([2]int{s, i})); err != nil {
						t.Errorf("sender %d, %d: %v", s, i, err)
					}
				}
			})
		}
		go func() { wg.Wait(); _ = proxy.SendEvent("exit") }()
		want := make([]int, each)
		for i := range want {
			want[i] = i
		}
		var events [senders][]int
		runNative(l, func(e tao.Event, cf *tao.ControlFlow) {
			if u, ok := e.(tao.EventUser); ok {
				if v, ok := u.Event.([2]int); ok {
					events[v[0]] = append(events[v[0]], v[1])
				} else {
					*cf = tao.ControlFlowExit
				}
			}
		})
		for s := range senders {
			for what, got := range map[string][]int{"functions": functions[s], "events": events[s]} {
				if !slices.Equal(got, want) {
					t.Errorf("sender %d: %s %v, want each number up to %d once and in order", s, what, got, each-1)
				}
			}
		}
	})
}

// Windows refuses messages when the queue of the thread is full. Whoever sends one learns
// it, and what was accepted arrives once.
func TestNativeFullQueue(t *testing.T) {
	const tooMany = 200_000 // the limit is 10,000, unless the registry says otherwise
	withNativeLoop(t, func(_ *nativeSys, l *EventLoop) {
		proxy, executor := l.CreateProxy(), l.Target().Executor()
		ran, accepted, acceptedEvents := 0, 0, 0
		errs := make(chan error, 3)
		go func() {
			for accepted+acceptedEvents < tooMany {
				if proxy.SendEvent("queued") != nil {
					break
				}
				acceptedEvents++
				if executor.ExecuteInThread(func() { ran++ }) != nil {
					break
				}
				accepted++
			}
			errs <- executor.ExecuteInThread(func() { ran = -1 })
			errs <- executor.ExecuteInThreadAndWait(func() { ran = -1 })
			errs <- proxy.SendEvent("refused")
		}()
		for range 2 {
			if err := <-errs; !errors.Is(err, ErrMessageQueueFull) {
				t.Errorf("error %v, want ErrMessageQueueFull", err)
			}
		}
		var closed tao.EventLoopClosed
		if err := <-errs; !errors.As(err, &closed) || closed.Event != "refused" {
			t.Errorf("error %v, want the event back", err)
		}
		if n := len(l.target.thread.pending()); n != accepted {
			t.Errorf("%d functions are kept for %d messages", n, accepted)
		}
		events := 0
		runNative(l, func(e tao.Event, cf *tao.ControlFlow) {
			switch eventName(e) {
			case "User(queued)":
				if events++; events == acceptedEvents {
					// There is room again.
					if err := proxy.SendEvent("exit"); err != nil {
						t.Errorf("after the queue was full: %v", err)
						*cf = tao.ControlFlowExit
					}
				}
			case "User(refused)":
				t.Error("a refused event arrived")
			case "User(exit)":
				*cf = tao.ControlFlowExit
			}
		})
		if ran != accepted || events != acceptedEvents {
			t.Errorf("%d of %d functions and %d of %d events arrived", ran, accepted, events, acceptedEvents)
		}
		t.Logf("full after %d messages", accepted+acceptedEvents)
	})
}

// The performance counter goes on in steps far below a millisecond, at the speed of the
// other clock.
func TestNativeInstant(t *testing.T) {
	first := tao.InstantNow()
	began := time.Now()
	last, step := first, time.Hour
	for last.Sub(first) < 200*time.Millisecond {
		now := tao.InstantNow()
		if now.Compare(last) < 0 {
			t.Fatalf("goes back by %v", last.Sub(now))
		}
		if now != last {
			step = min(step, now.Sub(last))
		}
		last = now
	}
	if step > 100*time.Microsecond {
		t.Errorf("smallest step %v", step)
	}
	// time.Now has steps of up to 15.6 ms at both ends.
	if d := last.Sub(first) - time.Since(began); d.Abs() > 50*time.Millisecond {
		t.Errorf("%v away from time.Now after %v", d, last.Sub(first))
	}
}
