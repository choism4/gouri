// Tests written for the Go translation; upstream's borrow checker and Drop leave
// nothing to test here.

package windows

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

func exclusiveMode(t *testing.T) *tao.VideoMode {
	mode := (VideoMode{Size: tao.PhysicalSize{Width: 1920, Height: 1080}, BitDepth: 32, RefreshRate: 60, Monitor: leftMonitor}).ToTaoVideoMode()
	t.Cleanup(mode.Close)
	return &mode
}

// operation is a method of Window that changes something. run returns nil if the method
// has no error result.
type operation struct {
	name    string
	noError bool
	prepare func(*Window)
	run     func(*Window) error
}

func operations(t *testing.T, f *w1Fake) []operation {
	void := func(name string, run func(*Window)) operation {
		return operation{name: name, noError: true, run: func(w *Window) error { run(w); return nil }}
	}
	flag := func(name string, set func(*Window, bool), value bool) operation {
		return void(fmt.Sprintf("%s(%v)", name, value), func(w *Window) { set(w, value) })
	}
	maximized := func(w *Window) { w.SetMaximized(true) }
	fullscreen := func(w *Window) { _ = w.SetFullscreen(&Fullscreen{Monitor: sideMonitor}) }
	exclusive := func(w *Window) { _ = w.SetFullscreenTao(&tao.Fullscreen{Exclusive: exclusiveMode(t)}) }
	_, icon := f.icon(0x77)
	t.Cleanup(icon.Close)
	dark := tao.ThemeDark
	size := dpi.PhysicalSize{Width: 300, Height: 200}
	position := dpi.PhysicalPosition{X: 1, Y: 2}

	return []operation{
		void("SetTitle", func(w *Window) { w.SetTitle("x") }),
		void("Title", func(w *Window) { w.Title() }),
		flag("SetVisible", (*Window).SetVisible, false),
		{name: "SetVisible(true)", noError: true, prepare: func(w *Window) { w.SetVisible(false) },
			run: func(w *Window) error { w.SetVisible(true); return nil }},
		void("SetFocus", (*Window).SetFocus),
		{name: "SetFocus, translated", noError: true, prepare: func(w *Window) { w.hooks.ForceWindowActive = nil; f.fgResultFirst = false },
			run: func(w *Window) error { w.SetFocus(); return nil }},
		void("RequestRedraw", (*Window).RequestRedraw),
		flag("SetFocusable", (*Window).SetFocusable, false),
		flag("SetResizable", (*Window).SetResizable, false),
		flag("SetMinimizable", (*Window).SetMinimizable, false),
		flag("SetMaximizable", (*Window).SetMaximizable, false),
		flag("SetClosable", (*Window).SetClosable, false),
		flag("SetIgnoreCursorEvents", (*Window).SetIgnoreCursorEvents, true),
		flag("SetMinimized", (*Window).SetMinimized, true),
		flag("SetMaximized", (*Window).SetMaximized, true),
		flag("SetDecorations", (*Window).SetDecorations, false),
		flag("SetAlwaysOnBottom", (*Window).SetAlwaysOnBottom, true),
		flag("SetAlwaysOnTop", (*Window).SetAlwaysOnTop, true),
		flag("SetRTL", (*Window).SetRTL, true),
		flag("SetUndecoratedShadow", (*Window).SetUndecoratedShadow, false),
		flag("SetContentProtection", (*Window).SetContentProtection, true),
		void("SetBackgroundColor", func(w *Window) { w.SetBackgroundColor(&tao.RGBA{R: 1}) }),
		void("SetTheme", func(w *Window) { w.SetTheme(&dark) }),
		{name: "SetSkipTaskbar", run: func(w *Window) error { return w.SetSkipTaskbar(true) }},
		{name: "SetOuterPosition", run: func(w *Window) error { return w.SetOuterPosition(position) }},
		{name: "SetOuterPosition, maximized", prepare: maximized, run: func(w *Window) error { return w.SetOuterPosition(position) }},
		{name: "SetInnerSize", run: func(w *Window) error { return w.SetInnerSize(size) }},
		{name: "SetInnerSize, maximized", prepare: maximized, run: func(w *Window) error { return w.SetInnerSize(size) }},
		{name: "SetMinInnerSize", run: func(w *Window) error { return w.SetMinInnerSize(size) }},
		{name: "SetMaxInnerSize", run: func(w *Window) error { return w.SetMaxInnerSize(size) }},
		{name: "SetInnerSizeConstraints", run: func(w *Window) error { return w.SetInnerSizeConstraints(tao.WindowSizeConstraints{}) }},
		{name: "SetWindowIcon", run: func(w *Window) error { return w.SetWindowIcon(&icon) }},
		{name: "SetTaskbarIcon", run: func(w *Window) error { return w.SetTaskbarIcon(&icon) }},
		{name: "SetFullscreen, borderless", run: func(w *Window) error { return w.SetFullscreen(&Fullscreen{}) }},
		{name: "SetFullscreenTao, exclusive", run: func(w *Window) error {
			return w.SetFullscreenTao(&tao.Fullscreen{Exclusive: exclusiveMode(t)})
		}},
		{name: "SetFullscreen, leave", prepare: fullscreen, run: func(w *Window) error { return w.SetFullscreen(nil) }},
		{name: "SetFullscreen, leave exclusive", prepare: exclusive, run: func(w *Window) error { return w.SetFullscreen(nil) }},
	}
}

// closers are the two ways a window ends inside a call: its Window is closed, or
// Windows destroys it, for example with its parent.
var closers = map[string]func(*w1Fake, *Window){
	"closed":    func(_ *w1Fake, w *Window) { w.Close() },
	"destroyed": func(f *w1Fake, w *Window) { f.DestroyWindow(w.hwnd) },
}

// TestNothingFollowsAClose ends the window inside every single call of every operation
// in which Windows can deliver a message. Whatever comes next must not touch the window
// any more, and the message for its destruction comes last.
func TestNothingFollowsAClose(t *testing.T) {
	names := operations(t, installW1Fake(t))
	for i, op := range names {
		for how, end := range closers {
			t.Run(op.name+"/"+how, func(t *testing.T) {
				for at := 0; ; at++ {
					f := installW1Fake(t)
					w := f.open()
					op := operations(t, f)[i]
					if op.prepare != nil {
						op.prepare(w)
					}
					f.fgCalls = 0
					f.take()
					calls, atCall := 0, ""
					f.onMessage = func(call string) {
						if calls == at {
							atCall = call
							end(f, w)
							f.take()
						}
						calls++
					}
					err := op.run(w)
					f.onMessage = nil
					if atCall == "" {
						if err != nil {
							t.Errorf("a window that stays open: %v", err)
						}
						if at == 0 && op.name != "RequestRedraw" && !strings.HasPrefix(op.name, "SetContentProtection") {
							t.Error("no call delivers messages")
						}
						f.destroy(w)
						return
					}
					where := fmt.Sprintf("%s in call %d, %s", how, at, atCall)
					if !op.noError && !errors.Is(err, ErrWindowClosed) {
						t.Errorf("%s: error = %v, want ErrWindowClosed", where, err)
					}
					if how == "closed" {
						wantCalls(t, where, f.take(), "PostMessage(0xc099,0,0)")
					} else if got := f.take(); len(got) != 0 {
						t.Errorf("%s: then %v", where, got)
					}
					f.destroy(w)
				}
			})
		}
	}
}

// snapshot is the state a refused operation must leave alone.
func snapshot(w *Window) string {
	s := &w.state
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprintf("%#x %v %v %v %v %v %v %v %v %v", s.windowFlags, s.sizeConstraints, s.fullscreen, s.savedWindow,
		s.skipTaskbar, s.preferredTheme, s.backgroundColor, s.windowIcon.handle, s.taskbarIcon.handle, s.fullscreenMode.Inner())
}

func TestOperationsAfterAClose(t *testing.T) {
	for i, op := range operations(t, installW1Fake(t)) {
		for _, drained := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/destroyed %v", op.name, drained), func(t *testing.T) {
				f := installW1Fake(t)
				w := f.open()
				op := operations(t, f)[i]
				if op.prepare != nil {
					op.prepare(w)
				}
				w.Close()
				if drained {
					f.drain()
				}
				before := snapshot(w)
				f.take()
				if err := op.run(w); !op.noError && !errors.Is(err, ErrWindowClosed) {
					t.Errorf("error = %v, want ErrWindowClosed", err)
				}
				wantCalls(t, "calls", f.take())
				if after := snapshot(w); after != before {
					t.Errorf("state changed from\n%s to\n%s", before, after)
				}
				f.destroy(w)
			})
		}
	}
}

// The getters that ask Windows must not ask about a handle that can be reused.
func TestGettersAfterAClose(t *testing.T) {
	f := installW1Fake(t)
	w := f.open()
	f.title, f.visible, f.iconic = "x", true, true
	f.destroy(w)
	for name, get := range map[string]func() error{
		"OuterPosition": func() error { _, err := w.OuterPosition(); return err },
		"InnerPosition": func() error { _, err := w.InnerPosition(); return err },
		"OuterSize":     func() error { _, err := w.OuterSize(); return err },
		"InnerSize":     func() error { _, err := w.InnerSize(); return err },
	} {
		if err := get(); !errors.Is(err, ErrWindowClosed) {
			t.Errorf("%s: %v, want ErrWindowClosed", name, err)
		}
	}
	if m, ok := w.CurrentMonitor(); ok || m != 0 || w.Title() != "" || w.IsVisible() || w.IsMinimized() {
		t.Error("a getter answers for a window that is gone")
	}
	if w.HWND() != testWindow || !w.IsResizable() {
		t.Error("the state cannot be read any more")
	}
}

func TestCloseTwiceAndThroughACopy(t *testing.T) {
	f := installW1Fake(t)
	w := f.open()
	dup := *w
	dup.Close()
	w.Close()
	dup.Close()
	wantCalls(t, "three times", f.take(), "PostMessage(0xc099,0,0)")
	if !w.isClosed() || !dup.isClosed() {
		t.Error("the copies do not agree")
	}
	f.drain()
	wantCalls(t, "the message", f.take(), "DestroyWindow")
	w.Close()
	wantCalls(t, "after the end", f.take())

	(*Window)(nil).Close()
	(&Window{}).Close()
	if !(&Window{}).isClosed() {
		t.Error("the zero Window is open")
	}
	if err := (&Window{}).SetFullscreen(nil); !errors.Is(err, ErrWindowClosed) {
		t.Errorf("zero Window: %v", err)
	}
}

// A window that ends without its owner asking, such as a child with its parent.
func TestDestroyedByWindows(t *testing.T) {
	f := installW1Fake(t)
	w := f.open()
	raw, icon := f.icon(0x10)
	if err := w.SetWindowIcon(&icon); err != nil {
		t.Fatal(err)
	}
	icon.Close()
	f.DestroyWindow(w.hwnd)
	if raw.closed.Load() != 1 {
		t.Errorf("icon destroyed %d times, want once", raw.closed.Load())
	}
	f.take()
	w.Close()
	wantCalls(t, "Close", f.take())
	if w.Dispatch(func() { t.Error("ran") }) {
		t.Error("a message after WM_NCDESTROY was handled")
	}
}

// Windows shows an icon it has only borrowed, so the icon lives until the window is
// gone. The check is in fakeWinIcon.onClose.
func TestIconsLiveAsLongAsTheWindow(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*Window, *tao.Icon) error
		kind uintptr
	}{
		{"window", (*Window).SetWindowIcon, ICON_SMALL},
		{"taskbar", (*Window).SetTaskbarIcon, ICON_BIG},
	} {
		t.Run(tc.name+", closed later", func(t *testing.T) {
			f := installW1Fake(t)
			w := f.open()
			raw, icon := f.icon(0x10)
			if err := tc.set(w, &icon); err != nil {
				t.Fatal(err)
			}
			icon.Close()
			w.Close()
			if raw.closed.Load() != 0 {
				t.Error("destroyed before the window")
			}
			f.drain()
			if raw.closed.Load() != 1 {
				t.Errorf("destroyed %d times, want once", raw.closed.Load())
			}
		})
		t.Run(tc.name+", closed during WM_SETICON", func(t *testing.T) {
			f := installW1Fake(t)
			w := f.open()
			oldRaw, old := f.icon(0x10)
			raw, icon := f.icon(0x20)
			if err := tc.set(w, &old); err != nil {
				t.Fatal(err)
			}
			old.Close()
			f.onSetIcon = func(uintptr, HICON) { w.Close() }
			if err := tc.set(w, &icon); !errors.Is(err, ErrWindowClosed) {
				t.Errorf("error = %v, want ErrWindowClosed", err)
			}
			icon.Close()
			if f.windows[w.hwnd].icons[tc.kind] != 0x20 {
				t.Fatal("the window does not show the new icon")
			}
			if raw.closed.Load() != 0 {
				t.Error("the shown icon was destroyed before the window")
			}
			f.drain()
			if raw.closed.Load() != 1 || oldRaw.closed.Load() != 1 {
				t.Errorf("destroyed %d and %d times, want once", oldRaw.closed.Load(), raw.closed.Load())
			}
		})
		// The window is destroyed while SendMessage is still on the stack.
		t.Run(tc.name+", destroyed during WM_SETICON", func(t *testing.T) {
			f := installW1Fake(t)
			w := f.open()
			raw, icon := f.icon(0x20)
			f.onSetIcon = func(uintptr, HICON) {
				f.DestroyWindow(w.hwnd)
				if icon.Close(); raw.closed.Load() != 0 {
					t.Error("destroyed under the running call")
				}
			}
			if err := tc.set(w, &icon); !errors.Is(err, ErrWindowClosed) {
				t.Errorf("error = %v, want ErrWindowClosed", err)
			}
			if raw.closed.Load() != 1 {
				t.Errorf("destroyed %d times, want once", raw.closed.Load())
			}
		})
		t.Run(tc.name+", replaced and removed", func(t *testing.T) {
			f := installW1Fake(t)
			w := f.open()
			var raws []*fakeWinIcon
			for h := HICON(1); h <= 3; h++ {
				raw, icon := f.icon(h)
				raws = append(raws, raw)
				if err := tc.set(w, &icon); err != nil {
					t.Fatal(err)
				}
				icon.Close()
			}
			if raws[0].closed.Load() != 1 || raws[1].closed.Load() != 1 || raws[2].closed.Load() != 0 {
				t.Error("a replaced icon was kept or the current one destroyed")
			}
			if err := tc.set(w, nil); err != nil {
				t.Fatal(err)
			}
			if raws[2].closed.Load() != 1 {
				t.Error("the removed icon was kept")
			}
			f.destroy(w)
		})
	}
}

// A handler sets another icon while the window handles WM_SETICON. In the fake, as in
// Windows when the handler runs first, the outer message is the later one: the outer
// call has to put the newer icon back.
func TestIconSetDuringWMSetIcon(t *testing.T) {
	for _, outerWins := range []bool{false, true} {
		t.Run(fmt.Sprintf("outer handled last %v", outerWins), func(t *testing.T) {
			f := installW1Fake(t)
			w := f.open()
			outerRaw, outer := f.icon(0xA)
			innerRaw, inner := f.icon(0xB)
			f.onSetIcon = func(kind uintptr, h HICON) {
				if err := w.SetWindowIcon(&inner); err != nil {
					t.Error(err)
				}
				inner.Close()
				if outerRaw.closed.Load() != 0 {
					t.Error("the outer icon was destroyed before its message was handled")
				}
				if outerWins {
					f.windows[w.hwnd].icons[kind] = h
				}
			}
			if err := w.SetWindowIcon(&outer); err != nil {
				t.Fatal(err)
			}
			outer.Close()
			if got := f.windows[w.hwnd].icons[ICON_SMALL]; got != 0xB {
				t.Errorf("the window shows %#x, want the newer icon", got)
			}
			if outerRaw.closed.Load() != 1 || innerRaw.closed.Load() != 0 {
				t.Errorf("destroyed %d and %d times, want 1 and 0", outerRaw.closed.Load(), innerRaw.closed.Load())
			}
			f.destroy(w)
			if innerRaw.closed.Load() != 1 {
				t.Error("the newer icon leaked")
			}
		})
	}
}

// As above, and the handler then closes the window: no icon is put back, and which one
// is shown is not known, so all are kept.
func TestIconSetAndClosedDuringWMSetIcon(t *testing.T) {
	f := installW1Fake(t)
	w := f.open()
	outerRaw, outer := f.icon(0xA)
	innerRaw, inner := f.icon(0xB)
	f.onSetIcon = func(kind uintptr, h HICON) {
		if err := w.SetWindowIcon(&inner); err != nil {
			t.Error(err)
		}
		inner.Close()
		w.Close()
		f.windows[w.hwnd].icons[kind] = h
		f.take()
	}
	if err := w.SetWindowIcon(&outer); !errors.Is(err, ErrWindowClosed) {
		t.Errorf("error = %v, want ErrWindowClosed", err)
	}
	outer.Close()
	wantCalls(t, "after the close", f.take(), "PostMessage(0xc099,0,0)")
	f.destroy(w)
	if outerRaw.closed.Load() != 1 || innerRaw.closed.Load() != 1 {
		t.Errorf("destroyed %d and %d times, want once", outerRaw.closed.Load(), innerRaw.closed.Load())
	}
}

// A handler leaves fullscreen again and closes the window: the caller hears of the
// close, not of a success.
func TestFullscreenSupersededAndClosed(t *testing.T) {
	for _, hook := range []func(*w1Fake) *func(){
		func(f *w1Fake) *func() { return &f.onDisplay },
		func(f *w1Fake) *func() { return &f.onPeek },
		func(f *w1Fake) *func() { return &f.onSize },
		func(f *w1Fake) *func() { return &f.onBounds },
	} {
		f := installW1Fake(t)
		w := f.open()
		at := hook(f)
		*at = func() {
			*at = nil
			_ = w.SetFullscreen(nil)
			w.Close()
		}
		if err := w.SetFullscreenTao(&tao.Fullscreen{Exclusive: exclusiveMode(t)}); !errors.Is(err, ErrWindowClosed) {
			t.Errorf("error = %v, want ErrWindowClosed", err)
		}
		f.destroy(w)
	}
}

// What the window owns outlives every window procedure call that is on the stack.
func TestReleaseWaitsForTheOutermostMessage(t *testing.T) {
	f := installW1Fake(t)
	w := f.open()
	raw, icon := f.icon(0x10)
	if err := w.SetWindowIcon(&icon); err != nil {
		t.Fatal(err)
	}
	icon.Close()
	w.Dispatch(func() {
		w.Close()
		if len(f.queue) != 1 {
			t.Error("a handler's Close must be posted at once: no method is running")
		}
		w.Dispatch(func() { f.drain() }) // a nested message loop
		if f.alive(w.hwnd) != nil || raw.closed.Load() != 0 {
			t.Error("want the window gone and its icon still there")
		}
	})
	if raw.closed.Load() != 1 {
		t.Errorf("destroyed %d times, want once", raw.closed.Load())
	}
}

// Work queued for the window's thread when another thread closes the window is not
// carried out, and the destruction is asked for only after the method has returned.
func TestCloseWhileWorkIsQueued(t *testing.T) {
	for i, op := range operations(t, installW1Fake(t)) {
		t.Run(op.name, func(t *testing.T) {
			f := installW1Fake(t)
			w := f.open()
			op := operations(t, f)[i]
			// Minimized without the flag: SetMinimized corrects the flag first.
			f.iconic = strings.HasPrefix(op.name, "SetMinimized")
			type work struct {
				run     func()
				release chan struct{} // the method goes on when this is closed
			}
			queued := make(chan work)
			used := false
			w.hooks.ExecuteInThread = func(fn func()) error {
				used = true
				release := make(chan struct{})
				queued <- work{fn, release}
				<-release
				return nil
			}
			result := make(chan error, 1)
			go func() { result <- op.run(w); close(queued) }()
			for item := range queued {
				before := snapshot(w)
				w.Close()
				f.take()
				if len(f.queue) != 0 {
					t.Error("destruction posted under a running method")
				}
				item.run()
				wantCalls(t, "queued work", f.take())
				if after := snapshot(w); !strings.Contains(op.name, "Constraints") && !strings.Contains(op.name, "Fullscreen") && after != before {
					t.Errorf("state changed from\n%s to\n%s", before, after)
				}
				close(item.release)
			}
			err := <-result
			if used && !op.noError && !errors.Is(err, ErrWindowClosed) {
				t.Errorf("error = %v, want ErrWindowClosed", err)
			}
			if used {
				wantCalls(t, "afterwards", f.take(), "PostMessage(0xc099,0,0)")
				if strings.Contains(op.name, "Fullscreen") && w.Fullscreen() != nil {
					t.Error("a fullscreen mode that was never entered is stored")
				}
			}
			f.destroy(w)
		})
	}
}

// TestLifetimeIsRaceFree runs operations and closes against each other. The race
// detector and the counts at the end are the check.
func TestLifetimeIsRaceFree(t *testing.T) {
	for range 200 {
		var posted, released int
		l := &lifetime{postDestroy: func() { posted++ }, release: func() { released++ }}
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() {
				for range 20 {
					if l.begin() {
						l.open()
						l.end()
					}
				}
				if i%2 == 0 {
					l.requestClose()
				}
			})
		}
		wg.Wait()
		if posted != 1 || released != 0 || l.begin() {
			t.Fatalf("posted %d, released %d; want 1, 0 and no new operation", posted, released)
		}
		l.finishDestroy()
		l.finishDestroy()
		if posted != 1 || released != 1 {
			t.Fatalf("posted %d, released %d; want 1, 1", posted, released)
		}
	}
}

// creation is a window with everything that makes InitWindow call Windows. The caller's
// own icon handles are closed by check.
type creation struct {
	attrs tao.WindowAttributes
	pl    PlatformSpecificWindowBuilderAttributes
	raws  []*fakeWinIcon
	icons []*tao.Icon
}

func newCreation(t *testing.T, f *w1Fake) *creation {
	c := &creation{attrs: tao.DefaultWindowAttributes(), pl: DefaultPlatformSpecificWindowBuilderAttributes()}
	for h := HICON(0x111); h <= 0x222; h += 0x111 {
		raw, icon := f.icon(h)
		c.raws, c.icons = append(c.raws, raw), append(c.icons, &icon)
	}
	c.attrs.WindowIcon, c.pl.TaskbarIcon = c.icons[0], c.icons[1]
	c.attrs.Transparent, c.attrs.ContentProtection, c.attrs.Focused = true, true, false
	c.attrs.Fullscreen = &tao.Fullscreen{Exclusive: exclusiveMode(t)}
	c.pl.SkipTaskbar = true
	return c
}

// check runs the message loop after a failed creation: no window, no icon and no
// queued message may be left.
func (c *creation) check(t *testing.T, f *w1Fake) {
	t.Helper()
	f.drain()
	if f.left() != 0 {
		t.Errorf("%d windows left", f.left())
	}
	for i, raw := range c.raws {
		c.icons[i].Close()
		if raw.closed.Load() != 1 {
			t.Errorf("icon %#x destroyed %d times, want once", raw.hicon, raw.closed.Load())
		}
	}
	if f.win != nil && !f.win.life.released {
		t.Error("what the window owned is not released")
	}
}

type otherMode struct {
	videoModeHandle
	closed int
}

func (m *otherMode) Close() { m.closed++ }

// creationSteps are the callbacks of a creation in order, besides the native calls.
var creationSteps = []string{"Attach", "OnCreateWindowData", "OnRegisterWindow", "TakePanicError", "AllowDarkMode"}

// hook calls at at every step.
func (c *creation) hook(f *w1Fake, at func(step string) error) InitOptions {
	f.onMessage = func(call string) { _ = at(call) }
	return InitOptions{
		WndProc:                testProc,
		Attach:                 func(w *Window) { f.attach(w); _ = at("Attach") },
		OnCreateWindowData:     func(*Window) error { return at("OnCreateWindowData") },
		OnRegisterWindow:       func(HWND) { _ = at("OnRegisterWindow") },
		TakePanicError:         func() any { _ = at("TakePanicError"); return nil },
		AllowDarkModeForWindow: func(HWND, bool) { _ = at("AllowDarkMode") },
	}
}

// forEachStep runs a creation again and again, with end called one step later each
// time, until the creation succeeds. It returns the steps it has seen.
func forEachStep(t *testing.T, run func(t *testing.T, f *w1Fake, c *creation, at int, step *string) (reached bool)) (seen []string) {
	for at := 0; ; at++ {
		f := installW1Fake(t)
		step := ""
		if !run(t, f, newCreation(t, f), at, &step) {
			return seen
		}
		if t.Failed() {
			t.Fatalf("at step %d, %s", at, step)
		}
		seen = append(seen, step)
	}
}

func TestCreationEndsAtEveryStep(t *testing.T) {
	afterClose := map[string]bool{"DeleteObject(0xabc)": true, "DestroyWindow": true, "PostMessage(0xc099,0,0)": true}
	for how, end := range closers {
		t.Run(how, func(t *testing.T) {
			seen := forEachStep(t, func(t *testing.T, f *w1Fake, c *creation, at int, step *string) bool {
				n := 0
				w, err := InitWindow(c.attrs, c.pl, testW1Hooks(f), c.hook(f, func(call string) error {
					// A panic caught elsewhere counts more than the close.
					if n > at && call != "TakePanicError" {
						t.Errorf("%s follows the close", call)
					}
					if n == at {
						*step = call
						end(f, f.win)
						f.take()
					}
					n++
					return nil
				}))
				f.onMessage = nil
				if *step == "" {
					if err != nil {
						t.Errorf("a creation without a close: %v", err)
					} else {
						f.destroy(w)
					}
					c.check(t, f)
					return false
				}
				if w != nil || !errors.Is(err, ErrWindowClosed) {
					t.Errorf("window %v, error %v; want ErrWindowClosed", w, err)
				}
				for _, call := range f.take() {
					if !afterClose[call] {
						t.Errorf("%s follows", call)
					}
				}
				c.check(t, f)
				return true
			})
			for _, step := range append(creationSteps, "CreateWindowEx", "SkipTaskbar", "DwmEnableBlurBehindWindow", "ChangeDisplaySettingsEx", "Taskbar", "ForceActive") {
				if !strings.Contains(strings.Join(seen, " "), step) {
					t.Errorf("%s was not reached: %v", step, seen)
				}
			}
		})
	}
}

func TestCreationPanicsAtEveryStep(t *testing.T) {
	forEachStep(t, func(t *testing.T, f *w1Fake, c *creation, at int, step *string) bool {
		n := 0
		var w *Window
		var err error
		got := func() (r any) {
			defer func() { r = recover() }()
			w, err = InitWindow(c.attrs, c.pl, testW1Hooks(f), c.hook(f, func(call string) error {
				n++
				if n == at+1 {
					*step = call
					panic("step " + call)
				}
				return nil
			}))
			return nil
		}()
		f.onMessage = nil
		if *step == "" {
			if err != nil || got != nil {
				t.Errorf("a creation without a panic: %v, %v", err, got)
			} else {
				f.destroy(w)
			}
			c.check(t, f)
			return false
		}
		if got != "step "+*step {
			t.Errorf("panic %v, want the original one", got)
		}
		c.check(t, f)
		return true
	})
}

func TestCreationFailures(t *testing.T) {
	errData := errors.New("data")
	for _, tc := range []struct {
		name  string
		setup func(*w1Fake, *creation, *InitOptions)
		want  error
		calls []string // the end
	}{
		{"the display mode is refused", func(f *w1Fake, _ *creation, _ *InitOptions) { f.changeRes = -1 },
			nil, []string{"ChangeDisplaySettingsEx(name=13, mode=true)", "PostMessage(0xc099,0,0)", "DestroyWindow"}},
		{"CreateWindowExW", func(f *w1Fake, _ *creation, _ *InitOptions) { f.createErr = errNative },
			errNative, []string{"EnableNonClientDpiScaling", "DestroyWindow"}},
		// The callback's error, not the one CreateWindowExW makes of it.
		{"WM_NCCREATE", func(_ *w1Fake, _ *creation, o *InitOptions) {
			o.OnCreateWindowData = func(*Window) error { return errData }
		}, errData, []string{"EnableNonClientDpiScaling", "DestroyWindow"}},
		{"WM_NCCREATE, error dropped by the window procedure", func(f *w1Fake, _ *creation, o *InitOptions) {
			f.dropped = true
			o.OnCreateWindowData = func(*Window) error { return errData }
		}, errData, []string{"EnableNonClientDpiScaling", "DestroyWindow"}},
		{"WM_CREATE", func(f *w1Fake, _ *creation, _ *InitOptions) {
			f.onDwmBlur = func() { f.win.Close() }
		}, ErrWindowClosed, []string{"DeleteObject(0xabc)", "DestroyWindow"}},
		{"WM_CREATE, error dropped by the window procedure", func(f *w1Fake, _ *creation, _ *InitOptions) {
			f.dropped = true
			f.onDwmBlur = func() { f.win.Close() }
		}, ErrWindowClosed, []string{"DeleteObject(0xabc)", "PostMessage(0xc099,0,0)", "DestroyWindow"}},
		{"InitData is never called", func(f *w1Fake, _ *creation, _ *InitOptions) { f.leaveWinNil = true },
			nil, []string{"CreateWindowEx(816x639@-2147483648,-2147483648)", "DestroyWindow"}},
		{"CreateWindowExW, and WM_NCDESTROY never arrives", func(f *w1Fake, _ *creation, _ *InitOptions) {
			f.createErr, f.unreported = errNative, true
		}, errNative, []string{"EnableNonClientDpiScaling", "DestroyWindow"}},
		{"WM_NCCREATE, error dropped, and the window destroyed meanwhile", func(f *w1Fake, _ *creation, o *InitOptions) {
			f.dropped = true
			o.OnCreateWindowData = func(*Window) error { return errData }
			f.onMessage = func(call string) {
				if call == "CreateWindowEx" {
					f.DestroyWindow(f.win.hwnd)
				}
			}
		}, errData, []string{"EnableNonClientDpiScaling", "DestroyWindow"}},
		{"WM_NCCREATE, error dropped, and the window closed meanwhile", func(f *w1Fake, _ *creation, o *InitOptions) {
			f.dropped = true
			o.OnCreateWindowData = func(w *Window) error { w.Close(); return errData }
		}, errData, []string{"EnableNonClientDpiScaling", "DestroyWindow"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := installW1Fake(t)
			c := newCreation(t, f)
			opts := f.options()
			opts.AllowDarkModeForWindow = func(HWND, bool) { f.log("AllowDarkMode") }
			tc.setup(f, c, &opts)
			w, err := InitWindow(c.attrs, c.pl, testW1Hooks(f), opts)
			if w != nil || err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("window %v, error %v; want %v", w, err, tc.want)
			}
			c.check(t, f)
			if calls := f.take(); !reflect.DeepEqual(calls[len(calls)-len(tc.calls):], tc.calls) {
				t.Errorf("ends with %v, want %v", calls[len(calls)-len(tc.calls):], tc.calls)
			}
		})
	}

	// A panic the event loop has caught in another handler.
	for _, native := range []error{nil, errNative} {
		t.Run(fmt.Sprintf("TakePanicError, CreateWindowExW %v", native), func(t *testing.T) {
			f := installW1Fake(t)
			c := newCreation(t, f)
			opts := f.options()
			f.createErr = native
			opts.TakePanicError = func() any { f.win.Close(); return "caught" }
			func() {
				defer func() {
					if r := recover(); r != "caught" {
						t.Errorf("panic %v", r)
					}
				}()
				_, _ = InitWindow(c.attrs, c.pl, testW1Hooks(f), opts)
			}()
			c.check(t, f)
		})
	}

	t.Run("no window procedure", func(t *testing.T) {
		f := installW1Fake(t)
		if _, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), InitOptions{}); err == nil {
			t.Error("no error")
		}
		wantCalls(t, "calls", f.take())
	})
	t.Run("the error of the system call", func(t *testing.T) {
		f := installW1Fake(t)
		f.adjOK = false
		if _, err := InitWindow(tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), f.options()); !errors.Is(err, errAdjust) {
			t.Errorf("error = %v, want the reason", err)
		}
	})
	t.Run("a closed display mode", func(t *testing.T) {
		f := installW1Fake(t)
		c := newCreation(t, f)
		c.attrs.Fullscreen.Exclusive.Close()
		if _, err := InitWindow(c.attrs, c.pl, testW1Hooks(f), f.options()); !errors.Is(err, ErrEmptyHandle) {
			t.Errorf("error = %v, want ErrEmptyHandle", err)
		}
		wantCalls(t, "calls", f.take())
		c.check(t, f)
	})
	t.Run("a display mode of another platform", func(t *testing.T) {
		f := installW1Fake(t)
		c := newCreation(t, f)
		raw := &otherMode{}
		mode := tao.NewVideoMode(raw)
		c.attrs.Fullscreen = &tao.Fullscreen{Exclusive: &mode}
		if _, err := InitWindow(c.attrs, c.pl, testW1Hooks(f), f.options()); !errors.Is(err, ErrInvalidVideoMode) {
			t.Errorf("error = %v, want ErrInvalidVideoMode", err)
		}
		c.check(t, f)
		if mode.Close(); raw.closed != 1 {
			t.Errorf("the mode was closed %d times, want once", raw.closed)
		}
	})
	t.Run("an icon of another platform", func(t *testing.T) {
		f := installW1Fake(t)
		raw, good := f.icon(1)
		bad := tao.NewIcon(badIcon{})
		attrs, pl := tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes()
		attrs.WindowIcon, pl.TaskbarIcon = &good, &bad
		if _, err := InitWindow(attrs, pl, testW1Hooks(f), f.options()); !errors.Is(err, ErrInvalidIcon) {
			t.Errorf("error = %v, want ErrInvalidIcon", err)
		}
		wantCalls(t, "calls", f.take())
		if good.Close(); raw.closed.Load() != 1 {
			t.Error("the other icon leaked")
		}
	})
}

// InitWindow owns its inputs, as upstream does.
func TestCreationDoesNotReadTheCallersValuesAgain(t *testing.T) {
	f := installW1Fake(t)
	c := newCreation(t, f)
	theme, color := tao.ThemeDark, tao.RGBA{R: 1}
	c.attrs.PreferredTheme, c.attrs.BackgroundColor = &theme, &color
	fullscreen := c.attrs.Fullscreen
	opts := f.options()
	opts.Attach = func(w *Window) {
		f.attach(w)
		for _, icon := range c.icons {
			icon.Close()
			*icon = tao.Icon{}
		}
		fullscreen.Exclusive.Close()
		fullscreen.Exclusive = nil
		theme, color = tao.ThemeLight, tao.RGBA{R: 9}
	}
	w, err := InitWindow(c.attrs, c.pl, testW1Hooks(f), opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.windows[w.hwnd].icons; got != [2]HICON{0x111, 0x222} {
		t.Errorf("icons %#x", got)
	}
	if fs := w.Fullscreen(); fs == nil || fs.Exclusive == nil {
		t.Errorf("fullscreen %+v, want exclusive", fs)
	}
	if *w.state.preferredTheme != tao.ThemeDark || w.state.backgroundColor.R != 1 {
		t.Error("theme or colour changed with the caller's")
	}
	f.destroy(w)
	c.check(t, f)
}

// The class and the defaults a window gets when nothing is said.
func TestCreationDefaults(t *testing.T) {
	f := installW1Fake(t)
	attrs := tao.DefaultWindowAttributes()
	attrs.Decorations = false
	w, err := InitWindow(attrs, DefaultPlatformSpecificWindowBuilderAttributes(), testW1Hooks(f), f.options())
	if err != nil {
		t.Fatal(err)
	}
	if f.lastClassName != "Window Class" || f.lastClass.Style != 0x0023 || f.lastClass.HInstance != 0x400000 {
		t.Errorf("class %q %+v", f.lastClassName, f.lastClass)
	}
	if !w.HasUndecoratedShadow() || f.lastCreate.w != 824 {
		t.Errorf("shadow %v, width %d; want a shadow and its insets", w.HasUndecoratedShadow(), f.lastCreate.w)
	}
	f.destroy(w)
}

// SetFocus without a hook, and Title, as upstream calls Windows.
func TestCallsOfTitleAndFocus(t *testing.T) {
	f := installW1Fake(t)
	w := f.open()
	w.Title()
	wantCalls(t, "empty title", f.take(), "GetWindowTextLength", "GetWindowText(1)")
	w.hooks.ForceWindowActive = nil
	w.SetFocus()
	wantCalls(t, "focus", f.take(), "SetForegroundWindow")
	f.destroy(w)
}

// The edit of the flags runs under the state lock and can end the window or panic.
func TestFlagEditEndsTheWindow(t *testing.T) {
	for how, end := range closers {
		t.Run(how, func(t *testing.T) {
			f := installW1Fake(t)
			w := f.open()
			before := w.state.WindowFlags()
			w.state.SetWindowFlags(w.hwnd, func(flags *WindowFlags) {
				flags.Set(AlwaysOnTop, true)
				flags.Set(Visible, false)
				end(f, w)
				f.take()
			})
			if how == "closed" {
				wantCalls(t, "after the close", f.take(), "PostMessage(0xc099,0,0)")
			} else {
				wantCalls(t, "after the destruction", f.take())
			}
			if got := w.state.WindowFlags(); got != before {
				t.Errorf("flags %#x, want the old %#x", got, before)
			}
			f.destroy(w)
		})
	}
	t.Run("panic", func(t *testing.T) {
		f := installW1Fake(t)
		w := f.open()
		before := w.state.WindowFlags()
		func() {
			defer func() {
				if r := recover(); r != "edit" {
					t.Errorf("panic %v", r)
				}
			}()
			w.state.SetWindowFlags(w.hwnd, func(flags *WindowFlags) { flags.Set(Visible, false); panic("edit") })
		}()
		if !w.state.mu.TryLock() {
			t.Fatal("the state is still locked")
		}
		w.state.mu.Unlock()
		if got := w.state.WindowFlags(); got != before {
			t.Errorf("flags %#x, want the old %#x", got, before)
		}
		wantCalls(t, "after the panic", f.take())
		f.destroy(w)
	})
}

// Windows gives the number of a destroyed window to another one. Nothing that is still
// done with the old Window may reach the new one.
func TestReusedHandle(t *testing.T) {
	reuseHWND = true
	defer func() { reuseHWND = false }()
	for name, test := range map[string]func(*testing.T){
		"GettersAfterAClose":          TestGettersAfterAClose,
		"CloseTwiceAndThroughACopy":   TestCloseTwiceAndThroughACopy,
		"DestroyedByWindows":          TestDestroyedByWindows,
		"IconsLiveAsLongAsTheWindow":  TestIconsLiveAsLongAsTheWindow,
		"IconSetDuringWMSetIcon":      TestIconSetDuringWMSetIcon,
		"IconSetAndClosed":            TestIconSetAndClosedDuringWMSetIcon,
		"CreationOwnsItsInputs":       TestCreationDoesNotReadTheCallersValuesAgain,
		"NothingFollowsAClose":        TestNothingFollowsAClose,
		"OperationsAfterAClose":       TestOperationsAfterAClose,
		"CloseWhileWorkIsQueued":      TestCloseWhileWorkIsQueued,
		"FullscreenSupersededClosed":  TestFullscreenSupersededAndClosed,
		"ReleaseWaitsForTheOutermost": TestReleaseWaitsForTheOutermostMessage,
		"CreationEndsAtEveryStep":     TestCreationEndsAtEveryStep,
		"CreationPanicsAtEveryStep":   TestCreationPanicsAtEveryStep,
		"CreationFailures":            TestCreationFailures,
		"FlagEditEndsTheWindow":       TestFlagEditEndsTheWindow,
	} {
		t.Run(name, test)
	}
	t.Run("a second Window", func(t *testing.T) {
		f := installW1Fake(t)
		first := f.open()
		f.destroy(first)
		second := f.open()
		if second.hwnd != first.hwnd {
			t.Fatalf("handles %#x and %#x, want the same", first.hwnd, second.hwnd)
		}
		f.take()
		before := snapshot(second)
		for _, op := range operations(t, f) {
			_ = op.run(first)
		}
		first.Close()
		first.OnDestroyMsg()
		first.OnNCDestroy()
		if first.Dispatch(func() { t.Error("a message of the new window reached the old Window") }) {
			t.Error("Dispatch of a destroyed window returned true")
		}
		wantCalls(t, "for the new window", f.take())
		if got := snapshot(second); got != before || second.isClosed() || second.life.released {
			t.Errorf("the new window changed from\n%s to\n%s", before, got)
		}
		f.destroy(second)
	})
}
