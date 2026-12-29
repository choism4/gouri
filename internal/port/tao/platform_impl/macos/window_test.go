package macos

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

func ptr[T any](v T) *T { return &v }

func attributes(change ...func(*tao.WindowAttributes)) tao.WindowAttributes {
	a := tao.DefaultWindowAttributes()
	a.InnerSize = dpi.LogicalSize{Width: 600, Height: 400}
	for _, fn := range change {
		fn(&a)
	}
	return a
}

func (f *fake) window(change ...func(*tao.WindowAttributes)) *Window {
	f.t.Helper()
	w, err := NewWindow(attributes(change...), DefaultPlatformSpecificWindowBuilderAttributes())
	if err != nil {
		f.t.Fatal(err)
	}
	return w
}

// native is the window as AppKit sees it.
func (f *fake) native(w *Window) *object { return f.objects[ID(w.id)] }

// calls the log since the last call of since.
func (f *fake) since() []string {
	log := f.log
	f.log = nil
	return log
}

func borderless(m *tao.MonitorHandle) *tao.Fullscreen { return &tao.Fullscreen{Monitor: m} }

// exclusive is a mode of the monitor with this number. The test closes it.
func (f *fake) exclusive(monitor uint32) *tao.Fullscreen {
	modes := MonitorHandle{monitor}.VideoModes()
	for i := range modes[1:] {
		modes[i+1].Close()
	}
	return &tao.Fullscreen{Exclusive: &modes[0]}
}

// contains reports whether want are in log, in this order.
func contains(log []string, want ...string) bool {
	for _, entry := range log {
		if len(want) > 0 && strings.HasPrefix(entry, want[0]) {
			want = want[1:]
		}
	}
	return len(want) == 0
}

func wantOrder(t *testing.T, log []string, want ...string) {
	t.Helper()
	if !contains(log, want...) {
		t.Errorf("calls:\n%s\nwant in this order:\n%s", strings.Join(log, "\n"), strings.Join(want, "\n"))
	}
}

// states are the situations an operation can find a window in.
var states = map[string]func(*fake, *Window){
	"normal":    func(*fake, *Window) {},
	"hidden":    func(f *fake, w *Window) { w.SetVisible(false) },
	"minimized": func(f *fake, w *Window) { w.SetMinimized(true) },
	"maximized": func(f *fake, w *Window) { w.SetMaximized(true); f.drain() },
	"plain":     func(f *fake, w *Window) { w.SetDecorations(false); w.SetResizable(false) },
	"inset":     func(f *fake, w *Window) { w.SetTrafficLightInset(dpi.LogicalPosition{X: 9, Y: 9}) },
	"simple":    func(f *fake, w *Window) { w.SetSimpleFullscreen(true) },
	"borderless": func(f *fake, w *Window) {
		_ = w.SetFullscreen(borderless(nil))
		f.drain()
	},
	"exclusive": func(f *fake, w *Window) { f.enterExclusive(w); f.drain() },
	"queued":    func(f *fake, w *Window) { f.enterExclusive(w) },
	"entering": func(f *fake, w *Window) {
		_ = w.SetFullscreen(borderless(nil))
		f.step()
	},
	"leaving": func(f *fake, w *Window) {
		_ = w.SetFullscreen(borderless(nil))
		f.drain()
		_ = w.SetFullscreen(nil)
		f.step()
	},
	"target": func(f *fake, w *Window) {
		_ = w.SetFullscreen(borderless(nil))
		f.step()
		f.enterExclusive(w)
	},
}

func (f *fake) enterExclusive(w *Window) {
	mode := f.exclusive(1)
	_ = w.SetFullscreen(mode)
	mode.Exclusive.Close()
}

// step runs one queued function.
func (f *fake) step() {
	if len(f.queue) > 0 {
		fn := f.queue[0]
		f.queue = f.queue[1:]
		f.AutoreleasePool(fn)
	}
}

// operations are all methods of Window and all messages of AppKit.
var operations = map[string]func(*fake, *Window){
	"SetTitle":                func(f *fake, w *Window) { w.SetTitle("x") },
	"Title":                   func(f *fake, w *Window) { w.Title() },
	"Show":                    func(f *fake, w *Window) { w.SetVisible(true) },
	"Hide":                    func(f *fake, w *Window) { w.SetVisible(false) },
	"SetFocus":                func(f *fake, w *Window) { w.SetFocus() },
	"SetFocusable":            func(f *fake, w *Window) { w.SetFocusable(false) },
	"IsFocused":               func(f *fake, w *Window) { w.IsFocused() },
	"RequestRedraw":           func(f *fake, w *Window) { w.RequestRedraw() },
	"OuterPosition":           func(f *fake, w *Window) { _, _ = w.OuterPosition() },
	"InnerPosition":           func(f *fake, w *Window) { _, _ = w.InnerPosition() },
	"SetOuterPosition":        func(f *fake, w *Window) { w.SetOuterPosition(dpi.LogicalPosition{X: 5, Y: 6}) },
	"InnerSize":               func(f *fake, w *Window) { w.InnerSize() },
	"OuterSize":               func(f *fake, w *Window) { w.OuterSize() },
	"SetInnerSize":            func(f *fake, w *Window) { w.SetInnerSize(dpi.LogicalSize{Width: 50, Height: 60}) },
	"SetMinInnerSize":         func(f *fake, w *Window) { w.SetMinInnerSize(dpi.LogicalSize{Width: 2000, Height: 2000}) },
	"SetMaxInnerSize":         func(f *fake, w *Window) { w.SetMaxInnerSize(dpi.LogicalSize{Width: 100, Height: 100}) },
	"SetInnerSizeConstraints": func(f *fake, w *Window) { w.SetInnerSizeConstraints(constraints(700, 650, 710, 660)) },
	"SetResizable":            func(f *fake, w *Window) { w.SetResizable(false) },
	"SetMinimizable":          func(f *fake, w *Window) { w.SetMinimizable(false) },
	"SetMaximizable":          func(f *fake, w *Window) { w.SetMaximizable(false) },
	"SetClosable":             func(f *fake, w *Window) { w.SetClosable(false) },
	"SetCursorIcon":           func(f *fake, w *Window) { w.SetCursorIcon(tao.CursorIconHand) },
	"SetCursorGrab":           func(f *fake, w *Window) { _ = w.SetCursorGrab(true) },
	"SetCursorVisible":        func(f *fake, w *Window) { w.SetCursorVisible(false) },
	"CursorPosition":          func(f *fake, w *Window) { _, _ = w.CursorPosition() },
	"ScaleFactor":             func(f *fake, w *Window) { w.ScaleFactor() },
	"SetCursorPosition":       func(f *fake, w *Window) { _ = w.SetCursorPosition(dpi.LogicalPosition{X: 1, Y: 1}) },
	"SetBackgroundColor":      func(f *fake, w *Window) { w.SetBackgroundColor(&tao.RGBA{R: 1, G: 2, B: 3, A: 4}) },
	"DragWindow":              func(f *fake, w *Window) { f.event = nsEventTypeCustom; _ = w.DragWindow() },
	"DragResizeWindow":        func(f *fake, w *Window) { _ = w.DragResizeWindow(0) },
	"SetIgnoreCursorEvents":   func(f *fake, w *Window) { _ = w.SetIgnoreCursorEvents(true) },
	"Minimize":                func(f *fake, w *Window) { w.SetMinimized(true) },
	"Unminimize":              func(f *fake, w *Window) { w.SetMinimized(false) },
	"Maximize":                func(f *fake, w *Window) { w.SetMaximized(true) },
	"Unmaximize":              func(f *fake, w *Window) { w.SetMaximized(false) },
	"Fullscreen": func(f *fake, w *Window) {
		closeFullscreen(w.Fullscreen())
	},
	"IsVisible":     func(f *fake, w *Window) { w.IsVisible() },
	"IsAlwaysOnTop": func(f *fake, w *Window) { w.IsAlwaysOnTop() },
	"IsMaximized":   func(f *fake, w *Window) { w.IsMaximized() },
	"IsMinimized":   func(f *fake, w *Window) { w.IsMinimized() },
	"IsResizable":   func(f *fake, w *Window) { w.IsResizable() },
	"IsMinimizable": func(f *fake, w *Window) { w.IsMinimizable() },
	"IsMaximizable": func(f *fake, w *Window) { w.IsMaximizable() },
	"IsClosable":    func(f *fake, w *Window) { w.IsClosable() },
	"IsDecorated":   func(f *fake, w *Window) { w.IsDecorated() },
	"SetFullscreen borderless": func(f *fake, w *Window) {
		_ = w.SetFullscreen(borderless(nil))
	},
	"SetFullscreen other monitor": func(f *fake, w *Window) {
		_ = w.SetFullscreen(borderless(ptr(tao.NewMonitorHandle(MonitorHandle{2}))))
	},
	"SetFullscreen exclusive": func(f *fake, w *Window) { f.enterExclusive(w) },
	"SetFullscreen exclusive on other monitor": func(f *fake, w *Window) {
		mode := f.exclusive(2)
		_ = w.SetFullscreen(mode)
		mode.Exclusive.Close()
	},
	"SetFullscreen none": func(f *fake, w *Window) { _ = w.SetFullscreen(nil) },
	"SetDecorations":     func(f *fake, w *Window) { w.SetDecorations(false) },
	"SetAlwaysOnBottom":  func(f *fake, w *Window) { w.SetAlwaysOnBottom(true) },
	"SetAlwaysOnTop":     func(f *fake, w *Window) { w.SetAlwaysOnTop(true) },
	"SetWindowIcon":      func(f *fake, w *Window) { w.SetWindowIcon(nil) },
	"SetImePosition":     func(f *fake, w *Window) { w.SetImePosition(dpi.LogicalPosition{X: 1, Y: 2}) },
	"RequestUserAttention": func(f *fake, w *Window) {
		w.RequestUserAttention(ptr(tao.UserAttentionTypeCritical))
	},
	"CurrentMonitor":             func(f *fake, w *Window) { w.CurrentMonitor() },
	"MonitorFromPoint":           func(f *fake, w *Window) { w.MonitorFromPoint(1500, 5) },
	"AvailableMonitors":          func(f *fake, w *Window) { w.AvailableMonitors() },
	"PrimaryMonitor":             func(f *fake, w *Window) { w.PrimaryMonitor() },
	"Theme":                      func(f *fake, w *Window) { w.Theme() },
	"SetTheme":                   func(f *fake, w *Window) { w.SetTheme(ptr(tao.ThemeDark)) },
	"SetTheme none":              func(f *fake, w *Window) { w.SetTheme(nil) },
	"SetContentProtection":       func(f *fake, w *Window) { w.SetContentProtection(true) },
	"SetVisibleOnAllWorkspaces":  func(f *fake, w *Window) { w.SetVisibleOnAllWorkspaces(true) },
	"SetProgressBar":             func(f *fake, w *Window) { w.SetProgressBar(tao.ProgressBarState{}) },
	"SetBadgeLabel":              func(f *fake, w *Window) { w.SetBadgeLabel(ptr("3")) },
	"NSWindow":                   func(f *fake, w *Window) { w.NSWindow() },
	"NSView":                     func(f *fake, w *Window) { w.NSView() },
	"SimpleFullscreen":           func(f *fake, w *Window) { w.SimpleFullscreen() },
	"SetSimpleFullscreen":        func(f *fake, w *Window) { w.SetSimpleFullscreen(true) },
	"SetSimpleFullscreen off":    func(f *fake, w *Window) { w.SetSimpleFullscreen(false) },
	"HasShadow":                  func(f *fake, w *Window) { w.HasShadow() },
	"SetHasShadow":               func(f *fake, w *Window) { w.SetHasShadow(false) },
	"SetTrafficLightInset":       func(f *fake, w *Window) { w.SetTrafficLightInset(dpi.LogicalPosition{X: 1, Y: 2}) },
	"SetIsDocumentEdited":        func(f *fake, w *Window) { w.SetIsDocumentEdited(true) },
	"IsDocumentEdited":           func(f *fake, w *Window) { w.IsDocumentEdited() },
	"SetAllowsAutomaticTabbing":  func(f *fake, w *Window) { w.SetAllowsAutomaticWindowTabbing(false) },
	"AllowsAutomaticTabbing":     func(f *fake, w *Window) { w.AllowsAutomaticWindowTabbing() },
	"SetTabbingIdentifier":       func(f *fake, w *Window) { w.SetTabbingIdentifier("x") },
	"TabbingIdentifier":          func(f *fake, w *Window) { w.TabbingIdentifier() },
	"SetFullsizeContentView":     func(f *fake, w *Window) { w.SetFullsizeContentView(true) },
	"SetTitlebarTransparent":     func(f *fake, w *Window) { w.SetTitlebarTransparent(true) },
	"Close":                      func(f *fake, w *Window) { w.Close() },
	"openEmojiPicker":            func(f *fake, w *Window) { openEmojiPicker() },
	"windowShouldClose":          delegateMessage(func(d ID) { delegateWindowShouldClose(d) }),
	"windowDidResize":            delegateMessage(delegateWindowDidResize),
	"windowDidMove":              delegateMessage(delegateWindowDidMove),
	"windowDidBecomeKey":         delegateMessage(delegateWindowDidBecomeKey),
	"windowDidEnterFullScreen":   delegateMessage(delegateWindowDidEnterFullScreen),
	"windowDidExitFullScreen":    delegateMessage(delegateWindowDidExitFullScreen),
	"windowWillEnterFullScreen":  delegateMessage(delegateWindowWillEnterFullScreen),
	"windowWillExitFullScreen":   delegateMessage(delegateWindowWillExitFullScreen),
	"windowDidFailToEnter":       delegateMessage(delegateWindowDidFailToEnterFullScreen),
	"draggingExited":             delegateMessage(delegateDraggingExited),
	"concludeDragOperation":      delegateMessage(delegateConcludeDragOperation),
	"prepareForDragOperation":    delegateMessage(func(d ID) { delegatePrepareForDragOperation(d) }),
	"markIsCheckingZoomedIn":     delegateMessage(delegateMarkIsCheckingZoomedIn),
	"clearIsCheckingZoomedIn":    delegateMessage(delegateClearIsCheckingZoomedIn),
	"willUsePresentationOptions": delegateMessage(func(d ID) { delegateWindowWillUseFullScreenPresentationOptions(d, 0) }),
	"windowDidResignKey": delegateMessage(func(d ID) {
		views[delegates[d].nsView].modifiers = 1
		delegateWindowDidResignKey(d)
	}),
	"windowDidChangeBackingProperties": func(f *fake, w *Window) {
		for _, m := range f.monitors {
			m.scale = 3
		}
		f.callDelegate(ID(w.id), delegateWindowDidChangeBackingProperties)
	},
	"windowDidFailToEnter at start": delegateMessage(func(d ID) {
		delegates[d].initialFullscreen = true
		delegateWindowDidFailToEnterFullScreen(d)
	}),
	"draggingEntered": func(f *fake, w *Window) {
		f.files = []string{"/a", "/b"}
		f.callDelegate(ID(w.id), func(d ID) { delegateDraggingEntered(d, 0) })
	},
	"performDragOperation": func(f *fake, w *Window) {
		f.files = []string{"/a", "/b"}
		f.callDelegate(ID(w.id), func(d ID) { delegatePerformDragOperation(d, 0) })
	},
	"effectiveAppearanceDidChange": func(f *fake, w *Window) {
		f.dark = !f.dark
		f.callDelegate(ID(w.id), delegateEffectiveAppearanceDidChange)
	},
	"sendEvent": func(f *fake, w *Window) {
		f.native(w).background = true
		e := f.newEvent(NSEventTypeLeftMouseDown)
		windowSendEvent(ID(w.id), e)
		f.Release(e)
	},
	"drawRect":            viewMessage(viewDrawRect),
	"frameDidChange":      viewMessage(viewFrameDidChange),
	"viewDidMoveToWindow": viewMessage(viewDidMoveToWindow),
	"resetCursorRects":    viewMessage(viewResetCursorRects),
	"resetCursorRects invisible": viewMessage(func(v ID) {
		views[v].cursorState.visible = false
		viewResetCursorRects(v)
	}),
}

func delegateMessage(fn func(ID)) func(*fake, *Window) {
	return func(f *fake, w *Window) { f.callDelegate(ID(w.id), fn) }
}

// viewMessage sends to the view, which AppKit holds while it does so.
func viewMessage(fn func(ID)) func(*fake, *Window) {
	return func(f *fake, w *Window) {
		view := f.Retain(f.native(w).content)
		defer f.Release(view)
		fn(view)
	}
}

func constraints(minW, minH, maxW, maxH float64) tao.WindowSizeConstraints {
	unit := func(v float64) dpi.PixelUnit { return dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: v}} }
	return tao.WindowSizeConstraints{
		MinWidth: unit(minW), MinHeight: unit(minH), MaxWidth: unit(maxW), MaxHeight: unit(maxH),
	}
}

// closeInside runs op once to count the calls it makes, and what follows from the main
// loop, and then once for each of them with the window closed inside that call.
func closeInside(t *testing.T, setup func(*fake) *Window, op func(*fake, *Window)) (calls int) {
	t.Helper()
	run := func(at int) (n int) {
		f := startFake(t)
		w := setup(f)
		name := ""
		f.calls = 0
		f.onCall = func(i int, call string) {
			if i == at {
				name = call
				w.Close()
			}
		}
		op(f, w)
		f.drain()
		n = f.calls
		f.onCall = nil
		w.Close()
		f.drain()
		if events := f.events(); !slices.Contains(events, "Destroyed") || events[len(events)-1] != "Destroyed" {
			f.errorf("Destroyed is not the last event: %v", events)
		}
		for _, e := range f.end() {
			t.Errorf("closed inside call %d, %s: %s", at, name, e)
		}
		return n
	}
	n := run(0)
	for at := 1; at <= n; at++ {
		run(at)
	}
	return n
}

func TestCloseInsideEveryCall(t *testing.T) {
	total := 0
	for state, enter := range states {
		for name, op := range operations {
			t.Run(state+"/"+name, func(t *testing.T) {
				total += closeInside(t, func(f *fake) *Window {
					w := f.window()
					enter(f, w)
					return w
				}, op)
			})
		}
	}
	t.Logf("%d operations in %d states, closed inside %d calls", len(operations), len(states), total)
}

// creations are windows with every attribute.
var creations = map[string]func(*fake, *tao.WindowAttributes, *PlatformSpecificWindowBuilderAttributes){
	"default": func(*fake, *tao.WindowAttributes, *PlatformSpecificWindowBuilderAttributes) {},
	"everything": func(f *fake, a *tao.WindowAttributes, p *PlatformSpecificWindowBuilderAttributes) {
		a.InnerSizeConstraints = constraints(700, 500, 710, 510)
		a.Position = dpi.LogicalPosition{X: 1500, Y: 10}
		a.Title, a.Resizable, a.Minimizable, a.Maximizable, a.Closable = "t", false, false, false, false
		a.Maximized, a.Transparent, a.AlwaysOnTop, a.ContentProtection = true, true, true, true
		a.VisibleOnAllWorkspaces, a.BackgroundColor = true, &tao.RGBA{A: 1}
		a.PreferredTheme = ptr(tao.ThemeDark)
		*p = PlatformSpecificWindowBuilderAttributes{
			MovableByWindowBackground: true, TitlebarTransparent: true, TitleHidden: true,
			TitlebarButtonsHidden: true, FullsizeContentView: true, DisallowHidpi: true,
			ResizeIncrements:  &dpi.LogicalSize{Width: 10, Height: 20},
			TrafficLightInset: dpi.LogicalPosition{X: 12, Y: 13}, TabbingIdentifier: ptr("tab"),
		}
	},
	"undecorated": func(f *fake, a *tao.WindowAttributes, p *PlatformSpecificWindowBuilderAttributes) {
		a.Decorations, a.Focused, a.AlwaysOnBottom, a.Maximized = false, false, true, true
	},
	"fullscreen": func(f *fake, a *tao.WindowAttributes, p *PlatformSpecificWindowBuilderAttributes) {
		a.Fullscreen = borderless(nil)
	},
	"fullscreen elsewhere": func(f *fake, a *tao.WindowAttributes, p *PlatformSpecificWindowBuilderAttributes) {
		a.Fullscreen = borderless(ptr(tao.NewMonitorHandle(MonitorHandle{2})))
	},
	"fullscreen fails": func(f *fake, a *tao.WindowAttributes, p *PlatformSpecificWindowBuilderAttributes) {
		a.Fullscreen, f.fail["fullscreen"] = borderless(nil), true
	},
	"exclusive": func(f *fake, a *tao.WindowAttributes, p *PlatformSpecificWindowBuilderAttributes) {
		a.Fullscreen = f.exclusive(2)
	},
}

// TestCloseInsideCreation closes the window inside every call that creation makes. AppKit
// knows the native window before it has a delegate, and before the Window exists.
func TestCloseInsideCreation(t *testing.T) {
	for name, change := range creations {
		t.Run(name, func(t *testing.T) {
			run := func(at int) (n int) {
				t.Run(fmt.Sprint(at), func(t *testing.T) {
					f := newFake(t)
					a, p := attributes(), DefaultPlatformSpecificWindowBuilderAttributes()
					change(f, &a, &p)
					retries := 0
					closed := false
					f.onCall = func(i int, call string) {
						if call == "WindowToggleFullScreen" {
							if retries++; retries == 3 {
								f.fail["fullscreen"] = false
							}
						}
						if i != at || !contains(f.log, "WindowSetReleasedWhenClosed") {
							return // not a window yet
						}
						for id := range windows {
							if o := f.objects[id]; !o.closed && o.refs > 0 {
								closed = true
								f.WindowClose(id)
							}
						}
					}
					w, err := NewWindow(a, p)
					if w == nil != (err != nil) || err != nil && !errors.Is(err, ErrWindowClosed) {
						t.Errorf("NewWindow returned %v, %v", w, err)
					}
					if err != nil && !closed {
						t.Errorf("NewWindow: %v", err)
					}
					if w == nil && contains(f.log, "WindowClose", "WindowMakeKeyAndOrderFront") {
						t.Error("shown after it was closed")
					}
					if !contains(f.log, "WindowSetDelegate") && len(f.events()) > 0 {
						t.Errorf("the application heard of a window it never had: %v", f.events())
					}
					f.drain()
					n = f.calls
					f.onCall = nil
					if w != nil {
						w.Close()
					}
					closeFullscreen(a.Fullscreen)
				})
				return n
			}
			n := run(0)
			for at := 1; at <= n; at++ {
				run(at)
			}
		})
	}
}

// closeNatively closes the window as AppKit or another owner of it can, without the Window.
func (f *fake) closeNatively(w *Window) {
	f.AutoreleasePool(func() { f.WindowClose(ID(w.id)) })
}

// inside runs fn once, inside the first call that begins with name.
func (f *fake) inside(name string, fn func()) (ran *bool) {
	ran = new(bool)
	f.onCall = func(_ int, call string) {
		if !*ran && strings.HasPrefix(call, name) {
			*ran = true
			fn()
		}
	}
	f.t.Cleanup(func() {
		if !*ran {
			f.t.Errorf("%s was not called", name)
		}
	})
	return ran
}

// TestCopies: copies of a Window, and of an event that owns the window, share one reference.
func TestCopies(t *testing.T) {
	f := newFake(t)
	w := f.window()
	c := *w
	c.SetTitle("copy")
	equal(t, "title", w.Title(), "copy")
	w.Close()
	c.SetTitle("closed")
	if err := c.SetFullscreen(nil); !errors.Is(err, ErrWindowClosed) {
		t.Error(err)
	}
	c.Close()
	(&Window{}).Close()

	var queued []EventWrapper
	appState = keep{&queued}
	w = f.window()
	f.monitors[0].scale = 3
	queued = nil
	f.callDelegate(ID(w.id), delegateWindowDidChangeBackingProperties)
	w.Close()
	p := queued[0].(*DpiChangedProxy)
	q := *p
	equal(t, "window", q.NsWindow(), ID(w.id))
	q.Close()
	equal(t, "window", p.NsWindow(), 0)
	for _, e := range queued {
		e.Close()
	}
	(&DpiChangedProxy{}).Close()
}

// TestClosedByAppKit: a window that AppKit has closed is closed for its Window too. Nothing
// brings it back, and closing it again only releases it.
func TestClosedByAppKit(t *testing.T) {
	f := newFake(t)
	w := f.window()
	view := f.native(w).content
	f.closeNatively(w)
	for name, op := range operations {
		if name[0] < 'a' && name != "Close" {
			op(f, w)
		}
	}
	f.drain()
	equal(t, "visible", f.native(w).visible, false)
	viewDrawRect(view)
	equal(t, "redraws", appState.(*application).redraw, 0)
	equal(t, "key", windowCanBecomeKey(ID(w.id)) || windowCanBecomeMain(ID(w.id)), false)
	f.since()
	w.Close()
	if log := f.since(); contains(log, "WindowClose") {
		t.Errorf("closed twice: %v", log)
	}
	equal(t, "last event", f.events()[len(f.events())-1], "Destroyed")
}

// TestNothingAfterDestroyed sends every message of AppKit while Destroyed is delivered, and
// again to what a queued block keeps alive after that.
func TestNothingAfterDestroyed(t *testing.T) {
	for name, op := range operations {
		if name[0] < 'a' {
			continue
		}
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			w := f.window()
			w.SetMaximized(true) // keeps the delegate and the view
			n := f.native(w)
			delegate, view := n.delegate, n.content
			send := func() {
				n.delegate, n.content = delegate, view // they are gone from the window
				op(f, w)
				n.delegate = 0
			}
			f.inside("event Destroyed", send)
			w.Close()
			f.onCall = nil
			f.since()
			send()
			if log := f.since(); contains(log, "View") || contains(log, "WindowPerformWindowDrag") {
				t.Errorf("the closed window got %v", log)
			}
			f.drain()
			if log := f.since(); contains(log, "WindowToggleFullScreen") {
				t.Error("fullscreen on a closed window")
			}
			equal(t, "last event", f.events()[len(f.events())-1], "Destroyed")
			equal(t, "redraws", appState.(*application).redraw, 0)
		})
	}
}

// TestLateFailureToEnter: AppKit reports the failure after the window has been closed.
func TestLateFailureToEnter(t *testing.T) {
	f := newFake(t)
	w := f.window(func(a *tao.WindowAttributes) { a.Fullscreen = borderless(nil) })
	d := f.native(w).delegate
	f.step()
	w.SetMaximized(true)
	w.Close()
	f.since()
	delegateWindowDidFailToEnterFullScreen(d)
	if log := f.since(); len(log) != 0 {
		t.Errorf("the closed window got %v", log)
	}
}

// TestCloseWithTwoWindows: closing one window leaves what waits for the other.
func TestCloseWithTwoWindows(t *testing.T) {
	f := newFake(t)
	a, b := f.window(), f.window()
	defer b.Close()
	a.SetMaximized(true)
	b.SetMaximized(true)
	a.Close()
	f.drain()
	equal(t, "the other is maximized", b.IsMaximized(), true)
}

// TestInsideLimits: the application answers an event of a size limit. Both limits are set all
// the same, and what it asked for comes after them, as in upstream.
func TestInsideLimits(t *testing.T) {
	size := func(w, h float64) dpi.Size { return dpi.LogicalSize{Width: w, Height: h} }
	for name, c := range map[string]struct {
		inside   string
		op       func(*Window)
		min, max NSSize
		want     dpi.PhysicalSize
	}{
		"size at the first resize": {"event Resized", func(w *Window) { w.SetInnerSize(size(800, 700)) },
			NSSize{700, 528}, NSSize{900, 878}, dpi.PhysicalSize{Width: 1600, Height: 1400}},
		"size at the frame": {"WindowSetFrameDisplay", func(w *Window) { w.SetInnerSize(size(800, 700)) },
			NSSize{700, 528}, NSSize{900, 878}, dpi.PhysicalSize{Width: 1600, Height: 1400}},
		"size at the limit": {"WindowSetMinSize", func(w *Window) { w.SetInnerSize(size(800, 700)) },
			NSSize{700, 528}, NSSize{900, 878}, dpi.PhysicalSize{Width: 1600, Height: 1400}},
		"size below the limit": {"WindowSetMinSize", func(w *Window) { w.SetInnerSize(size(100, 90)) },
			NSSize{700, 528}, NSSize{900, 878}, dpi.PhysicalSize{Width: 200, Height: 180}},
		"minimum": {"event Resized", func(w *Window) { w.SetMinInnerSize(size(950, 510)) },
			NSSize{950, 538}, NSSize{900, 878}, dpi.PhysicalSize{Width: 1900, Height: 1020}},
		"maximum": {"event Resized", func(w *Window) { w.SetMaxInnerSize(size(650, 860)) },
			NSSize{700, 528}, NSSize{650, 888}, dpi.PhysicalSize{Width: 1300, Height: 1000}},
		"minimum, then size": {"event Resized", func(w *Window) { w.SetMinInnerSize(size(950, 510)); w.SetInnerSize(size(300, 200)) },
			NSSize{950, 538}, NSSize{900, 878}, dpi.PhysicalSize{Width: 600, Height: 400}},
		"size, then minimum": {"event Resized", func(w *Window) { w.SetInnerSize(size(300, 200)); w.SetMinInnerSize(size(310, 100)) },
			NSSize{310, 128}, NSSize{900, 878}, dpi.PhysicalSize{Width: 620, Height: 400}},
		"position": {"event Resized", func(w *Window) { w.SetOuterPosition(dpi.LogicalPosition{X: 10, Y: 20}) },
			NSSize{700, 528}, NSSize{900, 878}, dpi.PhysicalSize{Width: 1400, Height: 1000}},
		"zoom": {"event Resized", func(w *Window) { w.SetMaximized(true) },
			NSSize{700, 528}, NSSize{900, 878}, dpi.PhysicalSize{Width: 1400, Height: 1000}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			w := f.window()
			defer w.Close()
			f.inside(c.inside, func() { c.op(w) })
			w.SetInnerSizeConstraints(constraints(700, 500, 900, 850))
			equal(t, "min", f.native(w).min, c.min)
			equal(t, "max", f.native(w).max, c.max)
			equal(t, "size", w.InnerSize(), c.want)
			if name == "position" {
				position, _ := w.OuterPosition()
				equal(t, "position", position, dpi.PhysicalPosition{X: 20, Y: 40})
			}
		})
	}
}

// TestSizeInsideSimpleFullscreen: the size that the application asks for on the way stays.
func TestSizeInsideSimpleFullscreen(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	f.inside("AppSetPresentationOptions", func() { w.SetInnerSize(dpi.LogicalSize{Width: 300, Height: 200}) })
	w.SetSimpleFullscreen(true)
	equal(t, "size", f.native(w).frame.Size, NSSize{300, 228})
	f.onCall = nil
	w.SetSimpleFullscreen(false)
}

// TestSimpleFullscreenWithoutScreen: upstream panics. Nothing changes here, and other windows
// keep the menu bar.
func TestSimpleFullscreenWithoutScreen(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	before := *f.native(w)
	for _, m := range f.monitors {
		m.gone = true
	}
	f.since()
	equal(t, "entered", w.SetSimpleFullscreen(true), false)
	equal(t, "state", w.SimpleFullscreen(), false)
	equal(t, "style", f.native(w).style, before.style)
	equal(t, "options", f.options, 0)
	if err := w.SetFullscreen(borderless(nil)); err != nil || w.Fullscreen() != nil {
		t.Error("native fullscreen without a screen", err)
	}
	if log := f.since(); contains(log, "WindowSet") || contains(log, "AppSet") {
		t.Errorf("something changed: %v", log)
	}
	f.drain()
}

func TestSimpleFullscreenClosedInside(t *testing.T) {
	f := newFake(t)
	f.options = NSApplicationPresentationHideDock
	w := f.window()
	f.inside("WindowSetStyleMask", w.Close)
	w.SetSimpleFullscreen(true)
	equal(t, "options", f.options, NSApplicationPresentationHideDock)
}

// TestPresentationOfTwoWindows: the options belong to the application. A window that is closed
// on its way into simple fullscreen does not take them from another one that has entered
// meanwhile, and that one gives back those from before both.
func TestPresentationOfTwoWindows(t *testing.T) {
	const before = NSApplicationPresentationHideDock
	const hidden = NSApplicationPresentationAutoHideDock | NSApplicationPresentationAutoHideMenuBar
	for _, call := range []string{"event Resized", "AppSetPresentationOptions", "WindowSetFrameDisplay", "WindowSetMovable"} {
		for name, c := range map[string]struct {
			inside func(a, b *Window)
			after  NSApplicationPresentationOptions // when the first call has returned
			b      bool                             // is in simple fullscreen then
		}{
			"A closes, B enters":            {func(a, b *Window) { a.Close(); b.SetSimpleFullscreen(true) }, hidden, true},
			"B enters, A closes":            {func(a, b *Window) { b.SetSimpleFullscreen(true); a.Close() }, hidden, true},
			"A closes, B enters and leaves": {func(a, b *Window) { a.Close(); b.SetSimpleFullscreen(true); b.SetSimpleFullscreen(false) }, before, false},
			"B enters and leaves, A closes": {func(a, b *Window) { b.SetSimpleFullscreen(true); b.SetSimpleFullscreen(false); a.Close() }, before, false},
			"A leaves, B enters, A closes":  {func(a, b *Window) { a.SetSimpleFullscreen(false); b.SetSimpleFullscreen(true); a.Close() }, hidden, true},
			"B enters, A closes, B leaves":  {func(a, b *Window) { b.SetSimpleFullscreen(true); a.Close(); b.SetSimpleFullscreen(false) }, before, false},
			"A closes, B goes in and in": {func(a, b *Window) {
				a.Close()
				b.SetSimpleFullscreen(true)
				b.SetSimpleFullscreen(false)
				b.SetSimpleFullscreen(true)
			}, hidden, true},
		} {
			t.Run(call+"/"+name, func(t *testing.T) {
				f := newFake(t)
				f.options = before
				a, b := f.window(), f.window()
				defer b.Close()
				f.inside(call, func() { f.onCall = nil; c.inside(a, b) })
				a.SetSimpleFullscreen(true)
				equal(t, "options", f.options, c.after)
				equal(t, "B in simple fullscreen", b.SimpleFullscreen(), c.b)
				b.SetSimpleFullscreen(false)
				equal(t, "options at the end", f.options, before)
			})
		}
	}
	t.Run("B leaves inside, A closes", func(t *testing.T) {
		f := newFake(t)
		f.options = before
		a, b := f.window(), f.window()
		defer b.Close()
		b.SetSimpleFullscreen(true)
		f.inside("event Resized", func() { b.SetSimpleFullscreen(false); a.Close() })
		a.SetSimpleFullscreen(true)
		equal(t, "options", f.options, before)
	})
	t.Run("three windows", func(t *testing.T) {
		f := newFake(t)
		f.options = before
		a, b, c := f.window(), f.window(), f.window()
		defer c.Close()
		f.inside("event Resized", func() {
			f.inside("event Resized", func() { f.onCall = nil; c.SetSimpleFullscreen(true); b.Close(); a.Close() })
			b.SetSimpleFullscreen(true)
		})
		a.SetSimpleFullscreen(true)
		equal(t, "options", f.options, hidden)
		c.SetSimpleFullscreen(false)
		equal(t, "options at the end", f.options, before)
	})
	t.Run("three windows, one closed", func(t *testing.T) {
		f := newFake(t)
		f.options = before
		a, b, c := f.window(), f.window(), f.window()
		defer c.Close()
		b.SetMaximized(true) // keeps its delegate
		f.inside("event Resized", func() {
			f.onCall = nil
			b.SetSimpleFullscreen(true)
			b.Close()
			c.SetSimpleFullscreen(true)
			a.Close()
		})
		a.SetSimpleFullscreen(true)
		equal(t, "options", f.options, hidden)
		c.SetSimpleFullscreen(false)
		equal(t, "options at the end", f.options, before)
	})
	t.Run("exclusive", func(t *testing.T) {
		f := newFake(t)
		a, b := f.window(), f.window()
		defer b.Close()
		states["borderless"](f, a)
		options := f.options
		f.inside("AppSetPresentationOptions", func() { f.onCall = nil; a.Close(); b.SetSimpleFullscreen(true) })
		f.enterExclusive(a)
		equal(t, "options", f.options, hidden)
		b.SetSimpleFullscreen(false)
		equal(t, "options at the end", f.options, options)
	})
	t.Run("refused release", func(t *testing.T) {
		f := newFake(t)
		a, b := f.window(), f.window()
		defer b.Close()
		states["exclusive"](f, a)
		options := f.options
		f.fail["DisplayRelease"] = true
		f.inside("DisplayRestorePermanentConfiguration", func() { f.onCall = nil; b.SetSimpleFullscreen(true) })
		if a.SetFullscreen(borderless(nil)) == nil {
			t.Error("no error")
		}
		equal(t, "options", f.options, hidden)
		b.SetSimpleFullscreen(false)
		equal(t, "options at the end", f.options, options)
		f.fail["DisplayRelease"] = false
		_ = a.SetFullscreen(nil)
		a.Close()
	})
}

// TestClosedInsideStyleChange: a window that is closed by its new style gets no responder.
func TestClosedInsideStyleChange(t *testing.T) {
	for name, op := range map[string]func(*Window){
		"style": func(w *Window) { w.SetResizable(false) }, "simple": func(w *Window) { w.SetSimpleFullscreen(true) },
	} {
		f := newFake(t)
		w := f.window()
		f.since()
		f.inside("WindowSetStyleMask", w.Close)
		op(w)
		if contains(f.since(), "WindowClose", "WindowMakeFirstResponder") {
			t.Error(name, "gives a closed window a responder")
		}
	}
}

// TestRefusedFullscreen: every step that can be refused leaves all as it was, and works when
// it is tried again.
func TestRefusedFullscreen(t *testing.T) {
	start := map[string]func(*fake, *Window){
		"none": func(*fake, *Window) {}, "borderless": states["borderless"], "exclusive": states["exclusive"],
	}
	target := map[string]func(*fake) *tao.Fullscreen{
		"none":                 func(*fake) *tao.Fullscreen { return nil },
		"borderless elsewhere": func(*fake) *tao.Fullscreen { return borderless(ptr(tao.NewMonitorHandle(MonitorHandle{2}))) },
		"exclusive elsewhere":  func(f *fake) *tao.Fullscreen { return f.exclusive(2) },
	}
	for from, enter := range start {
		for to, make := range target {
			for _, refused := range []string{"ExecAsync", "DisplayCapture", "DisplaySetMode", "DisplayRelease"} {
				t.Run(from+"/"+to+"/"+refused, func(t *testing.T) {
					f := newFake(t)
					w := f.window()
					defer w.Close()
					enter(f, w)
					fullscreen := make(f)
					defer closeFullscreen(fullscreen)
					type picture struct {
						window   object
						options  NSApplicationPresentationOptions
						state    string
						captured string
						queued   int
					}
					look := func() picture {
						state := w.Fullscreen()
						defer closeFullscreen(state)
						p := picture{*f.native(w), f.options, fmt.Sprintf("none=%v exclusive=%v", state == nil, state.IsExclusive()), fmt.Sprint(f.captured), 0}
						p.window.buttons, p.window.normal = nil, nil
						return p
					}
					before := look()
					f.fail[refused] = true
					err := w.SetFullscreen(fullscreen)
					if err == nil {
						f.fail[refused] = false
						f.drain()
						return // this change does not need it
					}
					f.drain()
					if after := look(); !reflect.DeepEqual(after, before) {
						t.Errorf("before %+v\nafter  %+v", before, after)
					}
					f.fail[refused] = false
					if err := w.SetFullscreen(fullscreen); err != nil {
						t.Fatal("tried again:", err)
					}
					f.drain()
					equal(t, "native fullscreen", f.native(w).fullscreen, fullscreen != nil)
				})
			}
		}
	}
}

// TestInterruptedCapture: a window closed at any point of a change to an exclusive mode gives
// back the display it was taking, and only that.
func TestInterruptedCapture(t *testing.T) {
	for _, call := range []string{"DisplayCapture", "DisplaySetMode", "DisplayFade 0.6", "DisplayReleaseFadeReservation"} {
		for _, from := range []string{"normal", "borderless", "exclusive"} {
			t.Run(from+"/"+call, func(t *testing.T) {
				f := newFake(t)
				w := f.window()
				states[from](f, w)
				mode := f.exclusive(2)
				defer mode.Exclusive.Close()
				name, _, fade := strings.Cut(call, " ")
				n := 0
				f.onCall = func(_ int, c string) {
					if c == name {
						if n++; n == 1 && !fade || n == 2 {
							f.onCall = nil
							w.Close()
						}
					}
				}
				if err := w.SetFullscreen(mode); !errors.Is(err, ErrWindowClosed) {
					t.Errorf("SetFullscreen returned %v", err)
				}
				equal(t, "the new display", f.captured[2], false)
				equal(t, "the old display", f.captured[1], from == "exclusive")
				f.since()
				f.drain()
				if log := f.since(); contains(log, "WindowToggleFullScreen") {
					t.Error("toggled")
				}
			})
		}
	}
}

// TestInterruptedModeChange: the display that a complete session holds is not given back when
// the window is closed inside the change to another mode of it, as when it is closed later.
func TestInterruptedModeChange(t *testing.T) {
	for _, call := range []string{"DisplaySetMode", "DisplayReleaseFadeReservation"} {
		f := newFake(t)
		w := f.window()
		f.enterExclusive(w)
		f.drain()
		modes := MonitorHandle{1}.VideoModes()
		f.inside(call, w.Close)
		if err := w.SetFullscreen(&tao.Fullscreen{Exclusive: &modes[1]}); !errors.Is(err, ErrWindowClosed) {
			t.Error(err)
		}
		equal(t, "captured", f.captured[1], true)
		for i := range modes {
			modes[i].Close()
		}
	}
}

// TestRefusedFullscreenKeepsANewerPosition: the application moves the window on the way.
func TestRefusedFullscreenKeepsANewerPosition(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	mode := f.exclusive(2)
	defer mode.Exclusive.Close()
	f.fail["DisplaySetMode"] = true
	f.inside("DisplayCapture", func() { w.SetOuterPosition(dpi.LogicalPosition{X: 10, Y: 20}) })
	if w.SetFullscreen(mode) == nil {
		t.Error("no error")
	}
	equal(t, "origin", f.native(w).frame.Origin, NSPoint{10, 900 - 20 - 428})
}

// TestClosedBeforeItHasAView: the window is closed at the first call that can do so.
func TestClosedBeforeItHasAView(t *testing.T) {
	for _, viewFails := range []bool{false, true} {
		f := newFake(t)
		parent := f.window()
		f.fail["Init view"] = viewFails
		p := DefaultPlatformSpecificWindowBuilderAttributes()
		p.Parent = parent.NSWindow()
		f.inside("WindowSetTitle", func() {
			for id := range windows {
				if id != p.Parent {
					f.WindowClose(id)
				}
			}
		})
		f.since()
		w, err := NewWindow(attributes(), p)
		if w != nil || err == nil || !viewFails && !errors.Is(err, ErrWindowClosed) {
			t.Errorf("NewWindow returned %v, %v", w, err)
		}
		if log := f.since(); contains(log, "WindowAddChildWindow") || contains(log, "WindowSetDelegate") {
			t.Errorf("the closed window was attached: %v", log)
		}
		f.onCall = nil
		parent.Close()
	}
}

// TestMonitorOnOtherThread: a monitor asks for its screen on the main thread, wherever it is
// used or printed.
func TestMonitorOnOtherThread(t *testing.T) {
	f := newFake(t)
	w := f.window()
	monitor := w.AvailableMonitors()[0]
	f.threads = true
	done := make(chan struct{})
	go func() {
		defer close(done)
		equal(t, "scale", monitor.ScaleFactor(), 2)
		equal(t, "size", monitor.Size(), dpi.PhysicalSize{Width: 2880, Height: 1800})
		equal(t, "position", monitor.Position(), dpi.PhysicalPosition{})
		if s := fmt.Sprint(monitor); !strings.Contains(s, "scale_factor: 2") {
			t.Error(s)
		}
	}()
	for {
		select {
		case <-done:
			f.threads = false
			f.fail["RunOnMain"] = true
			equal(t, "scale without a main thread", monitor.ScaleFactor(), 1)
			f.fail["RunOnMain"] = false
			w.Close()
			return
		default:
			f.drain()
		}
	}
}

// TestZoomedWithoutTitleBar: less than one point of difference to the screen counts.
func TestZoomedWithoutTitleBar(t *testing.T) {
	f := newFake(t)
	w := f.window(func(a *tao.WindowAttributes) { a.Decorations = false })
	defer w.Close()
	full := f.visibleFrame(f.monitors[0])
	for _, c := range []struct {
		width, height float64
		want          bool
	}{{0, 0, true}, {0.5, 0, true}, {0, 0.5, true}, {1, 0, false}, {0, 1, false}, {50, 0, false}, {0, 50, false}, {-1, 0, false}} {
		frame := full
		frame.Size.Width -= c.width
		frame.Size.Height -= c.height
		f.setFrame(ID(w.id), frame)
		equal(t, fmt.Sprintf("%v less", NSSize{c.width, c.height}), w.IsMaximized(), c.want)
	}
}

// TestResizedComesBeforeMoved: AppKit tells of a new origin and size at once with one message.
func TestResizedComesBeforeMoved(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	appState.(*application).events = nil
	frame := f.native(w).frame
	frame.Origin.X += 10
	frame.Size.Width += 20
	f.setFrame(ID(w.id), frame)
	var names []string
	for _, e := range f.events() {
		name, _, _ := strings.Cut(e, "{")
		names = append(names, name)
	}
	equal(t, "events", strings.Join(names, " "), "Resized Moved")
}

// TestMirroredScreens: two screens can have one UUID. The first counts, and no reference is
// left of the other.
func TestMirroredScreens(t *testing.T) {
	f := newFake(t)
	f.monitors[1].uuid = f.monitors[0].uuid
	for _, id := range []uint32{1, 2} {
		screen := MonitorHandle{id}.nsScreen()
		equal(t, "screen", screen, f.monitors[0].screen)
		equal(t, "references", f.objects[screen].refs, 2)
		equal(t, "references of the other", f.objects[f.monitors[1].screen].refs, 1)
		f.Release(screen)
		equal(t, "scale", MonitorHandle{id}.ScaleFactor(), 2)
	}
}

// The top-level AppKit event loop drains temporary responder objects
// when it finishes dispatch. A nested pool in sendEvent: drains them
// before control has even returned to NSApplication.
func TestWindowEventUsesAppKitPool(t *testing.T) {
	f := newFake(t)
	w := f.window()
	defer w.Close()
	var temporary ID
	f.AutoreleasePool(func() {
		e := f.newEvent(10) // NSEventTypeKeyDown
		defer f.Release(e)
		f.onCall = func(_ int, call string) {
			if call == "WindowSuperSendEvent" {
				temporary = f.object("responder result")
				f.autorelease(temporary)
			}
		}
		windowSendEvent(ID(w.id), e)
		f.onCall = nil
		if temporary == 0 || f.objects[temporary].refs != 1 {
			t.Error("temporary responder result did not survive sendEvent:")
		}
	})
	if temporary != 0 && f.objects[temporary].refs != 0 {
		t.Error("temporary responder result outlived the AppKit event")
	}
}
