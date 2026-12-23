// SPDX-License-Identifier: Apache-2.0 OR MIT

package runtimetest

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func fakeSubject(f *Fake) Subject {
	s := Subject{
		Type:   f,
		GOOS:   f.goos(),
		Queued: func(r rt.Runtime) int { return r.(*FakeRuntime).Queued() },
		SendWebviewEvent: func(r rt.Runtime, v rt.DetachedWebview) {
			_ = r.(*FakeRuntime).SendWebviewEvent(v, rt.WebviewEventDragDrop{Event: rt.DragDropEventLeave{}})
		},
	}
	if mobile(f.goos()) {
		s.Turn = func(r rt.Runtime, callback func(rt.RunEvent)) error { return r.(*FakeRuntime).Turn(callback) }
	}
	return s
}

func TestFakeKeepsTheContract(t *testing.T) {
	for _, goos := range []string{"darwin", "windows", "linux", "ios", "android"} {
		t.Run(goos, func(t *testing.T) { Check(t, fakeSubject(&Fake{GOOS: goos})) })
	}
	// As a runtime of which nothing more is known.
	t.Run("plain", func(t *testing.T) { Check(t, Subject{Type: &Fake{GOOS: "darwin"}, GOOS: "darwin"}) })
	if names := Rules(); len(names) != len(rules) || names[0] != "Create" {
		t.Errorf("%q", names)
	}
}

func newRuntime(t *testing.T, f *Fake) *FakeRuntime {
	t.Helper()
	r, err := f.New(rt.RuntimeInitArgs{})
	if err != nil {
		t.Fatal(err)
	}
	return r.(*FakeRuntime)
}

func newWindow(t *testing.T, f *Fake, r *FakeRuntime) (rt.DetachedWindow, rt.DetachedWebview) {
	t.Helper()
	config := tauriutils.DefaultWindowConfig()
	x, y := 1.0, 2.0
	config.Title, config.X, config.Y = "main", &x, &y
	pending, err := rt.NewPendingWindow(f.NewWindowBuilderWithConfig(&config), "main")
	if err != nil {
		t.Fatal(err)
	}
	view, err := rt.NewPendingWebview(rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), "view")
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.CreateWindow(pending.SetWebview(view), nil)
	if err != nil {
		t.Fatal(err)
	}
	return w, w.Webview.Webview
}

// TestFakeState: setters change what the getters and the State say.
func TestFakeState(t *testing.T) {
	guitest.Headless(t, "Fake has no windows")
	f := &Fake{}
	r := newRuntime(t, f)
	w, view := newWindow(t, f, r)
	d := w.Dispatcher
	var events []rt.RunEvent
	if err := r.Turn(func(e rt.RunEvent) { events = append(events, e) }); err != nil {
		t.Fatal(err)
	}
	events = nil

	was, err := r.WindowState(w.ID)
	if err != nil || was.Title != "main" || was.Position != (dpi.PhysicalPosition{X: 1, Y: 2}) || was.Size != (dpi.PhysicalSize{Width: 800, Height: 600}) || !was.Resizable {
		t.Fatalf("%+v, %v", was, err)
	}
	theme := tauriutils.ThemeDark
	for _, err := range []error{
		d.SetTitle("t"), d.SetPosition(dpi.LogicalPosition{X: 3, Y: 4}), d.SetSize(dpi.LogicalSize{Width: 5, Height: 6}),
		d.SetResizable(false), d.SetMaximizable(false), d.SetMinimizable(false), d.SetClosable(false),
		d.SetEnabled(false), d.SetDecorations(false), d.SetFocusable(false), d.SetFocus(), d.Hide(),
		d.Maximize(), d.Minimize(), d.SetAlwaysOnTop(true), d.SetTheme(&theme),
		d.SetFullscreenOnMonitor(dpi.PhysicalPositionF64{X: 1, Y: 1}), d.SetIcon(rt.Icon{}),
		d.SetMinSize(dpi.LogicalSize{Width: 1}), d.SetMaxSize(dpi.LogicalSize{Width: 9}),
		d.SetSizeConstraints(rt.WindowSizeConstraints{MinWidth: dpi.LogicalPixelUnit{}}), d.SetBackgroundColor(&tauriutils.Color{}),
	} {
		if err != nil {
			t.Error(err)
		}
	}
	got, _ := r.WindowState(w.ID)
	want := State{
		Title: "t", Theme: &theme, Icon: &rt.Icon{}, Position: dpi.PhysicalPosition{X: 3, Y: 4}, Size: dpi.PhysicalSize{Width: 5, Height: 6},
		MinSize: dpi.LogicalSize{Width: 1}, MaxSize: dpi.LogicalSize{Width: 9},
		Constraints: rt.WindowSizeConstraints{MinWidth: dpi.LogicalPixelUnit{}}, Background: &tauriutils.Color{},
		Fullscreen: true, Maximized: true, Minimized: true, Focused: true, AlwaysOnTop: true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if title, _ := d.Title(); title != "t" {
		t.Errorf("title %q", title)
	}
	if got, _ := d.Theme(); got != theme {
		t.Errorf("theme %v", got)
	}
	if len(events) != 2 {
		t.Errorf("%v, want a move and a resize", events)
	}

	v := view.Dispatcher
	bounds := rt.Rect{Position: dpi.LogicalPosition{X: 1}, Size: dpi.LogicalSize{Width: 2}}
	v.OpenDevtools()
	for _, err := range []error{v.SetBounds(bounds), v.SetCookie(rt.Cookie{Name: "a"}), v.SetCookie(rt.Cookie{Name: "b"}), v.DeleteCookie(rt.Cookie{Name: "a"})} {
		if err != nil {
			t.Error(err)
		}
	}
	if got, _ := v.Bounds(); got != bounds {
		t.Errorf("bounds %v", got)
	}
	if cookies, _ := v.Cookies(); len(cookies) != 1 || cookies[0].Name != "b" {
		t.Errorf("cookies %v", cookies)
	}
	if open, _ := v.IsDevtoolsOpen(); !open {
		t.Error("the devtools are closed")
	}

	// The events of the system.
	events = nil
	_ = r.SendRunEvent(rt.RunEventReopen{HasVisibleWindows: true})
	_ = r.SendWindowEvent(w.ID, rt.WindowEventFocused{Focused: true})
	if len(events) != 2 || events[0] != rt.RunEvent(rt.RunEventReopen{HasVisibleWindows: true}) {
		t.Errorf("events %v", events)
	}
	_ = r.SendWindowEvent(w.ID, rt.WindowEventCloseRequested{})
	if _, err := d.Title(); err == nil {
		t.Error("the close button does not close the window")
	}
	if err := r.SendWebviewEvent(rt.DetachedWebview{}, rt.WebviewEventDragDrop{}); err == nil {
		t.Error("an event of a webview that is none")
	}
	f.TakeLog()
	_ = r.Turn(func(rt.RunEvent) {})
	if _, err := r.WindowState(w.ID); !errors.Is(err, rt.WindowNotFoundError{}) {
		t.Errorf("the state of a destroyed window: %v", err)
	}
}

// TestFakeHasEverything calls every method with zero values: none is missing, crashes or hangs, before
// and after the end.
func TestFakeHasEverything(t *testing.T) {
	guitest.Headless(t, "Fake has no windows")
	for _, goos := range []string{"darwin", "windows", "linux", "ios", "android"} {
		exits := 0
		f := &Fake{GOOS: goos, Exit: func(int32) { exits++ }}
		r := newRuntime(t, f)
		w, view := newWindow(t, f, r)
		builder := f.NewWindowBuilder()
		for _, v := range []any{builder, r.Handle(), r.CreateProxy(), view.Dispatcher, w.Dispatcher, r} {
			value := reflect.ValueOf(v)
			for i := range value.NumMethod() {
				if m := value.Type().Method(i); m.Name != "Run" && m.Name != "RunReturn" {
					callZero(value.Method(i))
				}
			}
		}
		if len(f.TakeLog()) == 0 {
			t.Error("nothing in the log")
		}
		r = newRuntime(t, f)
		w, _ = newWindow(t, f, r)
		_ = w.Dispatcher.Destroy()
		if err := r.Run(func(rt.RunEvent) {}); err != nil || exits != 1 {
			t.Errorf("%v, %d exits", err, exits)
		}
		if got := f.TakeLog(); !slices.Equal(got, []string{"builder of main released"}) {
			t.Errorf("%q", got)
		}
		_, err := f.NewAnyThread(rt.RuntimeInitArgs{})
		if want := goos == "windows" || goos == "linux"; (err == nil) != want {
			t.Errorf("%s: NewAnyThread: %v", goos, err)
		}
	}
}

func callZero(f reflect.Value) {
	var args []reflect.Value
	for i := range f.Type().NumIn() {
		args = append(args, reflect.Zero(f.Type().In(i)))
	}
	if f.Type().IsVariadic() {
		args = args[:len(args)-1]
	}
	f.Call(args)
}

func TestFakeBuilder(t *testing.T) {
	f := &Fake{}
	b := f.NewWindowBuilder().Title("a")
	c := b.Clone()
	c.Title("b").Close()
	c.Close()
	if got := f.TakeLog(); !slices.Equal(got, []string{"builder of b released"}) {
		t.Errorf("%q", got)
	}
	if b.HasIcon() {
		t.Error("an icon")
	}
	b, err := b.Icon(rt.Icon{RGBA: make([]byte, 4), Width: 1, Height: 1})
	if err != nil || !b.HasIcon() {
		t.Error("no icon", err)
	}
	theme := tauriutils.ThemeDark
	if got := b.Theme(&theme).GetTheme(); got == nil || *got != theme {
		t.Errorf("theme %v", got)
	}
}
