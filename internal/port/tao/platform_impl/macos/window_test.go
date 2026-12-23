package macos

import (
	"errors"
	"fmt"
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

// TestCloseInsideCreation closes the window inside every call that creation makes, as the
// user can. The native window is known to AppKit before the Window exists.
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
						// The delegate watches from here on; before, nobody can close the window.
						if i == at && len(delegates) == 1 {
							for id, d := range delegates {
								if window := d.nsWindow; f.objects[id] != nil && f.objects[window].delegate != 0 {
									closed = true
									f.WindowClose(window)
								}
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
