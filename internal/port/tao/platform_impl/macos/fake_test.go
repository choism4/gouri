package macos

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
)

// fake is an Objective-C runtime with the little of AppKit that the window sees. It counts
// references, knows which thread is the main one, and calls the delegate from inside the
// calls that do so in AppKit. A broken rule is recorded, and fails the test at its end:
//
//   - a message to an object that has been deallocated,
//   - a release too much, an object or a display mode left over,
//   - a call away from the main thread that belongs there,
//   - an object autoreleased outside of a pool,
//   - a closed window that is shown, zoomed, moved to fullscreen, attached to a parent, given a
//     delegate or closed again,
//   - a display captured by a closed window, or left captured; only the display of a session
//     that was complete when its window was closed may stay, as in upstream,
//   - a fade that is not given back,
//   - a panic in a callback.
type fake struct {
	t    testing.TB
	main uint64 // the goroutine that plays the main thread
	// threads is set by a test that uses other goroutines. Without it all is the main thread;
	// asking for the goroutine is slow.
	threads bool

	mu      sync.Mutex
	errs    []string
	log     []string
	objects map[ID]*object
	next    ID
	pools   [][]ID
	queue   []func()

	// onCall runs after each call, with its number and name; the application in tests.
	onCall func(n int, name string)
	calls  int

	monitors []*monitor
	modes    map[CGDisplayModeRef]int // references
	fades    map[uint32]bool
	captured map[uint32]bool
	// established are the captured displays whose change of fullscreen has ended, and abandoned
	// those of them that a closed window has left. Upstream does not give them back.
	established map[uint32]bool
	abandoned   map[uint32]bool
	options     NSApplicationPresentationOptions
	appearance  string
	dark        bool // of the system
	tabbing     bool
	event       int // type of the current event, 0 for none
	badge       *string

	fail map[string]bool // functions that fail
	// animate is false for a system that never finishes a change to fullscreen.
	animate bool
	// reuse gives the address of the last deallocated window to the next one, as malloc does.
	reuse bool
	freed []ID
	files []string // on the dragging pasteboard
}

type object struct {
	kind      string
	refs      int
	permanent bool // belongs to the system

	// of a window
	frame                NSRect
	normal               *NSRect // while zoomed
	before               NSRect  // while in fullscreen
	style                NSWindowStyleMask
	level                int
	visible, key, mini   bool
	closed, fullscreen   bool
	delegate, content    ID
	color, parent        ID
	title, tab           string
	opaque, shadow, move bool
	edited, background   bool
	behavior             uint
	sharing              int
	min, max, increments NSSize
	later                bool // a delayed toggle waits
	buttons              map[NSWindowButton]ID
	// of a button, a view, an event or a cursor
	enabled, hidden bool
	eventType       int
	superview       ID
	name            string
	// of a screen
	monitor *monitor
}

// monitor is a display. bounds are those of Core Graphics.
type monitor struct {
	id     uint32
	uuid   byte
	bounds NSRect
	scale  float64
	modes  []CGDisplayModeRef
	screen ID
	gone   bool
}

const (
	titleBarHeight = 28
	firstMode      = CGDisplayModeRef(0x9000)
)

// newFake replaces the system for one test. Its end checks that nothing is left over; the
// test has to close its windows and video modes.
func newFake(t *testing.T) *fake {
	t.Helper()
	f := startFake(t)
	t.Cleanup(func() {
		for _, e := range f.end() {
			t.Error(e)
		}
	})
	return f
}

// startFake is newFake for tests that need many; they call end, which returns what is wrong.
func startFake(t testing.TB) *fake {
	f := &fake{
		t: t, main: goroutine(), next: 0x100,
		objects: map[ID]*object{}, modes: map[CGDisplayModeRef]int{},
		fades: map[uint32]bool{}, captured: map[uint32]bool{}, fail: map[string]bool{},
		established: map[uint32]bool{}, abandoned: map[uint32]bool{},
		animate: true, tabbing: true, appearance: "",
	}
	f.addMonitor(1, NSRect{Size: NSSize{Width: 1440, Height: 900}}, 2)
	f.addMonitor(2, NSRect{Origin: NSPoint{X: 1440}, Size: NSSize{Width: 1920, Height: 1080}}, 1)

	slog.SetDefault(slog.New(logHandler{f}))
	sys = f
	appState = &application{f: f}
	return f
}

func (f *fake) end() []string {
	f.check()
	slog.SetDefault(oldLog)
	sys, appState, cachedInvisibleCursor = native(), noAppState{}, 0
	clear(windows)
	clear(views)
	clear(delegates)
	presentationChanges = nil
	return f.errs
}

var oldLog = slog.Default()

func (f *fake) addMonitor(id uint32, bounds NSRect, scale float64) *monitor {
	m := &monitor{id: id, uuid: byte(id), bounds: bounds, scale: scale}
	for range 3 {
		mode := firstMode + CGDisplayModeRef(len(f.modes))
		f.modes[mode] = 0
		m.modes = append(m.modes, mode)
	}
	m.screen = f.object("screen")
	f.objects[m.screen].permanent = true
	f.objects[m.screen].monitor = m
	f.monitors = append(f.monitors, m)
	return m
}

func (f *fake) errorf(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if !slices.Contains(f.errs, message) {
		f.errs = append(f.errs, message)
	}
}

// check finds what is left over.
func (f *fake) check() {
	f.onCall = nil
	f.drain()
	if len(f.pools) != 0 {
		f.errorf("%d pools left", len(f.pools))
	}
	if cachedInvisibleCursor != 0 {
		f.Release(cachedInvisibleCursor)
	}
	for _, o := range f.objects {
		if !o.permanent && o.refs != 0 {
			f.errorf("%s leaked with %d references", o.kind, o.refs)
		}
		if o.permanent && o.refs != 1 {
			f.errorf("%s has %d references, not 1", o.kind, o.refs)
		}
	}
	for mode, refs := range f.modes {
		if refs != 0 {
			f.errorf("display mode %#x leaked with %d references", mode, refs)
		}
	}
	for display := range f.captured {
		if !f.abandoned[display] {
			f.errorf("display %d is still captured", display)
		}
	}
	for token := range f.fades {
		f.errorf("fade reservation %d is not released", token)
	}
	if n := len(presentationChanges); n != 0 {
		f.errorf("%d changes of the presentation options are left", n)
	}
	if n := len(windows) + len(views) + len(delegates); n != 0 {
		f.errorf("the state of %d objects is left", n)
	}
}

type logHandler struct{ f *fake }

func (h logHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h logHandler) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h logHandler) WithGroup(string) slog.Handler            { return h }
func (h logHandler) Handle(_ context.Context, r slog.Record) error {
	if strings.Contains(r.Message, "panic") || strings.Contains(r.Message, "conversion failed") {
		message := r.Message
		r.Attrs(func(a slog.Attr) bool { message += fmt.Sprintf(" %v", a); return true })
		h.f.errorf("%s", message)
	}
	return nil
}

func (f *fake) isMain() bool { return !f.threads || goroutine() == f.main }

func goroutine() uint64 {
	buf := make([]byte, 64)
	buf = bytes.TrimPrefix(buf[:runtime.Stack(buf, false)], []byte("goroutine "))
	var id uint64
	fmt.Sscan(string(buf), &id)
	return id
}

func (f *fake) object(kind string) ID {
	if n := len(f.freed); n > 0 && kind == "window" {
		id := f.freed[n-1]
		f.freed = f.freed[:n-1]
		f.objects[id] = &object{kind: kind, refs: 1}
		return id
	}
	f.next += 0x10
	f.objects[f.next] = &object{kind: kind, refs: 1}
	return f.next
}

// live returns an object, also one that is being deallocated.
func (f *fake) live(id ID, by string) *object {
	o := f.objects[id]
	switch {
	case id == 0:
		return &object{}
	case o == nil:
		f.errorf("%s: %#x is no object", by, id)
		return &object{}
	case o.refs <= 0:
		f.errorf("%s: the %s is deallocated", by, o.kind)
	}
	return o
}

// on begins a call: it checks the thread and the objects and writes the call down. What it
// returns ends the call, where the application may run.
func (f *fake) on(name string, args ...any) func() {
	f.onMain(name)
	if f.isMain() {
		f.settle()
	}
	return f.onAny(name, args...)
}

func (f *fake) onMain(name string) {
	if !f.isMain() {
		f.mu.Lock()
		f.errorf("%s away from the main thread", name)
		f.mu.Unlock()
	}
}

func (f *fake) onAny(name string, args ...any) func() {
	f.mu.Lock()
	entry := name
	for _, arg := range args {
		switch arg := arg.(type) {
		case ID:
			if o := f.live(arg, name); arg == 0 {
				entry += " nil"
			} else {
				entry += " " + o.kind
			}
		default:
			entry += fmt.Sprintf(" %v", arg)
		}
	}
	f.log = append(f.log, entry)
	f.mu.Unlock()
	return func() {
		if f.onCall != nil && f.isMain() {
			f.calls++
			f.onCall(f.calls, name)
		}
	}
}

// settle notes the captured displays that no change of fullscreen is working on.
func (f *fake) settle() {
	if len(f.captured) == len(f.established) {
		return
	}
	for _, d := range delegates {
		if d.applyingFullscreen {
			return
		}
	}
	maps.Copy(f.established, f.captured)
}

// open is for the calls that must not come after the window has been closed.
func (f *fake) open(window ID, name string) *object {
	o := f.live(window, name)
	if o.closed {
		f.errorf("%s on a closed window", name)
	}
	return o
}

// drain runs what is queued for the main thread, and what that queues.
func (f *fake) drain() {
	for range 1000 {
		f.mu.Lock()
		if len(f.queue) == 0 {
			f.mu.Unlock()
			return
		}
		fn := f.queue[0]
		f.queue = f.queue[1:]
		f.mu.Unlock()
		f.AutoreleasePool(fn)
	}
	f.errorf("the queue never ends")
}

func (f *fake) enqueue(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queue = append(f.queue, fn)
}

// callDelegate sends a message to the delegate of a window, if it has one.
func (f *fake) callDelegate(window ID, fn func(ID)) {
	if d := f.live(window, "callDelegate").delegate; d != 0 {
		f.live(d, "message to the delegate")
		fn(d)
	}
}

func (f *fake) setFrame(window ID, frame NSRect) {
	w := f.live(window, "setFrame")
	old := w.frame
	w.frame = frame
	if w.content != 0 {
		f.live(w.content, "setFrame").frame = NSRect{Size: f.contentRect(w, frame).Size}
	}
	if old.Size != frame.Size {
		f.callDelegate(window, delegateWindowDidResize)
	} else if old.Origin != frame.Origin {
		f.callDelegate(window, delegateWindowDidMove)
	}
}

func (f *fake) contentRect(w *object, frame NSRect) NSRect {
	if w.style&NSWindowStyleMaskTitled != 0 && w.style&NSWindowStyleMaskFullSizeContentView == 0 {
		frame.Size.Height -= titleBarHeight
	}
	return frame
}

// cocoaFrame is the frame of the screen: y goes up, from the bottom of the main screen.
func (f *fake) cocoaFrame(m *monitor) NSRect {
	r := m.bounds
	r.Origin.Y = f.monitors[0].bounds.Size.Height - (r.Origin.Y + r.Size.Height)
	return r
}

func (f *fake) monitorOf(w *object) *monitor {
	x := w.frame.Origin.X + w.frame.Size.Width/2
	y := w.frame.Origin.Y + w.frame.Size.Height/2
	for _, m := range f.monitors {
		r := f.cocoaFrame(m)
		if !m.gone && x >= r.Origin.X && x < r.Origin.X+r.Size.Width && y >= r.Origin.Y && y < r.Origin.Y+r.Size.Height {
			return m
		}
	}
	return nil
}

func (f *fake) monitor(id uint32) *monitor {
	for _, m := range f.monitors {
		if m.id == id && !m.gone {
			return m
		}
	}
	return nil
}

func (f *fake) code(name string) int32 {
	if f.fail[name] {
		return 1000
	}
	return 0
}

// The runtime.

func (f *fake) Retain(id ID) ID {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id != 0 {
		f.live(id, "Retain").refs++
	}
	return id
}

func (f *fake) Release(id ID) {
	if id == 0 {
		return
	}
	f.mu.Lock()
	o := f.live(id, "Release")
	o.refs--
	last := o.refs == 0
	f.mu.Unlock()
	if last {
		f.dealloc(id, o)
	}
}

func (f *fake) dealloc(id ID, o *object) {
	if o.permanent {
		f.errorf("%s released once too often", o.kind)
	}
	if !f.isMain() {
		f.errorf("%s deallocated away from the main thread", o.kind)
	}
	switch o.kind {
	case "window":
		if !o.closed && o.visible {
			f.errorf("a window is deallocated on screen")
		}
		if o.later {
			f.errorf("a window is deallocated with a message that waits for it")
		}
		deallocWindow(id)
		if f.reuse {
			f.freed = append(f.freed, id)
		}
		f.Release(o.content)
		f.Release(o.color)
		for _, button := range o.buttons {
			f.Release(button)
		}
	case "view":
		deallocView(id)
	case "delegate":
		deallocDelegate(id)
	}
}

func (f *fake) autorelease(id ID) {
	if id == 0 {
		return
	}
	if len(f.pools) == 0 {
		f.errorf("autoreleased without a pool")
		return
	}
	f.pools[len(f.pools)-1] = append(f.pools[len(f.pools)-1], id)
}

func (f *fake) AutoreleasePool(fn func()) {
	if !f.isMain() {
		fn()
		return
	}
	f.pools = append(f.pools, nil)
	defer func() {
		last := f.pools[len(f.pools)-1]
		f.pools = f.pools[:len(f.pools)-1]
		for _, id := range last {
			f.Release(id)
		}
	}()
	fn()
}

func (f *fake) IsMainThread() bool { return f.isMain() }

func (f *fake) RunOnMain(fn func()) error {
	if f.fail["RunOnMain"] {
		return ErrThreadGone
	}
	if f.isMain() {
		f.AutoreleasePool(fn)
		f.settle()
		return nil
	}
	done := make(chan struct{})
	f.enqueue(func() { defer close(done); fn() })
	<-done
	return nil
}

func (f *fake) ExecAsync(fn func()) error {
	if f.fail["ExecAsync"] {
		return ErrThreadGone
	}
	f.enqueue(fn)
	return nil
}

// The classes.

func (f *fake) alloc(kind string) ID {
	defer f.on("Alloc " + kind)()
	return f.object(kind)
}

// init consumes the reference if it fails.
func (f *fake) init(id ID) ID {
	name := "Init " + f.objects[id].kind
	defer f.on(name, id)()
	if f.fail[name] {
		f.Release(id)
		return 0
	}
	if f.fail[name+" moves"] {
		moved := f.object(f.objects[id].kind)
		o := *f.objects[id]
		o.refs = 1
		*f.objects[moved] = o
		*f.objects[id] = object{kind: "moved"}
		return moved
	}
	return id
}

func (f *fake) AllocTaoWindow() ID { return f.alloc("window") }

func (f *fake) InitTaoWindow(id ID, r NSRect, style NSWindowStyleMask) ID {
	w := f.objects[id]
	w.buttons = map[NSWindowButton]ID{}
	if style&NSWindowStyleMaskTitled != 0 {
		r.Size.Height += titleBarHeight
		bar, container := f.object("titlebar"), f.object("titlebar container")
		f.objects[bar].superview = container
		w.buttons[100], w.buttons[101] = bar, container
		for i, b := range []NSWindowButton{NSWindowCloseButton, NSWindowMiniaturizeButton, NSWindowZoomButton} {
			button := f.object("button")
			*f.objects[button] = object{
				kind: "button", refs: 1, enabled: true, superview: bar,
				frame: NSRect{Origin: NSPoint{X: 7 + 20*float64(i), Y: 6}, Size: NSSize{Width: 14, Height: 16}},
			}
			w.buttons[b] = button
		}
	}
	w.frame, w.style, w.opaque, w.shadow, w.move = r, style, true, true, true
	return f.init(id)
}

func (f *fake) AllocTaoView() ID              { return f.alloc("view") }
func (f *fake) InitTaoView(id ID) ID          { return f.init(id) }
func (f *fake) AllocTaoWindowDelegate() ID    { return f.alloc("delegate") }
func (f *fake) InitTaoWindowDelegate(d ID) ID { return f.init(d) }

func (f *fake) WindowSuperSetStyleMask(w ID, mask NSWindowStyleMask) {
	defer f.on("WindowSuperSetStyleMask", w, mask)()
	f.objects[w].style = mask
	f.setFrame(w, f.objects[w].frame)
}

func (f *fake) WindowSuperSendEvent(w, e ID) { defer f.on("WindowSuperSendEvent", w, e)() }

// The window.

func (f *fake) WindowSetReleasedWhenClosed(w ID, on bool) {
	defer f.on("WindowSetReleasedWhenClosed", w, on)()
}
func (f *fake) WindowSetTitle(w ID, title string) {
	defer f.on("WindowSetTitle", w, title)()
	f.objects[w].title = title
}
func (f *fake) WindowTitle(w ID) string {
	defer f.on("WindowTitle", w)()
	return f.objects[w].title
}
func (f *fake) WindowSetAcceptsMouseMovedEvents(w ID, on bool) {
	defer f.on("WindowSetAcceptsMouseMovedEvents", w, on)()
}
func (f *fake) WindowSetTitlebarAppearsTransparent(w ID, on bool) {
	defer f.on("WindowSetTitlebarAppearsTransparent", w, on)()
}
func (f *fake) WindowSetTitleVisibility(w ID, v int) {
	defer f.on("WindowSetTitleVisibility", w, v)()
}
func (f *fake) WindowStandardWindowButton(w ID, b NSWindowButton) ID {
	defer f.on("WindowStandardWindowButton", w, b)()
	return f.Retain(f.objects[w].buttons[b])
}
func (f *fake) WindowSetMovableByWindowBackground(w ID, on bool) {
	defer f.on("WindowSetMovableByWindowBackground", w, on)()
	f.objects[w].background = on
}
func (f *fake) WindowIsMovableByWindowBackground(w ID) bool {
	defer f.on("WindowIsMovableByWindowBackground", w)()
	return f.objects[w].background
}
func (f *fake) WindowPerformWindowDrag(w, e ID) { defer f.on("WindowPerformWindowDrag", w, e)() }
func (f *fake) WindowSetLevel(w ID, level int) {
	defer f.on("WindowSetLevel", w, level)()
	f.objects[w].level = level
}
func (f *fake) WindowLevel(w ID) int {
	defer f.on("WindowLevel", w)()
	return f.objects[w].level
}
func (f *fake) WindowSetSharingType(w ID, sharing int) {
	defer f.on("WindowSetSharingType", w, sharing)()
	f.objects[w].sharing = sharing
}
func (f *fake) WindowSetResizeIncrements(w ID, size NSSize) {
	defer f.on("WindowSetResizeIncrements", w, size)()
	f.objects[w].increments = size
}
func (f *fake) WindowAddChildWindow(parent, child ID, ordered int) {
	defer f.on("WindowAddChildWindow", parent, child, ordered)()
	f.open(child, "WindowAddChildWindow").parent = parent
}
func (f *fake) SetAllowsAutomaticWindowTabbing(on bool) {
	defer f.on("SetAllowsAutomaticWindowTabbing", on)()
	f.tabbing = on
}
func (f *fake) AllowsAutomaticWindowTabbing() bool {
	defer f.on("AllowsAutomaticWindowTabbing")()
	return f.tabbing
}
func (f *fake) WindowSetTabbingIdentifier(w ID, id string) {
	defer f.on("WindowSetTabbingIdentifier", w, id)()
	f.objects[w].tab = id
}
func (f *fake) WindowTabbingIdentifier(w ID) string {
	defer f.on("WindowTabbingIdentifier", w)()
	return f.objects[w].tab
}
func (f *fake) WindowSetHasShadow(w ID, on bool) {
	defer f.on("WindowSetHasShadow", w, on)()
	f.objects[w].shadow = on
}
func (f *fake) WindowHasShadow(w ID) bool {
	defer f.on("WindowHasShadow", w)()
	return f.objects[w].shadow
}
func (f *fake) WindowCenter(w ID) {
	defer f.on("WindowCenter", w)()
	r, s := f.objects[w].frame, f.cocoaFrame(f.monitors[0])
	r.Origin = NSPoint{X: s.Size.Width/2 - r.Size.Width/2, Y: s.Size.Height/2 - r.Size.Height/2}
	f.setFrame(w, r)
}
func (f *fake) WindowSetContentView(w, view ID) {
	defer f.on("WindowSetContentView", w, view)()
	o := f.objects[w]
	old := o.content
	o.content = f.Retain(view)
	f.Release(old)
	if view != 0 {
		f.objects[view].frame = NSRect{Size: f.contentRect(o, o.frame).Size}
		viewDidMoveToWindow(view)
	}
}
func (f *fake) WindowContentView(w ID) ID {
	defer f.on("WindowContentView", w)()
	return f.Retain(f.objects[w].content)
}
func (f *fake) WindowSetInitialFirstResponder(w, view ID) {
	defer f.on("WindowSetInitialFirstResponder", w, view)()
}
func (f *fake) WindowMakeFirstResponder(w, view ID) {
	defer f.on("WindowMakeFirstResponder", w, view)()
}
func (f *fake) WindowBackingScaleFactor(w ID) float64 {
	defer f.on("WindowBackingScaleFactor", w)()
	if m := f.monitorOf(f.objects[w]); m != nil {
		return m.scale
	}
	return 1
}
func (f *fake) WindowSetOpaque(w ID, on bool) {
	defer f.on("WindowSetOpaque", w, on)()
	f.objects[w].opaque = on
}
func (f *fake) WindowSetBackgroundColor(w, color ID) {
	defer f.on("WindowSetBackgroundColor", w, color)()
	o := f.objects[w]
	old := o.color
	o.color = f.Retain(color)
	f.Release(old)
}
func (f *fake) WindowRegisterForDraggedFilenames(w ID) {
	defer f.on("WindowRegisterForDraggedFilenames", w)()
}
func (f *fake) WindowSetDelegate(w, d ID) {
	defer f.on("WindowSetDelegate", w, d)()
	o := f.objects[w]
	if d != 0 {
		f.open(w, "WindowSetDelegate")
	}
	f.autorelease(f.Retain(o.delegate))
	o.delegate = d
}
func (f *fake) setKey(w ID, key bool) {
	o := f.objects[w]
	if o.key == key {
		return
	}
	o.key = key
	if key {
		f.callDelegate(w, delegateWindowDidBecomeKey)
	} else {
		f.callDelegate(w, delegateWindowDidResignKey)
	}
}
func (f *fake) WindowMakeKeyAndOrderFront(w ID) {
	defer f.on("WindowMakeKeyAndOrderFront", w)()
	f.open(w, "WindowMakeKeyAndOrderFront").visible = true
	if windowCanBecomeKey(w) {
		f.setKey(w, true)
	}
}
func (f *fake) WindowOrderFront(w ID) {
	defer f.on("WindowOrderFront", w)()
	f.open(w, "WindowOrderFront").visible = true
}
func (f *fake) WindowOrderOut(w ID) {
	defer f.on("WindowOrderOut", w)()
	f.objects[w].visible = false
	f.setKey(w, false)
}
func (f *fake) WindowClose(w ID) {
	defer f.on("WindowClose", w)()
	f.open(w, "WindowClose")
	windowClose(w)
}
func (f *fake) WindowSuperClose(w ID) {
	defer f.on("WindowSuperClose", w)()
	o := f.objects[w]
	f.Retain(w)
	f.callDelegate(w, delegateWindowWillClose)
	o.visible, o.key, o.closed = false, false, true
	maps.Copy(f.abandoned, f.established)
	f.autorelease(w)
}
func (f *fake) WindowSetStyleMask(w ID, mask NSWindowStyleMask) {
	defer f.on("WindowSetStyleMask", w, mask)()
	windowSetStyleMask(w, mask)
}
func (f *fake) WindowStyleMask(w ID) NSWindowStyleMask {
	defer f.on("WindowStyleMask", w)()
	return f.objects[w].style
}
func (f *fake) WindowIsMiniaturized(w ID) bool {
	defer f.on("WindowIsMiniaturized", w)()
	return f.objects[w].mini
}
func (f *fake) WindowIsVisible(w ID) bool {
	defer f.on("WindowIsVisible", w)()
	return f.objects[w].visible
}
func (f *fake) WindowIsKeyWindow(w ID) bool {
	defer f.on("WindowIsKeyWindow", w)()
	return f.objects[w].key
}
func (f *fake) visibleFrame(m *monitor) NSRect {
	r := f.cocoaFrame(m)
	r.Size.Height -= 25 // the menu bar
	return r
}
func (f *fake) WindowIsZoomed(w ID) bool {
	defer f.on("WindowIsZoomed", w)()
	return f.objects[w].normal != nil
}
func (f *fake) WindowZoom(w ID) {
	defer f.on("WindowZoom", w)()
	o := f.open(w, "WindowZoom")
	if o.normal != nil {
		frame := *o.normal
		o.normal = nil
		f.setFrame(w, frame)
	} else if m := f.monitorOf(o); m != nil {
		normal := o.frame
		o.normal = &normal
		f.setFrame(w, f.visibleFrame(m))
	}
}

// WindowToggleFullScreen calls the delegate as AppKit does: at once for the beginning, and
// from the main loop for the end.
func (f *fake) WindowToggleFullScreen(w ID) {
	defer f.on("WindowToggleFullScreen", w)()
	o := f.open(w, "WindowToggleFullScreen")
	o.visible = true
	f.Retain(w)
	if o.fullscreen {
		f.callDelegate(w, delegateWindowWillExitFullScreen)
	} else {
		f.callDelegate(w, delegateWindowWillEnterFullScreen)
		f.callDelegate(w, func(d ID) {
			f.options = delegateWindowWillUseFullScreenPresentationOptions(d, NSApplicationPresentationFullScreen|
				NSApplicationPresentationAutoHideDock|NSApplicationPresentationAutoHideMenuBar)
		})
	}
	if !f.animate {
		f.Release(w)
		return
	}
	f.enqueue(func() {
		defer f.Release(w)
		if o.closed {
			f.options = 0
			return
		}
		if f.fail["fullscreen"] && !o.fullscreen {
			f.callDelegate(w, delegateWindowDidFailToEnterFullScreen)
			return
		}
		o.fullscreen = !o.fullscreen
		if o.fullscreen {
			if m := f.monitorOf(o); m != nil {
				o.before = o.frame
				f.setFrame(w, f.cocoaFrame(m))
			}
			f.callDelegate(w, delegateWindowDidEnterFullScreen)
		} else {
			f.options = 0
			f.setFrame(w, o.before)
			f.callDelegate(w, delegateWindowDidExitFullScreen)
		}
	})
}
func (f *fake) WindowToggleFullScreenAfterDelay(w ID, seconds float64) {
	defer f.on("WindowToggleFullScreenAfterDelay", w, seconds)()
	o := f.open(w, "WindowToggleFullScreenAfterDelay")
	o.later = true
	f.Retain(w)
	f.enqueue(func() {
		if o.later { // else canceled
			o.later = false
			f.WindowToggleFullScreen(w)
			f.Release(w)
		}
	})
}
func (f *fake) WindowCancelToggleFullScreen(w ID) {
	defer f.on("WindowCancelToggleFullScreen", w)()
	if o := f.objects[w]; o.later {
		o.later = false
		f.Release(w)
	}
}
func (f *fake) WindowFrame(w ID) NSRect {
	defer f.on("WindowFrame", w)()
	return f.objects[w].frame
}
func (f *fake) WindowContentRectForFrameRect(w ID, r NSRect) NSRect {
	defer f.on("WindowContentRectForFrameRect", w, r)()
	return f.contentRect(f.objects[w], r)
}
func (f *fake) WindowSetFrameTopLeftPoint(w ID, p NSPoint) {
	defer f.on("WindowSetFrameTopLeftPoint", w, p)()
	r := f.objects[w].frame
	r.Origin = NSPoint{X: p.X, Y: p.Y - r.Size.Height}
	f.setFrame(w, r)
}
func (f *fake) WindowSetContentSize(w ID, s NSSize) {
	defer f.on("WindowSetContentSize", w, s)()
	o := f.objects[w]
	r := o.frame
	s.Height += r.Size.Height - f.contentRect(o, r).Size.Height
	r.Origin.Y += r.Size.Height - s.Height
	r.Size = s
	f.setFrame(w, r)
}
func (f *fake) WindowSetMinSize(w ID, s NSSize) {
	defer f.on("WindowSetMinSize", w, s)()
	f.objects[w].min = s
}
func (f *fake) WindowSetMaxSize(w ID, s NSSize) {
	defer f.on("WindowSetMaxSize", w, s)()
	f.objects[w].max = s
}
func (f *fake) WindowSetFrameDisplay(w ID, r NSRect, display bool) {
	defer f.on("WindowSetFrameDisplay", w, r, display)()
	f.setFrame(w, r)
}
func (f *fake) WindowSetFrameDisplayAnimate(w ID, r NSRect, display, animate bool) {
	defer f.on("WindowSetFrameDisplayAnimate", w, r, display, animate)()
	f.open(w, "WindowSetFrameDisplayAnimate")
	f.setFrame(w, r)
}
func (f *fake) WindowInvalidateCursorRectsForView(w, view ID) {
	defer f.on("WindowInvalidateCursorRectsForView", w, view)()
}
func (f *fake) WindowSetIgnoresMouseEvents(w ID, on bool) {
	defer f.on("WindowSetIgnoresMouseEvents", w, on)()
}
func (f *fake) WindowScreen(w ID) ID {
	defer f.on("WindowScreen", w)()
	if m := f.monitorOf(f.objects[w]); m != nil {
		return f.Retain(m.screen)
	}
	return 0
}
func (f *fake) WindowMiniaturize(w, sender ID) {
	defer f.on("WindowMiniaturize", w, sender)()
	f.open(w, "WindowMiniaturize").mini = true
	f.setKey(w, false)
}
func (f *fake) WindowDeminiaturize(w, sender ID) {
	defer f.on("WindowDeminiaturize", w, sender)()
	f.open(w, "WindowDeminiaturize").mini = false
	f.setKey(w, true)
}
func (f *fake) has(name string, w ID, mask NSWindowStyleMask) bool {
	defer f.on(name, w)()
	return f.objects[w].style&mask != 0
}
func (f *fake) WindowIsResizable(w ID) bool {
	return f.has("WindowIsResizable", w, NSWindowStyleMaskResizable)
}
func (f *fake) WindowIsMiniaturizable(w ID) bool {
	return f.has("WindowIsMiniaturizable", w, NSWindowStyleMaskMiniaturizable)
}
func (f *fake) WindowHasCloseBox(w ID) bool {
	return f.has("WindowHasCloseBox", w, NSWindowStyleMaskClosable)
}
func (f *fake) WindowCollectionBehavior(w ID) uint {
	defer f.on("WindowCollectionBehavior", w)()
	return f.objects[w].behavior
}
func (f *fake) WindowSetCollectionBehavior(w ID, b uint) {
	defer f.on("WindowSetCollectionBehavior", w, b)()
	f.objects[w].behavior = b
}
func (f *fake) WindowSetMovable(w ID, on bool) {
	defer f.on("WindowSetMovable", w, on)()
	f.objects[w].move = on
}
func (f *fake) WindowSetDocumentEdited(w ID, on bool) {
	defer f.on("WindowSetDocumentEdited", w, on)()
	f.objects[w].edited = on
}
func (f *fake) WindowIsDocumentEdited(w ID) bool {
	defer f.on("WindowIsDocumentEdited", w)()
	return f.objects[w].edited
}

// Views and buttons.

func (f *fake) ViewSetWantsBestResolutionOpenGLSurface(v ID, on bool) {
	defer f.on("ViewSetWantsBestResolutionOpenGLSurface", v, on)()
}
func (f *fake) ViewSetWantsLayer(v ID, on bool) { defer f.on("ViewSetWantsLayer", v, on)() }
func (f *fake) ViewSetPostsFrameChangedNotifications(v ID, on bool) {
	defer f.on("ViewSetPostsFrameChangedNotifications", v, on)()
}
func (f *fake) ViewObserveFrameChanges(v ID) { defer f.on("ViewObserveFrameChanges", v)() }
func (f *fake) ViewFrame(v ID) NSRect {
	defer f.on("ViewFrame", v)()
	return f.objects[v].frame
}
func (f *fake) ViewSetFrame(v ID, r NSRect) {
	defer f.on("ViewSetFrame", v, r)()
	f.objects[v].frame = r
}
func (f *fake) ViewSetFrameOrigin(v ID, p NSPoint) {
	defer f.on("ViewSetFrameOrigin", v, p)()
	f.objects[v].frame.Origin = p
}
func (f *fake) ViewSuperview(v ID) ID {
	defer f.on("ViewSuperview", v)()
	return f.Retain(f.objects[v].superview)
}
func (f *fake) ViewSetHidden(v ID, on bool) {
	defer f.on("ViewSetHidden", v, on)()
	f.objects[v].hidden = on
}
func (f *fake) ViewVisibleRect(v ID) NSRect {
	defer f.on("ViewVisibleRect", v)()
	return NSRect{Size: f.objects[v].frame.Size}
}
func (f *fake) ViewBounds(v ID) NSRect {
	defer f.on("ViewBounds", v)()
	return NSRect{Size: f.objects[v].frame.Size}
}
func (f *fake) ViewAddTrackingRect(v ID, r NSRect) int {
	defer f.on("ViewAddTrackingRect", v, r)()
	f.next++
	return int(f.next)
}
func (f *fake) ViewRemoveTrackingRect(v ID, tag int) {
	defer f.on("ViewRemoveTrackingRect", v)()
}
func (f *fake) ViewAddCursorRect(v ID, r NSRect, cursor ID) {
	defer f.on("ViewAddCursorRect", v, f.live(cursor, "ViewAddCursorRect").name)()
}
func (f *fake) ControlSetEnabled(c ID, on bool) {
	defer f.on("ControlSetEnabled", c, on)()
	f.objects[c].enabled = on
}
func (f *fake) ControlIsEnabled(c ID) bool {
	defer f.on("ControlIsEnabled", c)()
	return f.objects[c].enabled
}

// The application.

func (f *fake) AppPresentationOptions() NSApplicationPresentationOptions {
	defer f.on("AppPresentationOptions")()
	return f.options
}
func (f *fake) AppSetPresentationOptions(o NSApplicationPresentationOptions) {
	defer f.on("AppSetPresentationOptions", o)()
	f.options = o
}
func (f *fake) AppActivateIgnoringOtherApps(on bool) {
	defer f.on("AppActivateIgnoringOtherApps", on)()
}
func (f *fake) newEvent(kind int) ID {
	e := f.object("event")
	f.objects[e].eventType = kind
	return e
}
func (f *fake) AppCurrentEvent() ID {
	defer f.on("AppCurrentEvent")()
	if f.event == 0 {
		return 0
	}
	return f.newEvent(f.event)
}
func (f *fake) AppRequestUserAttention(kind int) { defer f.on("AppRequestUserAttention", kind)() }
func (f *fake) AppRespondsToEffectiveAppearance() bool {
	defer f.on("AppRespondsToEffectiveAppearance")()
	return !f.fail["effectiveAppearance"]
}
func (f *fake) AppBestMatchForEffectiveAppearance(names []string) string {
	defer f.on("AppBestMatchForEffectiveAppearance")()
	if f.appearance == appearanceDarkAqua || f.appearance == "" && f.dark {
		return appearanceDarkAqua
	}
	return appearanceAqua
}
func (f *fake) AppSetAppearanceNamed(name string) {
	defer f.on("AppSetAppearanceNamed", name)()
	f.appearance = name
}
func (f *fake) AppSetDockBadgeLabel(label *string) {
	defer f.on("AppSetDockBadgeLabel")()
	f.badge = label
}
func (f *fake) AppOrderFrontCharacterPalette() { defer f.on("AppOrderFrontCharacterPalette")() }
func (f *fake) AppKitVersionNumber() float64   { return 2000 }

func (f *fake) EventType(e ID) int {
	defer f.on("EventType", e)()
	return f.objects[e].eventType
}
func (f *fake) EventLeftMouseDownFrom(e ID) ID {
	defer f.on("EventLeftMouseDownFrom", e)()
	return f.newEvent(NSEventTypeLeftMouseDown)
}
func (f *fake) EventMouseLocation() NSPoint {
	defer f.on("EventMouseLocation")()
	return NSPoint{X: 100, Y: 200}
}

// Screens.

func (f *fake) Screens() []ID {
	defer f.on("Screens")()
	var screens []ID
	for _, m := range f.monitors {
		if !m.gone {
			screens = append(screens, f.Retain(m.screen))
		}
	}
	return screens
}
func (f *fake) MainScreen() ID {
	defer f.on("MainScreen")()
	if f.fail["MainScreen"] {
		return 0
	}
	return f.Retain(f.monitors[0].screen)
}
func (f *fake) ScreenFrame(s ID) NSRect {
	defer f.on("ScreenFrame", s)()
	return f.cocoaFrame(f.objects[s].monitor)
}
func (f *fake) ScreenVisibleFrame(s ID) NSRect {
	defer f.on("ScreenVisibleFrame", s)()
	return f.visibleFrame(f.objects[s].monitor)
}
func (f *fake) ScreenBackingScaleFactor(s ID) float64 {
	defer f.on("ScreenBackingScaleFactor", s)()
	return f.objects[s].monitor.scale
}
func (f *fake) ScreenNumber(s ID) (uint32, bool) {
	defer f.on("ScreenNumber", s)()
	return f.objects[s].monitor.id, true
}
func (f *fake) IsEqual(a, b ID) bool { defer f.on("IsEqual", a, b)(); return a == b }

func (f *fake) ColorWithRGBA(r, g, b, a float64) ID {
	defer f.on("ColorWithRGBA", r, g, b, a)()
	return f.object("color")
}
func (f *fake) ColorClear() ID { defer f.on("ColorClear")(); return f.object("clear color") }

func (f *fake) NewInputContext(v ID) ID {
	defer f.on("NewInputContext", v)()
	return f.object("input context")
}
func (f *fake) InputContextInvalidateCharacterCoordinates(c ID) {
	defer f.on("InputContextInvalidateCharacterCoordinates", c)()
}
func (f *fake) ObserveThemeChanges(d ID) { defer f.on("ObserveThemeChanges", d)() }
func (f *fake) PerformThemeChangeOnMainThread(d ID) {
	defer f.onAny("PerformThemeChangeOnMainThread", d)()
	f.Retain(d)
	f.enqueue(func() {
		defer f.Release(d)
		delegateEffectiveAppearanceDidChangedOnMainThread(d)
	})
}
func (f *fake) DraggingFilenames(ID) []string { defer f.on("DraggingFilenames")(); return f.files }

func (f *fake) CursorRespondsTo(name string) bool {
	defer f.on("CursorRespondsTo", name)()
	return !f.fail[name]
}
func (f *fake) CursorNamed(name string) ID {
	defer f.on("CursorNamed", name)()
	c := f.object("cursor")
	f.objects[c].name = name
	return c
}
func (f *fake) CursorWithImage(image ID, p NSPoint) ID {
	defer f.on("CursorWithImage", image, p)()
	c := f.object("cursor")
	f.objects[c].name = f.objects[image].name
	return c
}
func (f *fake) ImageByReferencingFile(path string) ID {
	defer f.on("ImageByReferencingFile")()
	if f.fail["image"] {
		return 0
	}
	i := f.object("image")
	f.objects[i].name = path[strings.LastIndex(path, "cursors/"):]
	return i
}
func (f *fake) ImageWithData(data []byte) ID {
	defer f.on("ImageWithData", len(data))()
	i := f.object("image")
	f.objects[i].name = "invisible"
	return i
}
func (f *fake) PlistNumbers(path string, keys ...string) ([]float64, bool) {
	defer f.on("PlistNumbers")()
	return []float64{3, 4}, !f.fail["plist"]
}

// Displays.

func (f *fake) DisplayMain() uint32 { return f.monitors[0].id }
func (f *fake) DisplaysActive() (ids []uint32, code int32) {
	defer f.onAny("DisplaysActive")()
	for _, m := range f.monitors {
		if !m.gone {
			ids = append(ids, m.id)
		}
	}
	return ids, f.code("DisplaysActive")
}
func (f *fake) bounds(id uint32) NSRect {
	if m := f.monitor(id); m != nil {
		return m.bounds
	}
	return NSRect{}
}
func (f *fake) DisplayPixelsHigh(id uint32) uint { return uint(f.bounds(id).Size.Height) }
func (f *fake) DisplayPixelsWide(id uint32) uint { return uint(f.bounds(id).Size.Width) }
func (f *fake) DisplayBounds(id uint32) NSRect   { return f.bounds(id) }
func (f *fake) DisplayModelNumber(id uint32) uint32 {
	if f.monitor(id) == nil {
		return math.MaxUint32
	}
	return 40000 + id
}
func (f *fake) DisplayUUID(id uint32) ([16]byte, bool) {
	defer f.onAny("DisplayUUID", id)()
	if m := f.monitor(id); m != nil {
		return [16]byte{m.uuid}, true
	}
	return [16]byte{}, false
}
func (f *fake) DisplayCapture(id uint32) int32 {
	defer f.on("DisplayCapture", id)()
	if f.fail["DisplayCapture"] {
		return 1000
	}
	for _, o := range f.objects {
		if o.closed {
			f.errorf("a closed window captures a display")
		}
	}
	f.captured[id] = true
	return 0
}
func (f *fake) DisplayRelease(id uint32) int32 {
	defer f.on("DisplayRelease", id)()
	if f.fail["DisplayRelease"] {
		return 1000
	}
	if !f.captured[id] {
		f.errorf("display %d released but not captured", id)
	}
	delete(f.captured, id)
	delete(f.established, id)
	return 0
}
func (f *fake) DisplayRestorePermanentConfiguration() {
	defer f.on("DisplayRestorePermanentConfiguration")()
}
func (f *fake) DisplaySetMode(id uint32, mode CGDisplayModeRef) int32 {
	defer f.on("DisplaySetMode", id)()
	if f.modes[mode] <= 0 {
		f.errorf("DisplaySetMode with a display mode that nobody holds")
	}
	return f.code("DisplaySetMode")
}
func (f *fake) DisplayAcquireFadeReservation(seconds float32) (uint32, int32) {
	defer f.on("DisplayAcquireFadeReservation", seconds)()
	if f.fail["fade"] {
		return 0, 1000
	}
	f.next++
	f.fades[uint32(f.next)] = true
	return uint32(f.next), 0
}
func (f *fake) DisplayFade(token uint32, duration, from, to float32, synchronous bool) {
	defer f.on("DisplayFade", duration, from, to, synchronous)()
	if !f.fades[token] {
		f.errorf("DisplayFade without a reservation")
	}
}
func (f *fake) DisplayReleaseFadeReservation(token uint32) {
	defer f.on("DisplayReleaseFadeReservation")()
	delete(f.fades, token)
}
func (f *fake) DisplayShieldingWindowLevel() int32 { return math.MaxInt32 - 1 }
func (f *fake) DisplayAssociateMouseAndCursorPosition(on bool) int32 {
	defer f.on("DisplayAssociateMouseAndCursorPosition", on)()
	return f.code("associate")
}
func (f *fake) DisplayWarpMouseCursorPosition(p NSPoint) int32 {
	defer f.on("DisplayWarpMouseCursorPosition", p)()
	return f.code("warp")
}

// Display modes. The references of the modes that the system keeps are not counted.

func (f *fake) DisplayCopyAllModes(id uint32) ID {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.monitor(id) == nil || f.fail["DisplayCopyAllModes"] {
		return 0
	}
	array := f.object("mode array")
	f.objects[array].monitor = f.monitor(id)
	return array
}
func (f *fake) ArrayCount(a ID) int { return len(f.live(a, "ArrayCount").monitor.modes) }
func (f *fake) ArrayMode(a ID, i int) CGDisplayModeRef {
	return f.live(a, "ArrayMode").monitor.modes[i]
}
func (f *fake) CFRelease(id ID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.live(id, "CFRelease").refs--
}
func (f *fake) ModeRetain(m CGDisplayModeRef) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modes[m]++
}
func (f *fake) ModeRelease(m CGDisplayModeRef) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modes[m]--
	if f.modes[m] < 0 {
		f.errorf("display mode %#x released once too often", m)
	}
}

func (f *fake) mode(m CGDisplayModeRef) int {
	if f.modes[m] <= 0 {
		f.errorf("a display mode that nobody holds is used")
	}
	return int(m-firstMode) % 3
}
func (f *fake) ModePixelWidth(m CGDisplayModeRef) uint {
	return []uint{2880, 1920, 1280}[f.mode(m)]
}
func (f *fake) ModePixelHeight(m CGDisplayModeRef) uint {
	return []uint{1800, 1200, 800}[f.mode(m)]
}
func (f *fake) ModeRefreshRate(m CGDisplayModeRef) float64 {
	return []float64{0, 59.94, 120}[f.mode(m)]
}
func (f *fake) ModePixelEncoding(m CGDisplayModeRef) string {
	if f.fail["encoding"] && f.mode(m) == 1 {
		return "PPPPPPPP"
	}
	return []string{io32BitDirectPixels, strings.ToLower(io16BitDirectPixels), kIO30BitDirectPixels}[f.mode(m)]
}
func (f *fake) DisplayLinkCreate(id uint32) (uintptr, int32) {
	if f.monitor(id) == nil {
		return 0, -6661
	}
	return uintptr(f.object("display link")), 0
}
func (f *fake) DisplayLinkNominalRefreshPeriod(link uintptr) CVTime {
	if f.fail["period"] {
		return CVTime{Flags: kCVTimeIsIndefinite}
	}
	return CVTime{TimeValue: 1001, TimeScale: 60060}
}
func (f *fake) DisplayLinkRelease(link uintptr) { f.live(ID(link), "DisplayLinkRelease").refs-- }

// application is the event loop and the program behind it.
type application struct {
	f      *fake
	events []string
	redraw int
}

func (a *application) QueueEvent(w EventWrapper) {
	text := "ScaleFactorChanged"
	if e, ok := w.(StaticEvent); ok {
		event := e.Event.(tao.EventWindow).Event
		text = strings.TrimPrefix(reflect.TypeOf(event).Name(), "WindowEvent")
		if v := fmt.Sprintf("%+v", event); v != "{}" {
			text += v
		}
	}
	a.events = append(a.events, text)
	done := a.f.on("event " + text)
	w.Close()
	done()
}
func (a *application) QueueRedraw(tao.WindowId) { a.f.on("QueueRedraw")() }
func (a *application) HandleRedraw(id tao.WindowId) {
	if windows[ID(id.Inner().(Id))].closed {
		a.f.errorf("a closed window is drawn")
	}
	a.redraw++
	a.f.on("HandleRedraw")()
}

func (f *fake) events() []string { return appState.(*application).events }
