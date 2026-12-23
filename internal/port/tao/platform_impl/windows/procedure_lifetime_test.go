// Tests written for the Go translation: windows that end while one of their messages, or
// their creation, is being handled, and whose handle another window gets at once.

package windows

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

func count(calls []string, prefix string) (n int) {
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// replace destroys the window of the test and lets another one have its handle.
func (f *procFake) replace(w *Window) *Window {
	f.t.Helper()
	during, onEvent := f.during, f.onEvent
	f.during, f.onEvent = nil, nil
	defer func() { f.during, f.onEvent = during, onEvent }()
	f.DestroyWindow(testWindow)
	next := f.create(nil)
	if next.hwnd != w.hwnd || !w.life.isDestroyed() {
		f.t.Fatal("the handle is not used again")
	}
	return next
}

// registered checks that w, and nothing else, is what the procedure and the runner know.
func (f *procFake) registered(w *Window) {
	f.t.Helper()
	runner := f.loop.target.runner
	if w == nil {
		if len(windowDatas)+len(windowCreations)+len(runner.ownedWindowsSet)+len(runner.windows) != 0 {
			f.t.Errorf("left: data %v, creations %v, owned %v, windows %v", windowDatas, windowCreations, runner.ownedWindowsSet, runner.windows)
		}
		return
	}
	data := windowDataOf(w.hwnd)
	if data == nil || data.window != w || runner.ownedWindowsSet[w.hwnd] != w || runner.windows[w.hwnd] != w || len(windowCreations) != 0 || w.isClosed() {
		f.t.Errorf("window %p is not registered: data %+v, owned %v, windows %v", w, data, runner.ownedWindowsSet, runner.windows)
	}
}

func TestCreationEndsInACall(t *testing.T) {
	for _, call := range []string{"DarkTitleBar(false)", "OleInitialize", "RegisterDragDrop"} {
		for _, reused := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s reused=%v", call, reused), func(t *testing.T) {
				f := installProcFake(t)
				var second *Window
				var before []string
				f.during = func(c string) {
					if c != call {
						return
					}
					f.during = nil
					f.end(testWindow)
					before = f.take()
					if reused {
						second = f.create(nil)
					}
				}
				w, err := createWindow(f.loop.target, tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), f.hooks())
				if w != nil || !errors.Is(err, ErrWindowClosed) {
					t.Errorf("window %v, error %v", w, err)
				}
				calls := append(before, f.take()...)
				wantReleased, wantRevoked := 1, 1 // WM_DESTROY always revokes, as upstream
				switch call {
				case "DarkTitleBar(false)":
					wantReleased, wantRevoked = 0, 0 // there is no WindowData yet
				case "OleInitialize":
					wantReleased = 0
				}
				if n := count(calls, "ReleaseDropTarget("); n != wantReleased {
					t.Errorf("%d references released, want %d: %q", n, wantReleased, calls)
				}
				if n := count(calls, "RevokeDragDrop"); n != wantRevoked {
					t.Errorf("revoked %d times: %q", n, calls)
				}
				if count(calls, "* ") != 0 {
					t.Errorf("events of a window nobody has got: %q", calls)
				}
				f.registered(second)
				if second != nil {
					if f.send(WM_CLOSE, 0, 0); !slices.Contains(f.take(), "* CloseRequested") {
						t.Error("no events for the second window")
					}
				}
			})
		}
	}
}

// WM_NCDESTROY inside the handler of Destroyed, and a new window before it returns.
func TestReplacedInTheDestroyedEvent(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	builder := windowDataOf(testWindow).keyEventBuilder
	var second *Window
	f.onEvent = func(event string, _ tao.Event) {
		if event == "* Destroyed" {
			f.onEvent = nil
			f.send(WM_NCDESTROY, 0, 0)
			f.live[testWindow] = false
			second = f.create(nil)
		}
	}
	f.send(WM_DESTROY, 0, 0)
	if second == nil || !w.life.isDestroyed() || !builder.closed.Load() {
		t.Fatal("the first window did not end")
	}
	f.registered(second)
}

// Nothing of a message may reach the window that got the handle during it.
func TestReplacedDuringAMessage(t *testing.T) {
	key := makeKeyLParam(0x1D, false, false, false)
	for name, tc := range map[string]struct {
		msg  uint32
		w, l uintptr
		on   string
		more []string // what still has to be done for the first one
	}{
		"alt f4":        {WM_SYSKEYDOWN, uintptr(VK_F4), 0x203E0001, "* ModifiersChanged(0x20)", nil},
		"key":           {WM_KEYDOWN, uintptr(VK_CONTROL), key, "* ModifiersChanged(0x20)", nil},
		"button":        {WM_LBUTTONDOWN, 0, 0, "* ModifiersChanged(0x20)", nil},
		"capture":       {WM_LBUTTONDOWN, 0, 0, "SetCapture", nil},
		"wheel":         {WM_MOUSEWHEEL, 120 << 16, 0, "* ModifiersChanged(0x20)", nil},
		"hwheel":        {WM_MOUSEHWHEEL, 120 << 16, 0, "* ModifiersChanged(0x20)", nil},
		"entered":       {WM_MOUSEMOVE, 0, 0x50005, "* CursorEntered", nil},
		"track":         {WM_MOUSEMOVE, 0, 0x50005, "TrackMouseLeave", nil},
		"move modifier": {WM_MOUSEMOVE, 0, 0x50005, "* ModifiersChanged(0x20)", nil},
		"paint":         {WM_PAINT, 0, 0, "* MainEventsCleared", []string{"* RedrawEventsCleared", fmt.Sprintf("PostMessage(%#x,0x0,0x0)", newEventsMsg)}},
	} {
		t.Run(name, func(t *testing.T) {
			f := installProcFake(t)
			w := f.create(nil)
			f.kbd.keyState[VK_CONTROL] = -32768
			old := windowDataOf(testWindow)
			var second *Window
			hook := func(call string) {
				if call != tc.on || second != nil {
					return
				}
				f.kbd.keyState[VK_CONTROL] = 0
				second = f.replace(w)
				f.kbd.peekCalls = nil
				f.take()
			}
			f.during = hook
			f.onEvent = func(event string, _ tao.Event) { hook(event) }
			f.send(tc.msg, tc.w, tc.l)
			if second == nil {
				t.Fatalf("no %s in %q", tc.on, f.take())
			}
			var rest []string
			for _, c := range f.take() {
				if c != "* Destroyed" && !strings.HasPrefix(c, "ReleaseDropTarget(") { // of the first window, buffered
					rest = append(rest, c)
				}
			}
			if !slices.Equal(rest, tc.more) {
				t.Errorf("after the end: %q, want %q", rest, tc.more)
			}
			if len(f.kbd.peekCalls) != 0 {
				t.Errorf("asks for the messages of the other window: %+v", f.kbd.peekCalls)
			}
			if old.window != w || !old.keyEventBuilder.closed.Load() {
				t.Error("the keyboard of the first window is not closed")
			}
			f.registered(second)
			if second.state.mouse.CaptureCount != 0 {
				t.Error("the second window has the capture of the first")
			}
		})
	}
}

// A source can hold the drop target longer than the window lives.
func TestDropTargetOutlivesItsWindow(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	first := f.target
	f.files = []string{"one", "two", "three"}
	seen := 0
	f.onEvent = func(event string, _ tao.Event) {
		if strings.HasPrefix(event, "* DroppedFile") {
			if seen++; seen == 1 {
				f.replace(w)
			}
		}
	}
	first.Drop(0xDA)
	calls := f.take()
	if seen != 1 || count(calls, "* DroppedFile") != 0 || !slices.Contains(calls, releaseMedium) {
		t.Errorf("%d files, then %q", seen, calls)
	}
	first.DragEnter(0xDA)
	first.DragLeave()
	first.Drop(0xDA)
	if calls := f.take(); count(calls, "* ") != 0 || count(calls, releaseMedium) != 2 {
		t.Errorf("after the end %q", calls)
	}
	if f.media != 0 {
		t.Errorf("%d media not released", f.media)
	}

	// A hover that began before the end is not cancelled for the next window.
	f = installProcFake(t)
	w = f.create(nil)
	first = f.target
	f.files = []string{"one"}
	first.DragEnter(0xDA)
	f.replace(w)
	first.DragLeave()
	if calls := f.take(); count(calls, "* ") != 0 {
		t.Errorf("after the end %q", calls)
	}
}

// The newer change of the scale factor wins over the rest of the older one.
func TestNestedDPIChange(t *testing.T) {
	outer, inner := RECT{2000, 0, 3300, 1000}, RECT{100, 200, 1000, 800}
	for _, dpi := range []uintptr{192, 96} { // 96 is the first one again
		for _, on := range []string{"event", "flags"} {
			t.Run(fmt.Sprintf("%d in %s", dpi, on), func(t *testing.T) {
				f := installProcFake(t)
				w := f.create(nil)
				if on == "flags" {
					w.state.windowFlags.Set(Maximized|Visible, true)
				}
				nested := false
				nest := func() {
					if !nested {
						nested = true
						f.send(WM_DPICHANGED, dpi, param(&inner))
					}
				}
				f.onEvent = func(event string, e tao.Event) {
					w, ok := e.(tao.EventWindow)
					if !ok || nested {
						return
					}
					if s, ok := w.Event.(tao.WindowEventScaleFactorChanged); ok {
						if on == "event" {
							nest()
						} else {
							s.NewInnerSize.Width++ // ends the maximized state
						}
					}
				}
				f.during = func(call string) {
					if on == "flags" && strings.HasPrefix(call, "ShowWindow") {
						nest()
					}
				}
				f.send(WM_DPICHANGED, 144, param(&outer))
				if !nested {
					t.Fatal("no nested change")
				}
				if got := w.ScaleFactor(); got != float64(dpi)/96 {
					t.Errorf("scale factor %v", got)
				}
				var last string
				for _, c := range f.take() {
					if strings.HasPrefix(c, "SetWindowPos(") && !strings.HasSuffix(c, "0x37)") {
						last = c
					}
				}
				if !strings.HasPrefix(last, "SetWindowPos(100,200 ") {
					t.Errorf("the window ends at %s", last)
				}
			})
		}
	}
}

// A size chosen for a scale factor that is over is not set when its event had to wait.
func TestBufferedDPIChangeIsSuperseded(t *testing.T) {
	for _, again := range []bool{false, true} {
		f := installProcFake(t)
		w := f.create(nil)
		rect := RECT{100, 200, 1000, 800}
		f.onEvent = func(event string, e tao.Event) {
			if event == "* CloseRequested" {
				f.send(WM_DPICHANGED, 144, param(&rect))
				if again {
					f.send(WM_DPICHANGED, 96, param(&rect))
				}
				f.take()
			} else if s, ok := e.(tao.EventWindow); ok {
				if s, ok := s.Event.(tao.WindowEventScaleFactorChanged); ok && s.ScaleFactor == 1.5 {
					s.NewInnerSize.Width = 333
				}
			}
		}
		f.send(WM_CLOSE, 0, 0)
		if resized := count(f.take(), "SetWindowPos(") != 0; resized == again {
			t.Errorf("changed again %v, resized %v", again, resized)
		}
		if w.isClosed() {
			t.Error("closed")
		}
	}
}

func TestImePositionStopsWithTheWindow(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	f.settings[1000] = 1
	f.kbd.imeHimc = 0x77
	f.during = func(call string) {
		if strings.HasPrefix(call, "Composition(") {
			f.replace(w)
			f.take()
		}
	}
	if err := w.SetImePosition(dpi.PhysicalPosition{X: 5}); !errors.Is(err, ErrWindowClosed) {
		t.Errorf("error %v", err)
	}
	if calls := f.take(); count(calls, "Candidate(") != 0 {
		t.Errorf("calls %q", calls)
	}
	if f.kbd.imeReleases != 1 {
		t.Errorf("the context is released %d times", f.kbd.imeReleases)
	}
}

// What was queued for a window, and the methods that work on the state of the thread, do
// nothing once it is closed.
func TestDelayedWorkOfAClosedWindow(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	var queue []func()
	w.hooks.PostToThread = func(run func()) error { queue = append(queue, run); return nil }
	critical := tao.UserAttentionTypeCritical
	w.SetCursorIcon(tao.CursorIconHand)
	w.DragWindow()
	w.RequestUserAttention(&critical)
	if len(queue) != 3 {
		t.Fatalf("%d functions queued", len(queue))
	}
	second := f.replace(w)
	f.take()
	for _, run := range queue {
		run()
	}
	w.ResetDeadKeys()
	wantCalls(t, "queued and dead keys", f.take())
	second.ResetDeadKeys()
	wantCalls(t, "dead keys", f.take(), "ToUnicode(0x20,0x200,true,8,0)")
}

// The icon, dragging and the attention do not wait for the thread of the window, which
// can be waiting for the caller. The cursor grab and its visibility wait, as upstream.
func TestPostedWithoutWaiting(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	critical := tao.UserAttentionTypeCritical
	var wg sync.WaitGroup
	wg.Go(func() {
		w.SetCursorIcon(tao.CursorIconHand)
		w.DragWindow()
		w.DragResizeWindow(tao.ResizeDirectionEast)
		w.RequestUserAttention(&critical)
	})
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done: // here the thread of the window waits for the worker
	case <-time.After(10 * time.Second):
		t.Fatal("the worker waits for the thread of its window")
	}
	if calls := f.take(); count(calls, "SetCursor") != 0 || count(calls, "Flash") != 0 || count(calls, "ReleaseCapture") != 0 {
		t.Errorf("ran on the wrong thread: %q", calls)
	}
	if n := len(f.loop.target.thread.pending()); n != 4 {
		t.Errorf("%d functions wait", n)
	}

	result := make(chan error, 1)
	go func() { result <- w.SetCursorGrab(false) }()
	for len(f.loop.target.thread.pending()) != 5 {
		time.Sleep(time.Millisecond)
	}
	select {
	case err := <-result:
		t.Errorf("SetCursorGrab did not wait: %v", err)
	default:
	}
	for id := range f.loop.target.thread.pending() {
		ThreadEventTargetCallback(loopWindow, execMsg, id, 0)
	}
	if err := <-result; err != nil {
		t.Error(err)
	}
	calls := f.take()
	if count(calls, "SetCursor(32649)") != 1 || count(calls, "Flash") != 1 || count(calls, "PostMessage(0xa1,") != 1 {
		t.Errorf("calls %q", calls)
	}
}

// GetData can succeed with another code than S_OK.
func TestDropWithAPositiveSuccessCode(t *testing.T) {
	f := installProcFake(t)
	f.create(nil)
	f.files = []string{"one"}
	f.hdropResult = 1
	if f.target.DragEnter(0xDA) != DROPEFFECT_COPY {
		t.Error("effect")
	}
	f.target.Drop(0xDA)
	wantCalls(t, "S_FALSE", f.take(), "* HoveredFile(one)", releaseMedium, "* DroppedFile(one)", releaseMedium)
	f.hdropResult = 0x80004005
	f.target.Drop(0xDA)
	wantCalls(t, "failure", f.take())
	if f.media != 0 {
		t.Errorf("%d media not released", f.media)
	}
}

// The keyboard asks Windows for the next message, and the window ends and is replaced
// meanwhile. Nothing more is asked for the handle.
func TestReplacedWhileTheKeyboardLooksAhead(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	var second *Window
	f.kbd.onPeek = func() {
		if second == nil {
			second = f.replace(w)
			f.kbd.peekCalls = nil
			f.take()
		}
	}
	f.send(WM_KEYDOWN, uintptr(VK_CONTROL), makeKeyLParam(0x1D, false, false, false))
	if second == nil {
		t.Fatal("the keyboard did not look ahead")
	}
	if len(f.kbd.peekCalls) > 1 { // the one that is running
		t.Errorf("asks for the messages of the other window: %+v", f.kbd.peekCalls)
	}
	if calls := f.take(); count(calls, "* Key") != 0 {
		t.Errorf("sends %q", calls)
	}
	f.registered(second)
}

// A panic in the handler of Destroyed keeps the rest of WM_DESTROY from running, so
// WM_NCDESTROY does it. The drop target is revoked once.
func TestPanicInTheDestroyedEvent(t *testing.T) {
	f := installProcFake(t)
	f.create(nil)
	f.onEvent = func(event string, _ tao.Event) {
		if event == "* Destroyed" {
			panic("handler")
		}
	}
	f.end(testWindow)
	if calls := f.take(); count(calls, "RevokeDragDrop") != 1 || count(calls, "ReleaseDropTarget(") != 1 {
		t.Errorf("calls %q", calls)
	}
	f.registered(nil)
	if f.loop.target.runner.takePanicError() == nil {
		t.Error("the panic is lost")
	}
}

// The runner lets go of the window at WM_DESTROY, not later.
func TestDestroyForgetsTheWindow(t *testing.T) {
	f := installProcFake(t)
	f.create(nil)
	f.send(WM_DESTROY, 0, 0)
	runner := f.loop.target.runner
	if len(runner.windows)+len(runner.ownedWindowsSet) != 0 {
		t.Errorf("windows %v, owned %v", runner.windows, runner.ownedWindowsSet)
	}
}

// An owner without PostToThread gets the functions through ExecuteInThread.
func TestPostToThreadIsOptional(t *testing.T) {
	f := installProcFake(t)
	w := f.create(nil)
	ran := 0
	w.hooks.PostToThread = nil
	w.hooks.ExecuteInThread = func(run func()) error { ran++; run(); return nil }
	w.SetCursorIcon(tao.CursorIconHand)
	if calls := f.take(); ran != 1 || count(calls, "SetCursor(") != 1 {
		t.Errorf("ran %d times: %q", ran, calls)
	}
}
