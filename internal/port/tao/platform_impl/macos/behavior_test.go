package macos

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

const titled = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable

func equal[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func TestCreationWithEveryAttribute(t *testing.T) {
	f := newFake(t)
	parent := f.window()
	defer parent.Close()
	a, p := attributes(), DefaultPlatformSpecificWindowBuilderAttributes()
	creations["everything"](f, &a, &p)
	p.Parent = parent.NSWindow()
	f.since()
	w, err := NewWindow(a, p)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	log := f.since()
	wantOrder(t, log,
		"Init window", "WindowSetReleasedWhenClosed window false", "WindowSetTitle window t",
		"WindowSetAcceptsMouseMovedEvents window true", "WindowSetTitlebarAppearsTransparent window true",
		"WindowSetTitleVisibility window 1", "WindowSetMovableByWindowBackground window true",
		"WindowSetLevel window 5", "WindowSetSharingType window 0", "WindowSetResizeIncrements window {10 20}",
		"WindowAddChildWindow window window 1", "SetAllowsAutomaticWindowTabbing false",
		"WindowSetTabbingIdentifier window tab", "WindowSetHasShadow window false",
		"Init view", "ViewObserveFrameChanges view", "WindowSetContentView window view",
		"WindowSetInitialFirstResponder window view", "NewInputContext view", "WindowSetOpaque window false",
		"WindowSetBackgroundColor window color", "WindowSetMinSize", "WindowSetMaxSize",
		"WindowRegisterForDraggedFilenames window", "Init delegate",
		"AppSetAppearanceNamed NSAppearanceNameDarkAqua", "WindowSetDelegate window delegate",
		"ObserveThemeChanges delegate", "WindowSetCollectionBehavior window 1", "WindowMakeKeyAndOrderFront window")
	for _, never := range []string{"WindowCenter", "ViewSetWantsBestResolutionOpenGLSurface"} {
		if contains(log, never) {
			t.Errorf("%s was called", never)
		}
	}
	f.drain()
	n := f.native(w)
	equal(t, "style", n.style, NSWindowStyleMaskTitled|NSWindowStyleMaskFullSizeContentView)
	for _, b := range []NSWindowButton{NSWindowCloseButton, NSWindowMiniaturizeButton, NSWindowZoomButton} {
		equal(t, "button hidden", f.objects[n.buttons[b]].hidden, true)
	}
	equal(t, "zoom enabled", f.objects[n.buttons[NSWindowZoomButton]].enabled, false)
	equal(t, "theme", w.Theme(), tao.ThemeDark)
	equal(t, "traffic lights", *views[n.content].trafficLightInset, dpi.LogicalPosition{X: 12, Y: 13})
}

// TestCreationPosition: the position is the top left corner, y goes down from the main screen.
func TestCreationPosition(t *testing.T) {
	f := newFake(t)
	w := f.window(func(a *tao.WindowAttributes) {
		a.Position = dpi.LogicalPosition{X: 1500, Y: 100}
		a.Decorations = false
	})
	defer w.Close()
	equal(t, "frame", f.native(w).frame, NSRect{NSPoint{1500, 900 - 100 - 400}, NSSize{600, 400}})
	equal(t, "style", f.native(w).style, NSWindowStyleMaskBorderless|NSWindowStyleMaskResizable|NSWindowStyleMaskMiniaturizable)
	position, err := w.OuterPosition()
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "position", position, dpi.PhysicalPosition{X: 1500, Y: 100}) // scale 1 there
	w.SetOuterPosition(dpi.LogicalPosition{X: 10, Y: 20})
	equal(t, "top left", f.native(w).frame.Origin, NSPoint{10, 900 - 20 - 400})
	position, _ = w.OuterPosition()
	equal(t, "position", position, dpi.PhysicalPosition{X: 20, Y: 40}) // scale 2
}

func TestCreationFailures(t *testing.T) {
	for name, c := range map[string]struct {
		fail string
		want string
	}{
		"window":   {"Init window", "the window cannot be created"},
		"view":     {"Init view", "the view cannot be created"},
		"delegate": {"Init delegate", "the window delegate cannot be created"},
		"screen":   {"MainScreen", errNoScreen.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.fail[c.fail] = true
			w, err := NewWindow(attributes(), DefaultPlatformSpecificWindowBuilderAttributes())
			if w != nil || err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("NewWindow returned %v, %v", w, err)
			}
		})
	}
	t.Run("closed video mode", func(t *testing.T) {
		f := newFake(t)
		mode := f.exclusive(1)
		mode.Exclusive.Close()
		_, err := NewWindow(attributes(func(a *tao.WindowAttributes) { a.Fullscreen = mode }), DefaultPlatformSpecificWindowBuilderAttributes())
		if !errors.Is(err, ErrVideoModeClosed) {
			t.Error(err)
		}
	})
	t.Run("monitor gone", func(t *testing.T) {
		f := newFake(t)
		f.monitors[1].gone = true
		_, err := NewWindow(attributes(func(a *tao.WindowAttributes) {
			a.Fullscreen = borderless(ptr(tao.NewMonitorHandle(MonitorHandle{2})))
		}), DefaultPlatformSpecificWindowBuilderAttributes())
		if !errors.Is(err, ErrMonitorGone) {
			t.Error(err)
		}
	})
	t.Run("other thread", func(t *testing.T) {
		f := newFake(t)
		f.threads = true
		done := make(chan error)
		go func() {
			_, err := NewWindow(attributes(), DefaultPlatformSpecificWindowBuilderAttributes())
			done <- err
		}()
		if err := <-done; !errors.Is(err, errNotMainThread) {
			t.Error(err)
		}
	})
}

// TestInitReturnsAnotherObject: Objective-C allows init to do that.
func TestInitReturnsAnotherObject(t *testing.T) {
	f := newFake(t)
	for _, kind := range []string{"window", "view", "delegate"} {
		f.fail["Init "+kind+" moves"] = true
	}
	w := f.window()
	w.SetMaximizable(false)
	w.SetCursorVisible(false)
	equal(t, "maximizable", w.IsMaximizable(), false)
	w.Close()
}

func TestFullscreenOrder(t *testing.T) {
	steps := map[string]func(*fake) *tao.Fullscreen{
		"none":       func(*fake) *tao.Fullscreen { return nil },
		"borderless": func(*fake) *tao.Fullscreen { return borderless(nil) },
		"exclusive":  func(f *fake) *tao.Fullscreen { return f.exclusive(1) },
	}
	fadeIn := []string{"DisplayAcquireFadeReservation 5", "DisplayFade 0.3 0 1 true", "DisplayCapture 1",
		"DisplaySetMode 1", "DisplayFade 0.6 1 0 false", "DisplayReleaseFadeReservation"}
	for _, c := range []struct {
		from, to string
		want     []string
	}{
		{"none", "borderless", []string{"WindowSetLevel window 0", "WindowToggleFullScreen window"}},
		{"borderless", "none", []string{"WindowSetLevel window 0", "WindowToggleFullScreen window", "WindowSetStyleMask window 15", "WindowMakeFirstResponder window view"}},
		{"none", "exclusive", append(slices.Clone(fadeIn), "WindowSetLevel window 0", "WindowToggleFullScreen window")},
		{"exclusive", "none", []string{"DisplayRestorePermanentConfiguration", "DisplayRelease 1", "WindowSetLevel window 0", "WindowToggleFullScreen window"}},
		{"borderless", "exclusive", append(append([]string{"AppPresentationOptions"}, fadeIn...),
			"AppPresentationOptions", "AppSetPresentationOptions 1034", "WindowSetLevel window 2147483647")},
		{"exclusive", "borderless", []string{"AppSetPresentationOptions 1029", "DisplayRestorePermanentConfiguration", "DisplayRelease 1", "WindowSetLevel window 0"}},
	} {
		t.Run(c.from+" to "+c.to, func(t *testing.T) {
			f := newFake(t)
			w := f.window()
			defer w.Close()
			from, to := steps[c.from](f), steps[c.to](f)
			defer closeFullscreen(from)
			defer closeFullscreen(to)
			if err := w.SetFullscreen(from); err != nil {
				t.Fatal(err)
			}
			f.drain()
			f.since()
			if err := w.SetFullscreen(to); err != nil {
				t.Fatal(err)
			}
			got := w.Fullscreen()
			if !got.Equal(to) {
				t.Errorf("Fullscreen is %v", got)
			}
			closeFullscreen(got)
			f.drain()
			log := f.since()
			wantOrder(t, log, c.want...)
			equal(t, "native fullscreen", f.native(w).fullscreen, to != nil)
			if (c.from == "none") == (c.to == "none") && contains(log, "WindowToggleFullScreen") {
				t.Error("toggled between two fullscreen modes")
			}
			if err := w.SetFullscreen(nil); err != nil {
				t.Fatal(err)
			}
			f.drain()
			equal(t, "style after", f.native(w).style, titled)
			equal(t, "frame after", f.native(w).frame.Size, NSSize{600, 428})
			equal(t, "options after", f.options, 0)
		})
	}
}

func TestFullscreenOnOtherMonitorMovesFirst(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	f.since()
	if err := w.SetFullscreen(borderless(ptr(tao.NewMonitorHandle(MonitorHandle{2})))); err != nil {
		t.Fatal(err)
	}
	f.drain()
	wantOrder(t, f.since(), "WindowSetFrameTopLeftPoint window {1440 900}", "WindowToggleFullScreen")
	equal(t, "frame", f.native(w).frame, f.cocoaFrame(f.monitors[1]))
}

// TestFullscreenOfUndecoratedWindow: the title bar is only there for the transition.
func TestFullscreenOfUndecoratedWindow(t *testing.T) {
	f := newFake(t)
	w := f.window(func(a *tao.WindowAttributes) { a.Decorations = false })
	defer w.Close()
	before := *f.native(w)
	_ = w.SetFullscreen(borderless(nil))
	f.since()
	f.drain()
	wantOrder(t, f.since(), "WindowSetStyleMask window 9", "WindowToggleFullScreen")
	_ = w.SetFullscreen(nil)
	f.drain()
	equal(t, "style", f.native(w).style, before.style)
	equal(t, "frame", f.native(w).frame, before.frame)
}

func TestChangesDuringFullscreenWaitForItsEnd(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	_ = w.SetFullscreen(borderless(nil))
	f.drain()
	f.since()
	w.SetResizable(false)
	w.SetDecorations(false)
	if log := f.since(); contains(log, "WindowSetStyleMask") {
		t.Errorf("the style was changed: %v", log)
	}
	_ = w.SetFullscreen(nil)
	f.drain()
	equal(t, "resizable", w.IsResizable(), false)
}

// TestFullscreenInTransition: the last wish counts, after the transition.
func TestFullscreenInTransition(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	_ = w.SetFullscreen(borderless(nil))
	f.step() // in transition now
	f.since()
	mode := f.exclusive(1)
	defer mode.Exclusive.Close()
	_ = w.SetFullscreen(mode)
	_ = w.SetFullscreen(nil)
	if log := f.since(); contains(log, "WindowToggleFullScreen") || contains(log, "DisplayCapture") {
		t.Errorf("not waited: %v", log)
	}
	f.drain()
	if w.Fullscreen() != nil || f.native(w).fullscreen {
		t.Error("still in fullscreen")
	}
}

// TestFullscreenInsideItself: the application answers an event of the change with another
// change. Upstream runs it after the first one, and so does this.
func TestFullscreenInsideItself(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	f.onCall = func(_ int, name string) {
		if name == "WindowSetFrameTopLeftPoint" {
			f.onCall = nil
			if err := w.SetFullscreen(nil); err != nil {
				t.Error(err)
			}
			equal(t, "simple", w.SetSimpleFullscreen(true), false)
		}
	}
	if err := w.SetFullscreen(borderless(ptr(tao.NewMonitorHandle(MonitorHandle{2})))); err != nil {
		t.Fatal(err)
	}
	if w.Fullscreen() != nil {
		t.Error("the later wish is lost")
	}
}

func TestFullscreenFailures(t *testing.T) {
	for name, fail := range map[string]string{"capture": "DisplayCapture", "mode": "DisplaySetMode"} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			w := f.window()
			defer w.Close()
			mode := f.exclusive(1)
			defer mode.Exclusive.Close()
			f.fail[fail] = true
			var code OsError
			if err := w.SetFullscreen(mode); !errors.As(err, &code) || code.CGError != 1000 {
				t.Errorf("SetFullscreen returned %v", err)
			}
			if w.Fullscreen() != nil || len(f.captured) != 0 {
				t.Error("the state has changed")
			}
			f.since()
			f.drain()
			if contains(f.since(), "WindowToggleFullScreen") {
				t.Error("toggled all the same")
			}
		})
	}
	t.Run("no fade", func(t *testing.T) {
		f := newFake(t)
		w := f.window()
		defer w.Close()
		f.fail["fade"] = true
		f.enterExclusive(w)
		if contains(f.since(), "DisplayFade") {
			t.Error("fades without a reservation")
		}
		_ = w.SetFullscreen(nil)
	})
	t.Run("mode of the captured display", func(t *testing.T) {
		f := newFake(t)
		w := f.window()
		defer w.Close()
		f.enterExclusive(w)
		f.drain()
		modes := MonitorHandle{1}.VideoModes()
		f.fail["DisplaySetMode"] = true
		if err := w.SetFullscreen(&tao.Fullscreen{Exclusive: &modes[1]}); err == nil {
			t.Error("no error")
		}
		equal(t, "captured", f.captured[1], true)
		for i := range modes {
			modes[i].Close()
		}
		if err := w.SetFullscreen(nil); err != nil {
			t.Error(err)
		}
	})
	t.Run("release", func(t *testing.T) {
		for name, to := range map[string]*tao.Fullscreen{"none": nil, "borderless": borderless(nil)} {
			f := newFake(t)
			w := f.window()
			f.enterExclusive(w)
			f.drain()
			options := f.options
			f.fail["DisplayRelease"] = true
			if err := w.SetFullscreen(to); err == nil {
				t.Error(name, "no error")
			}
			f.drain()
			equal(t, name+": native fullscreen", f.native(w).fullscreen, true)
			equal(t, name+": options", f.options, options)
			got := w.Fullscreen()
			equal(t, name+": still exclusive", got.IsExclusive(), true)
			closeFullscreen(got)

			f.fail["DisplayRelease"] = false
			if err := w.SetFullscreen(to); err != nil {
				t.Error(name, err)
			}
			f.drain()
			equal(t, name+": captured", f.captured[1], false)
			w.Close()
		}
	})
	t.Run("gone and closed", func(t *testing.T) {
		f := newFake(t)
		w := f.window()
		mode := f.exclusive(2)
		f.monitors[1].gone = true
		if err := w.SetFullscreen(mode); !errors.Is(err, ErrMonitorGone) {
			t.Error(err)
		}
		mode.Exclusive.Close()
		if err := w.SetFullscreen(mode); !errors.Is(err, ErrVideoModeClosed) {
			t.Error(err)
		}
		w.Close()
		if err := w.SetFullscreen(nil); !errors.Is(err, ErrWindowClosed) {
			t.Error(err)
		}
	})
}

// TestFullscreenFailsToEnter: after a start in fullscreen it is tried again, else given up.
func TestFullscreenFailsToEnter(t *testing.T) {
	f := newFake(t)
	f.fail["fullscreen"] = true
	tries := 0
	f.onCall = func(_ int, name string) {
		if name == "WindowToggleFullScreen" {
			if tries++; tries == 3 {
				f.fail["fullscreen"] = false
			}
		}
	}
	w := f.window(func(a *tao.WindowAttributes) { a.Fullscreen = borderless(nil) })
	defer w.Close()
	f.drain()
	equal(t, "tries", tries, 3)
	equal(t, "native fullscreen", f.native(w).fullscreen, true)
	_ = w.SetFullscreen(nil)
	f.drain()

	f.fail["fullscreen"] = true
	_ = w.SetFullscreen(borderless(nil))
	f.drain()
	equal(t, "tries", tries, 5) // one to leave, one to enter
	if w.Fullscreen() != nil {
		t.Error("the state says fullscreen")
	}
	f.fail["fullscreen"] = false
}

// TestDepartureQueuedCallsAfterClose: what waits for a window that is closed by the time it
// runs is dropped, and only that. Tauri sends it, see Departures in port/ARCHITECTURE.md.
func TestDepartureQueuedCallsAfterClose(t *testing.T) {
	for name, c := range map[string]struct {
		queue func(*fake) *Window
		call  string
	}{
		"fullscreen": {func(f *fake) *Window {
			w := f.window()
			_ = w.SetFullscreen(borderless(nil))
			return w
		}, "WindowToggleFullScreen"},
		"zoom": {func(f *fake) *Window {
			w := f.window()
			w.SetMaximized(true)
			return w
		}, "WindowZoom"},
		"second try": {func(f *fake) *Window {
			f.fail["fullscreen"] = true
			w := f.window(func(a *tao.WindowAttributes) { a.Fullscreen = borderless(nil) })
			f.step() // the toggle
			f.step() // fails
			equal(t, "waits", f.native(w).later, true)
			f.fail["fullscreen"] = false
			return w
		}, "WindowToggleFullScreen"},
	} {
		for _, closed := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s closed=%v", name, closed), func(t *testing.T) {
				f := newFake(t)
				w := c.queue(f)
				if closed {
					w.Close()
				}
				f.since()
				f.drain()
				log := f.since()
				equal(t, c.call, contains(log, c.call), !closed)
				if closed && len(log) != 0 && !slices.Equal(log, letGo) {
					t.Errorf("the closed window got %v", log)
				}
				w.Close()
			})
		}
	}
}

func TestExclusivePresentationOptions(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	f.enterExclusive(w)
	f.drain()
	equal(t, "options", f.options, NSApplicationPresentationFullScreen|NSApplicationPresentationHideDock|NSApplicationPresentationHideMenuBar)
	_ = w.SetFullscreen(nil)
}

func TestMaximize(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	f.since()
	w.SetMaximized(true)
	if contains(f.since(), "WindowZoom") {
		t.Error("zoomed before the main loop runs")
	}
	f.drain()
	wantOrder(t, f.since(), "WindowZoom")
	equal(t, "maximized", w.IsMaximized(), true)
	w.SetMaximized(true)
	f.drain()
	if contains(f.since(), "WindowZoom") {
		t.Error("zoomed twice")
	}
	w.SetMaximized(false)
	f.drain()
	equal(t, "size", f.native(w).frame.Size, NSSize{600, 428})
}

// TestMaximizeUndecorated: without a title bar zoom does nothing, so the frame is set.
func TestMaximizeUndecorated(t *testing.T) {
	f := newFake(t)
	w := f.window(func(a *tao.WindowAttributes) { a.Decorations = false })
	defer w.Close()
	before := f.native(w).frame
	f.since()
	w.SetMaximized(true)
	f.drain()
	wantOrder(t, f.since(), "MainScreen", "ScreenVisibleFrame", "WindowSetFrameDisplayAnimate window {{0 0} {1440 875}} false true")
	equal(t, "maximized", w.IsMaximized(), true)
	w.SetMaximized(false)
	f.drain()
	equal(t, "frame", f.native(w).frame, before)
}

func TestMaximizeDuringFullscreen(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	_ = w.SetFullscreen(borderless(nil))
	f.drain()
	f.since()
	w.SetMaximized(true)
	f.drain()
	if contains(f.since(), "WindowZoom") {
		t.Error("zoomed in fullscreen")
	}
	_ = w.SetFullscreen(nil)
	f.drain()
	equal(t, "maximized after", w.IsMaximized(), true)
}

func TestSizeLimits(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	top := f.native(w).frame.Origin.Y + f.native(w).frame.Size.Height
	w.SetMinInnerSize(dpi.LogicalSize{Width: 700, Height: 500})
	equal(t, "min with title bar", f.native(w).min, NSSize{700, 528})
	equal(t, "size", w.InnerSize(), dpi.PhysicalSize{Width: 1400, Height: 1000})
	equal(t, "top", f.native(w).frame.Origin.Y+f.native(w).frame.Size.Height, top)
	w.SetMinInnerSize(nil)
	equal(t, "no min", f.native(w).min, NSSize{0, 28})
	w.SetMaxInnerSize(dpi.PhysicalSize{Width: 200, Height: 100})
	equal(t, "size", w.InnerSize(), dpi.PhysicalSize{Width: 200, Height: 100})
	equal(t, "top", f.native(w).frame.Origin.Y+f.native(w).frame.Size.Height, top)
	w.SetMaxInnerSize(nil)
	equal(t, "no max", f.native(w).max, NSSize{math.MaxFloat32, math.MaxFloat32 + 28})
	w.SetInnerSizeConstraints(constraints(300, 310, 400, 410))
	equal(t, "min", f.native(w).min, NSSize{300, 338})
	equal(t, "max", f.native(w).max, NSSize{400, 438})
	equal(t, "size", w.InnerSize(), dpi.PhysicalSize{Width: 600, Height: 620})
}

// TestSizeSetInsideLimit: the first of the two frames calls the application, which wants
// another size. That one wins, as in upstream, where the application runs later.
func TestSizeSetInsideLimit(t *testing.T) {
	for name, op := range map[string]func(*Window){
		"min": func(w *Window) { w.SetMinInnerSize(dpi.LogicalSize{Width: 700, Height: 500}) },
		"max": func(w *Window) { w.SetMaxInnerSize(dpi.LogicalSize{Width: 100, Height: 100}) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			w := f.window()
			defer w.Close()
			f.onCall = func(_ int, call string) {
				if call == "WindowSetFrameDisplay" {
					f.onCall = nil
					w.SetInnerSize(dpi.LogicalSize{Width: 800, Height: 900})
				}
			}
			op(w)
			equal(t, "size", w.InnerSize(), dpi.PhysicalSize{Width: 1600, Height: 1800})
		})
	}
}

func TestSimpleFullscreen(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	before := *f.native(w)
	f.options = NSApplicationPresentationHideDock
	f.since()
	equal(t, "entered", w.SetSimpleFullscreen(true), true)
	equal(t, "entered again", w.SetSimpleFullscreen(true), false)
	wantOrder(t, f.since(), "AppPresentationOptions", "AppSetPresentationOptions 5", "WindowSetStyleMask window 14",
		"WindowSetFrameDisplay window {{0 0} {1440 900}} true", "WindowSetStyleMask window 10",
		"WindowSetStyleMask window 2", "WindowSetMovable window false")
	if err := w.SetFullscreen(borderless(nil)); err != nil || w.Fullscreen() != nil {
		t.Error("native fullscreen inside simple fullscreen")
	}
	equal(t, "left", w.SetSimpleFullscreen(false), true)
	wantOrder(t, f.since(), "AppSetPresentationOptions 2", "WindowSetFrameDisplay", "WindowSetMovable window true", "WindowSetStyleMask window 15")
	equal(t, "style", f.native(w).style, before.style)
	// Quirk of upstream: the saved rectangle is that of the content, so the window has lost
	// the height of its title bar.
	equal(t, "frame", f.native(w).frame, NSRect{before.frame.Origin, NSSize{600, 400}})

	_ = w.SetFullscreen(borderless(nil))
	equal(t, "simple inside native", w.SetSimpleFullscreen(true), false)
}

func TestSimpleFullscreenLeftInsideItself(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	f.onCall = func(_ int, name string) {
		if name == "WindowSetFrameDisplay" {
			f.onCall = nil
			equal(t, "left", w.SetSimpleFullscreen(false), true)
		}
	}
	w.SetSimpleFullscreen(true)
	n := f.native(w)
	equal(t, "style", n.style, titled)
	equal(t, "movable", n.move, true)
	equal(t, "options", f.options, 0)
}

// Quirks of upstream that are matched; see port/ARCHITECTURE.md.

func TestQuirkWindowLevels(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	w.SetAlwaysOnTop(true)
	equal(t, "level", f.native(w).level, 5) // NSFloatingWindowLevel is 3
	equal(t, "on top", w.IsAlwaysOnTop(), true)
	w.SetAlwaysOnBottom(true)
	equal(t, "level", f.native(w).level, -1)
	w.SetAlwaysOnBottom(false)
	equal(t, "level", f.native(w).level, 0)
}

func TestQuirkFirstDisplayStaysCaptured(t *testing.T) {
	f := newFake(t)
	w := f.window()
	f.enterExclusive(w)
	f.drain()
	mode := f.exclusive(2)
	defer mode.Exclusive.Close()
	if err := w.SetFullscreen(mode); err != nil {
		t.Fatal(err)
	}
	_ = w.SetFullscreen(nil)
	f.drain()
	equal(t, "display 1 captured", f.captured[1], true)
	equal(t, "display 2 captured", f.captured[2], false)
	w.Close()
}

func TestQuirkClosingDoesNotRestoreTheScreen(t *testing.T) {
	f := newFake(t)
	w := f.window()
	f.enterExclusive(w)
	f.drain()
	w.Close()
	equal(t, "captured", f.captured[1], true)

	f.DisplayRelease(1)
	w = f.window()
	w.SetSimpleFullscreen(true)
	w.Close()
	equal(t, "options", f.options, NSApplicationPresentationAutoHideDock|NSApplicationPresentationAutoHideMenuBar)
}

// TestQuirkTwoWindowsInSimpleFullscreen: each window restores what it found. If the first to
// enter is the first to leave, the other one has the menu bar over it, and leaves it hidden.
func TestQuirkTwoWindowsInSimpleFullscreen(t *testing.T) {
	const hidden = NSApplicationPresentationAutoHideDock | NSApplicationPresentationAutoHideMenuBar
	f := newFake(t)
	a, b := f.window(), f.window()
	defer a.Close()
	defer b.Close()
	a.SetSimpleFullscreen(true)
	b.SetSimpleFullscreen(true)
	b.SetSimpleFullscreen(false)
	equal(t, "B has left", f.options, hidden)
	a.SetSimpleFullscreen(false)
	equal(t, "A too", f.options, 0)

	a.SetSimpleFullscreen(true)
	b.SetSimpleFullscreen(true)
	a.SetSimpleFullscreen(false)
	equal(t, "A has left", f.options, 0)
	b.SetSimpleFullscreen(false)
	equal(t, "B too", f.options, hidden)
}

// TestQuirkFullscreenOnAndOffAtOnce: both blocks are queued before the first transition, so
// the second toggle comes in the middle of it.
func TestQuirkFullscreenOnAndOffAtOnce(t *testing.T) {
	f := newFake(t)
	f.animate = false // AppKit's answer to the second toggle is not known here
	w := f.window()
	defer w.Close()
	_ = w.SetFullscreen(borderless(nil))
	_ = w.SetFullscreen(nil)
	f.since()
	f.drain()
	wantOrder(t, f.since(), "WindowToggleFullScreen", "WindowToggleFullScreen")
}

func TestQuirkTrafficLightInsetWaitsForDrawing(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	buttons := f.native(w).buttons
	w.SetTrafficLightInset(dpi.LogicalPosition{X: 20, Y: 30})
	equal(t, "before", f.objects[buttons[NSWindowCloseButton]].frame.Origin.X, 7)
	viewDrawRect(f.native(w).content)
	for i, b := range []NSWindowButton{NSWindowCloseButton, NSWindowMiniaturizeButton, NSWindowZoomButton} {
		equal(t, "after", f.objects[buttons[b]].frame.Origin.X, 20+20*float64(i))
	}
	equal(t, "title bar", f.objects[buttons[101]].frame.Size.Height, 16+30)
	equal(t, "redraws", appState.(*application).redraw, 1)
	// The title resets the buttons in AppKit.
	f.objects[buttons[NSWindowCloseButton]].frame.Origin.X = 7
	w.SetTitle("x")
	equal(t, "after the title", f.objects[buttons[NSWindowCloseButton]].frame.Origin.X, 20)
}

func TestEvents(t *testing.T) {
	f := newFake(t)
	w := f.window()
	f.files = []string{"/a", "/b"}
	appState.(*application).events = nil
	d := f.native(w).delegate
	equal(t, "windowShouldClose", delegateWindowShouldClose(d), false)
	views[f.native(w).content].modifiers = 1
	delegateWindowDidResignKey(d)
	equal(t, "drag", delegateDraggingEntered(d, 0), NSDragOperationCopy)
	equal(t, "drop", delegatePerformDragOperation(d, 0), true)
	delegateDraggingExited(d)
	delegateWindowDidMove(d)
	delegateWindowDidMove(d)
	delegateMarkIsCheckingZoomedIn(d)
	delegateWindowDidResize(d)
	delegateClearIsCheckingZoomedIn(d)
	delegateWindowDidResize(d)
	f.dark = true
	delegateEffectiveAppearanceDidChange(d)
	delegateEffectiveAppearanceDidChange(d)
	f.drain()
	f.monitors[0].scale = 3
	delegateWindowDidChangeBackingProperties(d)
	delegateWindowDidChangeBackingProperties(d)
	w.Close()
	var names []string
	for _, e := range f.events() {
		name, _, _ := strings.Cut(e, "{")
		names = append(names, name)
	}
	want := "CloseRequested ModifiersChanged Focused HoveredFile HoveredFile DroppedFile DroppedFile " +
		"HoveredFileCancelled Moved Resized ThemeChanged ScaleFactorChanged Destroyed"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("events:\n%s\nwant\n%s", got, want)
	}
}

func TestSetFocus(t *testing.T) {
	f := newFake(t)
	w := f.window(func(a *tao.WindowAttributes) { a.Focused = false })
	defer w.Close()
	equal(t, "focused", w.IsFocused(), false)
	w.SetFocus()
	equal(t, "focused", w.IsFocused(), true)
	w.SetVisible(false)
	f.since()
	w.SetFocus()
	w.SetVisible(true)
	w.SetMinimized(true)
	w.SetFocus()
	if log := f.since(); contains(log, "AppActivateIgnoringOtherApps") {
		t.Errorf("a hidden or minimized window got the focus: %v", log)
	}
}

func TestDragWindow(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	f.since()
	if err := w.DragWindow(); err != nil || contains(f.since(), "WindowPerformWindowDrag") {
		t.Error("dragged without an event", err)
	}
	f.event = NSEventTypeLeftMouseDown
	_ = w.DragWindow()
	if contains(f.log, "EventLeftMouseDownFrom") {
		t.Error("made an event though there was one")
	}
	f.event = nsEventTypeCustom
	_ = w.DragWindow()
	wantOrder(t, f.since(), "WindowPerformWindowDrag", "EventLeftMouseDownFrom", "WindowPerformWindowDrag")
	if w.DragResizeWindow(0) == nil {
		t.Error("DragResizeWindow is not supported on macOS")
	}
}

func TestCursors(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	view := f.native(w).content
	shown := func() string {
		f.since()
		viewResetCursorRects(view)
		for _, entry := range f.since() {
			if name, ok := strings.CutPrefix(entry, "ViewAddCursorRect view "); ok {
				return name
			}
		}
		return "none"
	}
	equal(t, "default", shown(), "none")
	for icon, want := range map[tao.CursorIcon]string{
		tao.CursorIconHand: "pointingHandCursor", tao.CursorIconHelp: "_helpCursor",
		tao.CursorIconMove: "cursors/move/cursor.pdf", tao.CursorIconDefault: "none",
		tao.CursorIconText: "IBeamCursor", tao.CursorIconColResize: "resizeLeftRightCursor",
		tao.CursorIconWait: "busyButClickableCursor", tao.CursorIconCell: "cursors/cell/cursor.pdf",
	} {
		w.SetCursorIcon(icon)
		equal(t, "cursor", shown(), want)
	}
	f.fail["_helpCursor"] = true
	w.SetCursorIcon(tao.CursorIconHelp)
	equal(t, "missing cursor", shown(), "arrowCursor")
	w.SetCursorIcon(tao.CursorIconMove)
	f.fail["plist"] = true
	equal(t, "missing file", shown(), "arrowCursor")
	f.fail["image"] = true
	equal(t, "missing image", shown(), "arrowCursor")
	w.SetCursorVisible(false)
	equal(t, "invisible", shown(), "invisible")
	equal(t, "invisible again", shown(), "invisible")
}

func TestCursorPosition(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	p, err := w.CursorPosition()
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "position", p, dpi.PhysicalPositionF64{X: 200, Y: 1400})
	w.SetOuterPosition(dpi.LogicalPosition{X: 10, Y: 20})
	f.since()
	if err := w.SetCursorPosition(dpi.LogicalPosition{X: 1, Y: 2}); err != nil {
		t.Fatal(err)
	}
	wantOrder(t, f.since(), "DisplayWarpMouseCursorPosition {11 50}", "DisplayAssociateMouseAndCursorPosition true")
	f.fail["warp"] = true
	if w.SetCursorPosition(dpi.LogicalPosition{}) == nil {
		t.Error("no error")
	}
}

func TestMonitors(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	one, two := MonitorHandle{1}, MonitorHandle{2}
	equal(t, "size", one.Size(), dpi.PhysicalSize{Width: 2880, Height: 1800})
	equal(t, "position", two.Position(), dpi.PhysicalPosition{X: 1440})
	name, _ := two.Name()
	equal(t, "name", name, "Monitor #40002")
	equal(t, "count", len(w.AvailableMonitors()), 2)
	at, ok := w.MonitorFromPoint(1440, 1079)
	equal(t, "from point", ok && at.Inner().Equal(two), true)
	_, ok = w.MonitorFromPoint(0, 900)
	equal(t, "outside", ok, false)
	current, _ := w.CurrentMonitor()
	equal(t, "current", current.Inner().Equal(one), true)

	// The number can change while the monitor stays the same.
	f.monitors[1].id = 7
	f.addMonitor(8, f.monitors[1].bounds, 1).uuid = 2
	equal(t, "same monitor", MonitorHandle{7}.Equal(MonitorHandle{8}), true)
	equal(t, "order", one.Compare(MonitorHandle{7}), -1)
	equal(t, "gone is first", two.Compare(one), -1)
	equal(t, "gone is last", one.Compare(two), 1)
	equal(t, "both gone", two.Equal(MonitorHandle{99}), true)
	equal(t, "scale of a gone one", two.ScaleFactor(), 1)

	w.SetOuterPosition(dpi.LogicalPosition{X: -9000, Y: 0})
	_, ok = w.CurrentMonitor()
	equal(t, "current off screen", ok, false)
	if err := w.SetFullscreen(borderless(nil)); err != nil || w.Fullscreen() != nil {
		t.Error("fullscreen without a screen")
	}
	f.fail["DisplaysActive"] = true
	equal(t, "none", len(w.AvailableMonitors()), 0)
}

func TestVideoModes(t *testing.T) {
	f := newFake(t)
	modes := MonitorHandle{1}.VideoModes()
	for i, want := range []VideoMode{
		{size: dpi.PhysicalSize{Width: 2880, Height: 1800}, bitDepth: 32, refreshRate: 60}, // from Core Video
		{size: dpi.PhysicalSize{Width: 1920, Height: 1200}, bitDepth: 16, refreshRate: 60},
		{size: dpi.PhysicalSize{Width: 1280, Height: 800}, bitDepth: 30, refreshRate: 120},
	} {
		got := modes[i].Inner().(*VideoMode)
		equal(t, "size", got.Size(), want.size)
		equal(t, "bit depth", got.BitDepth(), want.bitDepth)
		equal(t, "refresh rate", got.RefreshRate(), want.refreshRate)
		equal(t, "monitor", got.Monitor().Inner().Equal(MonitorHandle{1}), true)
	}
	clone := modes[0].Clone()
	for i := range modes {
		modes[i].Close()
	}
	equal(t, "clone keeps the native mode", f.modes[f.monitors[0].modes[0]], 1)
	clone.Close()

	f.fail["encoding"] = true
	some := MonitorHandle{1}.VideoModes()
	equal(t, "known encodings", len(some), 2)
	for i := range some {
		some[i].Close()
	}
	for _, fail := range []string{"DisplayCopyAllModes", "period"} {
		f.fail[fail] = true
		equal(t, "modes without "+fail, len(MonitorHandle{1}.VideoModes()), 0)
		f.fail[fail] = false
	}
	equal(t, "modes of a gone monitor", len(MonitorHandle{5}.VideoModes()), 0)
}

// TestQueuedEventKeepsTheWindow: the loop can take the event after the window was dropped.
func TestQueuedEventKeepsTheWindow(t *testing.T) {
	f := newFake(t)
	var queued []EventWrapper
	appState = keep{&queued}
	w := f.window()
	queued = nil
	f.monitors[0].scale = 3
	f.callDelegate(ID(w.id), delegateWindowDidChangeBackingProperties)
	w.Close()
	if _, ok := queued[0].(*DpiChangedProxy); !ok {
		t.Fatalf("the first event is %T", queued[0])
	}
	for _, e := range queued {
		if p, ok := e.(*DpiChangedProxy); ok {
			equal(t, "scale", p.ScaleFactor, 3)
			equal(t, "references", f.objects[p.NsWindow()].refs, 2) // of this event and of Destroyed
		}
		e.Close()
		e.Close()
	}
}

type keep struct{ events *[]EventWrapper }

func (k keep) QueueEvent(e EventWrapper) { *k.events = append(*k.events, e) }
func (keep) QueueRedraw(tao.WindowId)    {}
func (keep) HandleRedraw(tao.WindowId)   {}

// letGo is what a closed window gets when its delegate goes.
var letGo = []string{"WindowSetContentView window nil"}

// TestQueuedBlocksKeepTheDelegate: the window is dropped with a zoom and a toggle waiting.
func TestQueuedBlocksKeepTheDelegate(t *testing.T) {
	f := newFake(t)
	w := f.window()
	w.SetMaximized(true)
	_ = w.SetFullscreen(borderless(nil))
	d := f.native(w).delegate
	w.Close()
	equal(t, "references", f.objects[d].refs, 2)
	f.since()
	f.drain()
	if log := f.since(); !slices.Equal(log, letGo) {
		t.Errorf("the closed window got %v", log)
	}
	equal(t, "references", f.objects[d].refs, 0)

	f.fail["ExecAsync"] = true
	w = f.window()
	if err := w.SetFullscreen(borderless(nil)); !errors.Is(err, ErrThreadGone) {
		t.Error(err)
	}
	w.Close()
}

func TestClosedWindow(t *testing.T) {
	f := newFake(t)
	w := f.window()
	id := w.Id()
	w.Close()
	w.Close()
	f.since()
	for _, op := range operationsOfWindow() {
		operations[op](f, w)
	}
	for _, entry := range f.since() {
		if strings.HasPrefix(entry, "Window") || strings.HasPrefix(entry, "DisplayCapture") {
			t.Errorf("a closed window calls %s", entry)
		}
	}
	equal(t, "id", w.Id().Equal(id), true)
}

// operationsOfWindow are the methods; the messages have small letters.
func operationsOfWindow() (names []string) {
	for name := range operations {
		if name[0] < 'a' {
			names = append(names, name)
		}
	}
	return names
}

// TestThreads calls every method, and closes the window, from another goroutine. The fake
// checks that every native call is made on the main one.
func TestThreads(t *testing.T) {
	f := newFake(t)
	w := f.window()
	f.threads = true
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, op := range operationsOfWindow() {
			// These prepare the fake or list the modes, which is not what is tested.
			if op != "Close" && op != "DragWindow" && !strings.Contains(op, "exclusive") {
				operations[op](f, w)
			}
		}
		delegateEffectiveAppearanceDidChange(delegateOf(f, w))
		w.Close()
	}()
	for {
		select {
		case <-done:
			f.drain()
			f.threads = false
			f.fail["RunOnMain"] = true
			if _, err := w.OuterPosition(); !errors.Is(err, ErrThreadGone) {
				t.Error(err)
			}
			w.Close()
			return
		default:
			f.drain()
		}
	}
}

func delegateOf(f *fake, w *Window) ID {
	d := make(chan ID)
	f.enqueue(func() { d <- f.native(w).delegate })
	return <-d
}

func TestBackend(t *testing.T) {
	f := newFake(t)
	w, err := Backend{}.NewWindow(nil, attributes(), nil)
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	if _, err := (Backend{}).NewWindow(nil, attributes(), 5); err == nil {
		t.Error("took attributes of another platform")
	}
	f.fail["MainScreen"] = true
	if w, err := (Backend{}).NewWindow(nil, attributes(), nil); w != nil || err == nil {
		t.Errorf("NewWindow returned %v, %v", w, err)
	}
}

func TestTheme(t *testing.T) {
	f := newFake(t)
	f.dark = true
	w := f.window()
	defer w.Close()
	equal(t, "of the system", w.Theme(), tao.ThemeDark)
	w.SetTheme(ptr(tao.ThemeLight))
	equal(t, "set", f.appearance, appearanceAqua)
	equal(t, "theme", w.Theme(), tao.ThemeLight)
	w.SetTheme(nil)
	equal(t, "reset", f.appearance, "")
	equal(t, "theme", w.Theme(), tao.ThemeDark)
	f.fail["effectiveAppearance"] = true
	w.SetTheme(nil)
	equal(t, "old system", w.Theme(), tao.ThemeLight)
}

func TestEveryCursorIcon(t *testing.T) {
	f := newFake(t)
	seen := map[Cursor]int{}
	for icon := tao.CursorIconDefault; icon <= tao.CursorIconRowResize; icon++ {
		c := cursorFrom(icon)
		if c == (Cursor{}) != (icon == tao.CursorIconDefault) {
			t.Errorf("icon %d has cursor %v", icon, c)
		}
		seen[c]++
		native := c.load()
		equal(t, "has a native cursor", native != 0, icon != tao.CursorIconDefault)
		f.Release(native)
	}
	equal(t, "different cursors", len(seen), 30)
	equal(t, "unknown icon", cursorFrom(1000), Cursor{})
}

func TestSettersAndGetters(t *testing.T) {
	f := newFake(t)
	w := f.window(func(a *tao.WindowAttributes) { a.Decorations, a.Resizable = false, false })
	defer w.Close()
	n := f.native(w)
	w.SetDecorations(true)
	equal(t, "style", n.style, titled&^NSWindowStyleMaskResizable)
	equal(t, "decorated", w.IsDecorated(), true)
	w.SetResizable(true)
	equal(t, "resizable", w.IsResizable(), true)
	w.SetMinimizable(false)
	equal(t, "minimizable", w.IsMinimizable(), false)
	w.SetClosable(false)
	equal(t, "closable", w.IsClosable(), false)
	w.SetTitle("title")
	equal(t, "title", w.Title(), "title")
	w.SetContentProtection(true)
	equal(t, "sharing", n.sharing, NSWindowSharingNone)
	w.SetContentProtection(false)
	equal(t, "sharing", n.sharing, NSWindowSharingReadOnly)
	w.SetVisibleOnAllWorkspaces(true)
	equal(t, "behavior", n.behavior, 1)
	w.SetVisibleOnAllWorkspaces(false)
	equal(t, "behavior", n.behavior, 0)
	w.SetFullsizeContentView(true)
	equal(t, "content", w.InnerSize(), w.OuterSize())
	w.SetHasShadow(false)
	equal(t, "shadow", w.HasShadow(), false)
	w.SetIsDocumentEdited(true)
	equal(t, "edited", w.IsDocumentEdited(), true)
	w.SetTabbingIdentifier("tab")
	equal(t, "tabbing identifier", w.TabbingIdentifier(), "tab")
	w.SetAllowsAutomaticWindowTabbing(false)
	equal(t, "tabbing", w.AllowsAutomaticWindowTabbing(), false)
	w.SetBadgeLabel(ptr("3"))
	equal(t, "badge", *f.badge, "3")
	w.SetBadgeLabel(nil)
	equal(t, "badge", f.badge, nil)
	equal(t, "can become main", windowCanBecomeMain(ID(w.id)), true)
	w.SetFocusable(false)
	equal(t, "can become key", windowCanBecomeKey(ID(w.id)), false)
	equal(t, "can become main", windowCanBecomeMain(ID(w.id)), false)

	// The style mask comes with the state of the zoom button, which AppKit resets.
	w.SetMaximizable(false)
	zoom := f.objects[n.buttons[NSWindowZoomButton]]
	if zoom != nil {
		zoom.enabled = true
		w.SetClosable(true)
		equal(t, "zoom button", zoom.enabled, false)
	}

	f.since()
	w.RequestUserAttention(nil)
	w.RequestUserAttention(ptr(tao.UserAttentionTypeCritical))
	w.RequestUserAttention(ptr(tao.UserAttentionTypeInformational))
	equal(t, "attention", strings.Join(f.since(), ", "), "AppRequestUserAttention 0, AppRequestUserAttention 10")

	w.SetBackgroundColor(&tao.RGBA{R: 255, A: 255})
	wantOrder(t, f.since(), "ColorWithRGBA 1 0 0 1", "WindowSetBackgroundColor window color")
	w.SetBackgroundColor(nil)
	wantOrder(t, f.since(), "WindowSetBackgroundColor window nil")
}

func TestPanicInTheApplicationStaysInGo(t *testing.T) {
	f := newFake(t)
	w := f.window()
	f.onCall = func(_ int, name string) {
		if strings.HasPrefix(name, "event") {
			panic("application")
		}
	}
	equal(t, "windowShouldClose", delegateWindowShouldClose(f.native(w).delegate), false)
	f.onCall = nil
	w.Close()
	if len(f.errs) != 1 || !strings.Contains(f.errs[0], "panic in callback") {
		t.Errorf("logged: %q", f.errs)
	}
	f.errs = nil
}

func TestSmallThings(t *testing.T) {
	f := newFake(t)
	w := f.window()
	other := f.window()
	defer other.Close()
	view := views[f.native(w).content]
	equal(t, "scale of the view", view.scaleFactor(), 2)
	equal(t, "first responder", viewAcceptsFirstResponder(view.self), true)
	equal(t, "main thread", isMainThread(), true)
	equal(t, "window ids", w.Id().Compare(other.Id()), -1)
	equal(t, "window ids", w.Id().Equal(other.Id()), false)
	equal(t, "monitor", MonitorHandle{2}.String(),
		`MonitorHandle { name: "Monitor #40002", native_identifier: 2, size: {1920 1080}, position: {1440 0}, scale_factor: 1 }`)
	mode := VideoMode{size: dpi.PhysicalSize{Width: 1, Height: 2}, bitDepth: 32, refreshRate: 60, monitor: MonitorHandle{2}}
	if s := mode.String(); !strings.HasPrefix(s, "VideoMode { size: (1, 2), bit_depth: 32, refresh_rate: 60, monitor: MonitorHandle") {
		t.Error(s)
	}
	equal(t, "code", OsError{CGError: 1000}.Error(), "CGError 1000")

	equal(t, "selection", viewSelectedRange(view.self), NSRange{Location: math.MaxInt})
	equal(t, "character", viewCharacterIndexForPoint(view.self, NSPoint{}), 0)
	rect := f.contentRect(f.native(w), f.native(w).frame)
	equal(t, "input method", viewFirstRectForCharacterRange(view.self).Origin, NSPoint{rect.Origin.X, 900 - rect.Origin.Y - 400})
	w.SetImePosition(dpi.LogicalPosition{X: 5, Y: 6})
	equal(t, "input method", viewFirstRectForCharacterRange(view.self).Origin, NSPoint{rect.Origin.X + 5, rect.Origin.Y + 400 - 6})

	// A view can outlive its window.
	f.Retain(view.self)
	w.Close()
	equal(t, "scale without a window", view.scaleFactor(), 1)
	view.setImePosition(0, 1, 1)
	viewDrawRect(view.self)
	view.imeSpot = nil
	equal(t, "input method without a window", viewFirstRectForCharacterRange(view.self), NSRect{})
	f.Release(view.self)
}

// On macOS 26 detaching a hosted parent can change the WebView's content
// insets. Keep it attached while Destroyed is queued. AppKit should notify
// native children that they are leaving just before the callback.
func TestHostedContentSurvivesUntilDestroyed(t *testing.T) {
	t.Run("delivered", func(t *testing.T) { testHostedContent(t, true) })
	t.Run("discarded", func(t *testing.T) { testHostedContent(t, false) })
}

func testHostedContent(t *testing.T, deliver bool) {
	f := newFake(t)
	var queued []EventWrapper
	w := f.window()
	appState = keep{&queued}
	id := f.Retain(ID(w.id)) // AppKit can keep the last closed window alive.
	defer f.Release(id)
	root := f.objects[id]
	f.Release(root.content)
	content := f.object("hosted content")
	root.content = content
	w.Close()
	if root.content != content || f.objects[content].refs != 1 {
		t.Error("the hosted view was detached before the runtime got Destroyed")
	}
	var loop loopState
	sawDestroyed := false
	loop.callback = func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
		if w, ok := e.(tao.EventWindow); ok {
			if _, ok := w.Event.(tao.WindowEventDestroyed); ok {
				sawDestroyed = true
				if root.content != 0 || f.objects[content].refs != 0 {
					t.Error("native children must leave their window before the Destroyed callback")
				}
				if f.objects[id].refs < 2 {
					t.Error("the event must still own the window address during the callback")
				}
			}
		}
	}
	for _, event := range queued {
		if deliver {
			loop.deliver(event)
		} else {
			event.Close()
		}
		event.Close()
	}
	equal(t, "Destroyed callback", sawDestroyed, deliver)
	if root.content != 0 || f.objects[content].refs != 0 {
		t.Error("the closed window still holds the hosted view")
	}
}
