package android

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type recorder struct {
	*fake
	order        []string
	polls        []int
	records      []Record
	sdk          int
	failAt       string
	duringBounds func()
}

func (n *recorder) mark(s string) error {
	n.order = append(n.order, s)
	if n.failAt == s {
		return errors.New(s)
	}
	return nil
}
func (n *recorder) Attach() error { return n.mark("attach") }
func (n *recorder) Poll(d time.Duration) (int, error) {
	if err := n.mark("poll " + d.String()); err != nil {
		return 0, err
	}
	if len(n.polls) == 0 {
		return 0, errors.New("extra poll")
	}
	id := n.polls[0]
	n.polls = n.polls[1:]
	return id, nil
}
func (n *recorder) Read() (Record, error) {
	if err := n.mark("read"); err != nil {
		return Record{}, err
	}
	if len(n.records) == 0 {
		return Record{}, errors.New("empty pipe")
	}
	r := n.records[0]
	n.records = n.records[1:]
	return r, nil
}
func (n *recorder) Write(r Record) error { n.records = append(n.records, r); return n.mark("write") }
func (n *recorder) Wake()                { n.mark("wake") }
func (n *recorder) Close() error         { return n.mark("close") }
func (n *recorder) Owner() bool          { return true }
func (n *recorder) WithEnv(run func(WindowEnv) error) error {
	if err := n.mark("frame"); err != nil {
		return err
	}
	defer n.mark("pop")
	return run(n)
}
func (n *recorder) SDK() int { n.mark("sdk"); return n.sdk }
func (n *recorder) CurrentWindowMetrics(m Ref) (Ref, error) {
	return 10, n.mark(fmt.Sprint("current ", m))
}
func (n *recorder) Bounds(r Ref) (Ref, error) {
	if n.duringBounds != nil {
		n.duringBounds()
	}
	return 11, n.mark(fmt.Sprint("bounds ", r))
}
func (n *recorder) Width(r Ref) (int32, error)        { return 420, n.mark(fmt.Sprint("width ", r)) }
func (n *recorder) Height(r Ref) (int32, error)       { return 900, n.mark(fmt.Sprint("height ", r)) }
func (n *recorder) DefaultDisplay(m Ref) (Ref, error) { return 12, n.mark(fmt.Sprint("display ", m)) }
func (n *recorder) NewDisplayMetrics() (Ref, error)   { return 13, n.mark("new") }
func (n *recorder) RealMetrics(d, m Ref) error        { return n.mark(fmt.Sprint("real ", d, m)) }
func (n *recorder) WidthPixels(r Ref) (int32, error)  { return 900, n.mark(fmt.Sprint("x ", r)) }
func (n *recorder) HeightPixels(r Ref) (int32, error) { return 420, n.mark(fmt.Sprint("y ", r)) }

func newFakeBackend() (*Backend, *recorder) {
	n := &recorder{fake: &fake{live: map[Ref]bool{}}, sdk: 30}
	return &Backend{Native: n, Glue: New("org.example", n), Events: &Events{}}, n
}
func (n *recorder) check(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(n.order, want) {
		t.Fatalf("calls %q, want %q", n.order, want)
	}
	n.order = nil
}

func TestCallbackOrderAndStickyExit(t *testing.T) {
	b, n := newFakeBackend()
	n.polls = []int{PipeIdent, InputIdent, -3, 99}
	n.records = []Record{{Started, -5}}
	l, err := b.Attach()
	if err != nil {
		t.Fatal(err)
	}
	proxy := l.CreateProxy().Clone()
	turn := 0
	deadline := tao.Instant{} // over already
	code, err := l.RunReturn(func(e tao.Event, target *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if target == nil {
			t.Fatal("no target")
		}
		switch ev := e.(type) {
		case tao.EventNewEvents:
			turn++
			n.mark(fmt.Sprintf("%T", ev.Cause))
			switch turn {
			case 1:
				*flow = tao.ControlFlowWait{}
			case 2:
				*flow = tao.ControlFlowWaitUntil{Instant: deadline}
			case 3:
				cause := ev.Cause.(tao.StartCauseWaitCancelled)
				if cause.RequestedResume == nil || *cause.RequestedResume != deadline {
					t.Fatal(cause)
				}
				*flow = tao.ControlFlowPoll{}
			case 4:
				*flow = tao.ControlFlowExitWithCode{Code: 19}
			}
			proxy.SendEvent(turn)
		case tao.EventWindow:
			n.mark(fmt.Sprintf("%T %s", ev.Event, ev.WindowId.Inner()))
			proxy.SendEvent("nested")
		case tao.EventUser:
			n.mark(fmt.Sprint("user ", ev.Event))
		default:
			n.mark(fmt.Sprintf("%T", e))
		}
		if _, ok := (*flow).(tao.ControlFlowExitWithCode); ok && turn == 4 {
			if _, first := e.(tao.EventNewEvents); !first {
				*flow = tao.ControlFlowWait{}
			}
		}
	})
	if err != nil || code != 19 {
		t.Fatal(code, err)
	}
	l.Close()
	l.Close()
	if err := proxy.SendEvent(42); err != nil {
		t.Fatal(err)
	}
	n.check(t, "attach",
		"tao.StartCauseInit", "wake", "tao.EventMainEventsCleared", "tao.EventRedrawEventsCleared", "poll -1ns",
		"tao.StartCauseWaitCancelled", "wake", "read", "tao.WindowEventStarted -5", "wake", "user 1", "user 2", "user nested", "tao.EventMainEventsCleared", "tao.EventRedrawEventsCleared", "poll 0s",
		"tao.StartCauseWaitCancelled", "wake", "user 3", "tao.EventMainEventsCleared", "tao.EventRedrawEventsCleared", "poll 0s",
		"tao.StartCausePoll", "wake", "user 4", "tao.EventMainEventsCleared", "tao.EventRedrawEventsCleared", "poll 0s", "tao.EventLoopDestroyed", "close")
}

func TestRunningSetAndLifecycle(t *testing.T) {
	b, n := newFakeBackend()
	if err := b.Glue.OnCreate(n, 1, "main", 1, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []Kind{Resized, Started, Resized, RedrawNeeded, Focused, Unfocused, Pause, Resume, Stopped, Resized, RedrawNeeded, LowMemory, ContentRectChanged, Created, Started, Destroyed, RedrawNeeded} {
		n.records = append(n.records, Record{kind, 1})
		n.polls = append(n.polls, PipeIdent)
	}
	n.polls = append(n.polls, -3)
	l, err := b.Attach()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var trace []string
	var cleared bool
	_, err = l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		switch v := e.(type) {
		case tao.EventNewEvents:
			cleared = false
		case tao.EventMainEventsCleared:
			cleared = true
			if len(n.records) == 0 {
				*flow = tao.ControlFlowExit
			}
		case tao.EventWindow:
			if v.WindowId.Inner() != WindowId(1) {
				t.Fatal(v)
			}
			if r, ok := v.Event.(tao.WindowEventResized); ok {
				if !cleared || r.Size.Width != 420 {
					t.Fatal(v)
				}
			} else if cleared {
				t.Fatal(v)
			}
			trace = append(trace, strings.TrimPrefix(fmt.Sprintf("%T", v.Event), "tao.WindowEvent"))
		case tao.EventRedrawRequested:
			if !cleared {
				t.Fatal("early redraw")
			}
			trace = append(trace, "Redraw")
		}
	})
	if err != nil || strings.Join(trace, " ") != "Started Resized Redraw Focused Focused Suspended Resumed Stopped Started Destroyed" || len(l.running) != 0 {
		t.Fatal(trace, err)
	}
}

func TestWindowLifetimeAndMetrics(t *testing.T) {
	b, n := newFakeBackend()
	newWindow := func(attrs any) *Window {
		w, err := b.NewWindow(nil, tao.WindowAttributes{}, attrs)
		if err != nil {
			t.Fatal(err)
		}
		return w.(*Window)
	}
	if _, err := b.NewWindow(nil, tao.WindowAttributes{}, nil); !errors.Is(err, ErrNoAvailableActivity) {
		t.Fatal(err)
	}
	if err := b.Glue.OnCreate(n, 1, "main", 1, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	w := newWindow(nil)
	if w.ActivityName() != "main" || w.Id() != WindowId(1) || w.Theme() != tao.ThemeLight || w.ContentRect() != (Rect{}) || w.Config().Density != nil || w.ScaleFactor() != 1 {
		t.Fatal(w)
	}
	if w.InnerSize() != (dpi.PhysicalSize{Width: 420, Height: 900}) {
		t.Fatal("current size")
	}
	n.check(t, "frame", "sdk", "current 3", "bounds 10", "width 11", "height 11", "pop")
	n.sdk = 29
	if w.OuterSize() != (dpi.PhysicalSize{Width: 900, Height: 420}) {
		t.Fatal("legacy size")
	}
	n.check(t, "frame", "sdk", "display 3", "new", "real 12 13", "x 13", "y 13", "pop")
	n.sdk = 30
	n.failAt = "bounds 10"
	if w.InnerSize() != (dpi.PhysicalSize{}) {
		t.Fatal("unexpected fallback")
	}
	n.check(t, "frame", "sdk", "current 3", "bounds 10", "pop")
	n.failAt = ""
	attrs := PlatformSpecificWindowBuilderAttributes{}.WithActivityName("Next")
	if _, err := b.NewWindow(nil, tao.WindowAttributes{}, attrs.WithCreatedByActivityName("missing")); !errors.Is(err, ErrNoAvailableActivity) {
		t.Fatal(err)
	}
	n.launch = func() {
		if err := b.Glue.OnCreate(n, 2, "Next", 4, 5, 6, 0); err != nil {
			t.Fatal(err)
		}
	}
	next := newWindow(attrs.WithCreatedByActivityName("main"))
	if next.Id() != WindowId(2) || next.ActivityName() != "Next" {
		t.Fatal(next)
	}
	if r, err := next.RawWindowHandleRWH05(n); err != nil || r != 6 {
		t.Fatal(r, err)
	}
	// The second activity still measures the main display.
	n.order = nil
	next.OuterSize()
	n.check(t, "frame", "sdk", "current 3", "bounds 10", "width 11", "height 11", "pop")
	b.Glue.OnDestroy(n, 1, true)
	if err := b.Glue.OnCreate(n, 1, "main", 7, 8, 9, 0); err != nil {
		t.Fatal(err)
	}
	if r, err := w.RawWindowHandleRWH04(n); err != nil || r != 9 {
		t.Fatal(r, err)
	}
	n.duringBounds = func() { b.Glue.OnDestroy(n, 1, false) }
	if w.InnerSize().Width != 420 {
		t.Fatal("local reference lost")
	}
	if err := b.Glue.OnCreate(n, 1, "replacement", 10, 11, 12, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RawWindowHandleRWH06(n); err == nil {
		t.Fatal("stale handle revived")
	}
}

type intentFake struct {
	*recorder
	action, kind, text, data, stream string
	clips                            []string
}

func (i intentFake) Action() (string, error)     { return i.action, i.mark("action") }
func (i intentFake) MIME() string                { i.mark("mime"); return i.kind }
func (i intentFake) Text() string                { i.mark("text"); return i.text }
func (i intentFake) ClipURIs() ([]string, error) { return i.clips, i.mark("clips") }
func (i intentFake) Stream() (string, error)     { return i.stream, i.mark("stream") }
func (i intentFake) Data() string                { i.mark("data"); return i.data }

func TestIntentFilteringAndDrain(t *testing.T) {
	b, n := newFakeBackend()
	i := intentFake{recorder: n, action: "android.intent.action.MAIN"}
	send := func() {
		if err := b.Events.HandleIntent(n, i); err != nil {
			t.Fatal(err)
		}
	}
	send()
	n.check(t, "action")
	i.action = "android.intent.action.VIEW"
	i.data = "https://example.org/entry"
	i.clips = []string{i.data, "content://item/1", "bad"}
	i.stream = "content://item/1"
	send()
	n.check(t, "action", "mime", "clips", "stream", "data", "write")
	i.action = "android.intent.action.SEND_MULTIPLE"
	i.kind = "text/plain"
	i.text = "hi? 한글%&"
	i.stream = ""
	i.clips = nil
	send()
	n.check(t, "action", "mime", "text", "clips", "stream", "write")
	i.action = "android.intent.action.SEND"
	i.text = i.data
	send()
	n.check(t, "action", "mime", "text", "clips", "stream", "write")
	n.polls = []int{PipeIdent, PipeIdent, PipeIdent, -3}
	l, err := b.Attach()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var got []string
	var opened int
	_, err = l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if ev, ok := e.(tao.EventOpened); ok {
			opened++
			for _, u := range ev.URLs {
				got = append(got, u.String())
			}
		}
		if len(n.records) == 0 {
			*flow = tao.ControlFlowExit
		}
	})
	slices.Sort(got)
	if err != nil || opened != 1 || !slices.Equal(got, []string{"content://item/1", "data:text/plain,hi%3F%20%ED%95%9C%EA%B8%80%25%26", i.data, i.data}) {
		t.Fatal(got, opened, err)
	}
}

func TestNativeFailuresAndProxyWake(t *testing.T) {
	for _, call := range []string{"attach", "poll 0s", "read"} {
		b, n := newFakeBackend()
		n.failAt = call
		n.polls = []int{PipeIdent}
		loop, err := b.NewEventLoop(nil)
		if err == nil {
			b.Exit = func(_ int32, e error) { err = e }
			loop.Run(func(tao.Event, *tao.EventLoopWindowTarget, *tao.ControlFlow) {})
			loop.Close()
		}
		if err == nil || err.Error() != call {
			t.Fatal(call, err)
		}
	}
}

func TestAndroidQuirks(t *testing.T) {
	b, n := newFakeBackend()
	if err := b.Glue.OnCreate(n, 1, "main", 1, 2, 3, 0); err != nil {
		t.Fatal(err)
	}
	l, err := b.Attach()
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	target := tao.NewEventLoopWindowTarget(l.WindowTarget())
	w, err := tao.NewWindow(b, &target)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if w.Title() != "" || w.IsFocused() || w.IsVisible() || w.IsResizable() || w.IsMinimizable() || w.IsMaximizable() || w.IsClosable() || w.IsMaximized() || w.IsMinimized() || w.IsDecorated() || w.IsAlwaysOnTop() {
		t.Fatal("ignored flags changed")
	}
	if w.DragWindow() == nil || w.SetCursorGrab(true) == nil || w.SetIgnoreCursorEvents(true) == nil {
		t.Fatal("unsupported command")
	}
	if _, err := w.InnerPosition(); err == nil {
		t.Fatal("position")
	}
	if _, ok := w.MonitorFromPoint(0, 0); ok {
		t.Fatal("point")
	}
	primary, ok := w.PrimaryMonitor()
	if !ok || len(w.AvailableMonitors()) != 1 {
		t.Fatal("no display")
	}
	modes := primary.VideoModes()
	defer modes[0].Close()
	if len(modes) != 1 || modes[0].BitDepth() != 32 || modes[0].RefreshRate() != 60 || modes[0].Size() != w.InnerSize() {
		t.Fatal(modes)
	}
	if code, ok := b.KeyCodeToScancode(tao.KeyCode{}); ok || code != 0 {
		t.Fatal(code)
	}
	if !b.KeyCodeFromScancode(42).Equal(tao.KeyCode{}) {
		t.Fatal("scancode")
	}
}

type pipeHooks struct {
	*recorder
	b *Backend
}

func (h pipeHooks) Lifecycle(id ActivityID, kind string) {
	if err := h.b.Events.Lifecycle(h.recorder, id, kind); err != nil {
		panic(err)
	}
}

func TestA1ToPipe(t *testing.T) {
	b, n := newFakeBackend()
	g := New("org.example", pipeHooks{n, b})
	for _, id := range []ActivityID{1, 2} {
		r := Ref(id * 10)
		if err := g.OnCreate(n, id, "Main", r, r+1, r+2, 0); err != nil {
			t.Fatal(err)
		}
		g.OnStart(id)
		g.OnResume(id)
	}
	g.OnWindowFocusChanged(2, true)
	g.OnWindowFocusChanged(2, false)
	g.OnPause(2)
	g.OnStop(2)
	g.OnDestroy(n, 2, true)
	if err := g.OnCreate(n, 2, "Main", 30, 31, 32, 0); err != nil {
		t.Fatal(err)
	}
	g.OnStart(2)
	g.OnResume(2)
	g.OnLowMemory()
	g.OnDestroy(n, 2, false)
	g.OnResume(1)
	want := []Record{{Started, 1}, {Started, 2}, {Focused, 2}, {Unfocused, 2}, {Pause, 2}, {Stopped, 2}, {Started, 2}, {Resume, 2}, {LowMemory, 0}, {Destroyed, 2}, {Resume, 1}}
	if !slices.Equal(n.records, want) {
		t.Fatal(n.records)
	}
}
