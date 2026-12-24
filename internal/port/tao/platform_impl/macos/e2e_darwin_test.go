//go:build darwin && !ios

package macos

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
)

// The tests in this file show windows, so they run on CI only, in a child process whose
// main thread runs the loop of AppKit.

const (
	childVariable = "GOURI_TAO_MACOS_CHILD"
	reference     = "../../../../../port/reference/macos-window"
)

func init() {
	if os.Getenv(childVariable) != "" {
		runtime.LockOSThread() // the main goroutine is on the main thread here, and stays
	}
}

func TestMain(m *testing.M) {
	children := map[string]func() error{"window": windowChild, "scenarios": scenariosChild}
	if child, ok := children[os.Getenv(childVariable)]; ok {
		runApplication(child)
	}
	if os.Getenv("M5_REAL_CARBON") == "1" {
		mainThreadRan = true
		mainThreadRealLog, mainThreadRealErr = runRealCarbonCurrentLayout()
	}
	os.Exit(m.Run())
}

func runChild(t *testing.T, name string) (stdout, stderr string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), childVariable+"="+name)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		t.Errorf("child %s: %v\n%s\n%s", name, err, out.String(), errs.String())
	}
	return out.String(), errs.String()
}

// runApplication runs fn beside the loop of AppKit and exits.
func runApplication(fn func() error) {
	appState = &eventLog{}
	send(app(), "setActivationPolicy:", 0) // regular
	go func() {
		var err error
		onMainThread(func() { sys.AppActivateIgnoringOtherApps(true) })
		time.Sleep(1500 * time.Millisecond)
		if err = fn(); err == nil {
			err = waitForDeallocation()
			onMainThread(func() {
				err = errors.Join(err, appState.(*eventLog).err)
			})
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	send(app(), "run")
}

// objectLabels records which test step created each native object. Main thread only.
var objectLabels = map[ID]string{}

// lastNativeWindow is the NSWindow that newLabeledNativeWindow made last. Main thread only.
var lastNativeWindow ID

var loadCFGetRetainCount = sync.OnceValue(func() func(ID) int64 {
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
	if err != nil {
		panic(err)
	}
	var fn func(ID) int64
	purego.RegisterLibFunc(&fn, lib, "CFGetRetainCount")
	return fn
})

func cfRetainCount(id ID) int64 {
	if id == 0 {
		return 0
	}
	return loadCFGetRetainCount()(id)
}

func isInAppWindows(windowID ID) (found bool) {
	if windowID == 0 {
		return false
	}
	sys.AutoreleasePool(func() {
		arr := ID(send(app(), "windows"))
		if arr == 0 {
			return
		}
		count := get[uint](arr, "count")
		for i := uint(0); i < count; i++ {
			if ID(send(arr, "objectAtIndex:", i)) == windowID {
				found = true
				return
			}
		}
	})
	return found
}

type trackedObject struct {
	kind          string
	id            ID
	label         string
	windowID      ID
	windowState   *WindowState
	viewState     *ViewState
	delegateState *WindowDelegate
	gone          bool
	lastRC        int64
	lastInApp     bool
	lastViewWin   ID
}

func (o *trackedObject) alive() bool {
	switch o.kind {
	case "window":
		return windows[o.id] == o.windowState
	case "view":
		return views[o.id] == o.viewState
	case "delegate":
		return delegates[o.id] == o.delegateState
	default:
		return false
	}
}

func (o *trackedObject) viewWindow() (win ID) {
	if o.kind != "view" {
		return 0
	}
	sys.AutoreleasePool(func() {
		win = ID(send(o.id, "window"))
	})
	return win
}

func (o *trackedObject) labelOrUnknown() string {
	if o.label == "" {
		return "unknown"
	}
	return o.label
}

func snapshotLiveObjects() []*trackedObject {
	var tracked []*trackedObject
	for id, w := range windows {
		tracked = append(tracked, &trackedObject{
			kind:        "window",
			id:          id,
			label:       objectLabels[id],
			windowID:    id,
			windowState: w,
		})
	}
	for id, v := range views {
		var winID ID
		if v.nsWindow.state != nil {
			winID = v.nsWindow.state.self
		}
		tracked = append(tracked, &trackedObject{
			kind:      "view",
			id:        id,
			label:     objectLabels[id],
			windowID:  winID,
			viewState: v,
		})
	}
	for id, d := range delegates {
		tracked = append(tracked, &trackedObject{
			kind:          "delegate",
			id:            id,
			label:         objectLabels[id],
			windowID:      d.nsWindow,
			delegateState: d,
		})
	}
	slices.SortFunc(tracked, func(a, b *trackedObject) int {
		if a.label != b.label {
			return strings.Compare(a.label, b.label)
		}
		if a.kind != b.kind {
			return strings.Compare(a.kind, b.kind)
		}
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})
	return tracked
}

func macOSVersion() (version string, major int) {
	sys.AutoreleasePool(func() {
		info := ID(send(class("NSProcessInfo"), "processInfo"))
		if info == 0 {
			return
		}
		version = objc.GoString(send(info, "operatingSystemVersionString"))
	})
	trimmed := strings.TrimPrefix(version, "Version ")
	head, _, _ := strings.Cut(trimmed, ".")
	major, _ = strconv.Atoi(head)
	return version, major
}

// matchesTaoMacOS26Limit reports whether live matches what unmodified tao 0.37.3
// keeps on macOS 26 (verified on macOS 26.7.3, build 25G342, arm64): the last
// closed window and its content view, still present in NSApp.windows, with zero
// delegates remaining.
func matchesTaoMacOS26Limit(major int, live []*trackedObject) bool {
	if major != 26 || len(live) != 2 {
		return false
	}
	var win, view *trackedObject
	for _, o := range live {
		switch o.kind {
		case "window":
			win = o
		case "view":
			view = o
		default:
			return false
		}
	}
	return win != nil && view != nil &&
		win.id == lastNativeWindow &&
		win.lastInApp &&
		view.lastViewWin == win.id &&
		view.windowID == win.id
}

// The limit is no excuse for another window, another version or another number of objects.
func TestMatchesTaoMacOS26Limit(t *testing.T) {
	defer func(old ID) { lastNativeWindow = old }(lastNativeWindow)
	lastNativeWindow = 7
	pair := func(id ID) []*trackedObject {
		return []*trackedObject{
			{kind: "view", id: 100, windowID: id, lastViewWin: id, lastInApp: true},
			{kind: "window", id: id, windowID: id, lastInApp: true},
		}
	}
	outOfApp, elsewhere := pair(7), pair(7)
	outOfApp[1].lastInApp = false
	elsewhere[0].lastViewWin = 8
	for _, tc := range []struct {
		name  string
		major int
		live  []*trackedObject
		want  bool
	}{
		{"the last window and its view", 26, pair(7), true},
		{"a window before the last one", 26, pair(6), false},
		{"macOS 15", 15, pair(7), false},
		{"the window alone", 26, pair(7)[1:], false},
		{"two windows with their views", 26, append(pair(6), pair(7)...), false},
		{"a delegate", 26, []*trackedObject{pair(7)[1], {kind: "delegate", id: 9, windowID: 7}}, false},
		{"a window that the application has let go", 26, outOfApp, false},
		{"a view in another window", 26, elsewhere, false},
	} {
		if got := matchesTaoMacOS26Limit(tc.major, tc.live); got != tc.want {
			t.Errorf("%s: %t", tc.name, got)
		}
	}
}

func printTrackedObject(prefix string, o *trackedObject) {
	if o.kind == "view" {
		fmt.Printf("%skind=%s id=%#x (%d) label=%s retainCount=%d window=%#x inNSAppWindows=%v viewWindow=%#x\n",
			prefix, o.kind, uintptr(o.id), uintptr(o.id), o.labelOrUnknown(), o.lastRC, uintptr(o.windowID), o.lastInApp, uintptr(o.lastViewWin))
	} else {
		fmt.Printf("%skind=%s id=%#x (%d) label=%s retainCount=%d window=%#x inNSAppWindows=%v\n",
			prefix, o.kind, uintptr(o.id), uintptr(o.id), o.labelOrUnknown(), o.lastRC, uintptr(o.windowID), o.lastInApp)
	}
}

// waitForDeallocation checks whether all tracked native objects are deallocated.
// When any remain, it prints their kind, pointer, retain count, and NSApp.windows
// membership, waits in steps while the AppKit run loop turns, and logs when each
// object disappears. On macOS 26 it accepts the exact 2 objects (last window and
// its content view in NSApp.windows, 0 delegates) that unmodified tao 0.37.3 also
// keeps past 30s; anything else fails.
func waitForDeallocation() error {
	var tracked []*trackedObject
	var osVersion string
	var osMajor int
	onMainThread(func() {
		osVersion, osMajor = macOSVersion()
		tracked = snapshotLiveObjects()
		if len(tracked) == 0 {
			return
		}
		for _, o := range tracked {
			o.lastRC = cfRetainCount(o.id)
			o.lastInApp = isInAppWindows(o.windowID)
			o.lastViewWin = o.viewWindow()
		}
		if matchesTaoMacOS26Limit(osMajor, tracked) {
			fmt.Printf("macOS %s: 2 objects kept by AppKit (matches tao 0.37.3 limit on macOS 26):\n", osVersion)
			for _, o := range tracked {
				printTrackedObject("  ", o)
			}
			tracked = nil
			return
		}
		fmt.Printf("still live at 0ms (%d objects, macOS %s):\n", len(tracked), osVersion)
		for _, o := range tracked {
			printTrackedObject("  ", o)
		}
	})
	if len(tracked) == 0 {
		return nil
	}

	stepTargets := []time.Duration{
		50 * time.Millisecond,
		100 * time.Millisecond,
		200 * time.Millisecond,
		500 * time.Millisecond,
		1 * time.Second,
		2 * time.Second,
		3 * time.Second,
		5 * time.Second,
		10 * time.Second,
		15 * time.Second,
		20 * time.Second,
		30 * time.Second,
	}
	start := time.Now()
	remaining := len(tracked)
	for _, target := range stepTargets {
		if remaining == 0 {
			break
		}
		if wait := target - time.Since(start); wait > 0 {
			time.Sleep(wait)
		}
		elapsed := time.Since(start).Milliseconds()
		var liveNow []*trackedObject
		matchedLimit := false
		onMainThread(func() {
			for _, o := range tracked {
				if o.gone {
					continue
				}
				if !o.alive() {
					o.gone = true
					remaining--
					fmt.Printf("gone after %dms: kind=%s id=%#x (%d) label=%s\n",
						elapsed, o.kind, uintptr(o.id), uintptr(o.id), o.labelOrUnknown())
					continue
				}
				rc := cfRetainCount(o.id)
				inApp := isInAppWindows(o.windowID)
				viewWin := o.viewWindow()
				if rc != o.lastRC || inApp != o.lastInApp || viewWin != o.lastViewWin {
					if o.kind == "view" {
						fmt.Printf("update at %dms: kind=%s id=%#x (%d) label=%s retainCount=%d (was %d) inNSAppWindows=%v (was %v) viewWindow=%#x (was %#x)\n",
							elapsed, o.kind, uintptr(o.id), uintptr(o.id), o.labelOrUnknown(), rc, o.lastRC, inApp, o.lastInApp, uintptr(viewWin), uintptr(o.lastViewWin))
					} else {
						fmt.Printf("update at %dms: kind=%s id=%#x (%d) label=%s retainCount=%d (was %d) inNSAppWindows=%v (was %v)\n",
							elapsed, o.kind, uintptr(o.id), uintptr(o.id), o.labelOrUnknown(), rc, o.lastRC, inApp, o.lastInApp)
					}
					o.lastRC = rc
					o.lastInApp = inApp
					o.lastViewWin = viewWin
				}
				liveNow = append(liveNow, o)
			}
			matchedLimit = matchesTaoMacOS26Limit(osMajor, liveNow)
		})
		if matchedLimit {
			fmt.Printf("macOS %s: remaining 2 objects match tao 0.37.3 limit on macOS 26 after %dms\n", osVersion, elapsed)
			return nil
		}
	}
	if remaining == 0 {
		fmt.Printf("all %d delayed objects deallocated within %dms\n", len(tracked), time.Since(start).Milliseconds())
		return nil
	}
	elapsed := time.Since(start).Milliseconds()
	fmt.Printf("still live after %dms (%d objects, macOS %s):\n", elapsed, remaining, osVersion)
	onMainThread(func() {
		for _, o := range tracked {
			if o.gone {
				continue
			}
			o.lastRC = cfRetainCount(o.id)
			o.lastInApp = isInAppWindows(o.windowID)
			o.lastViewWin = o.viewWindow()
			printTrackedObject("  ", o)
		}
	})
	return fmt.Errorf("%d objects are not deallocated", remaining)
}

func onMainThread(fn func()) {
	if err := sys.RunOnMain(fn); err != nil {
		panic(err)
	}
}

// eventLog checks that no event comes after Destroyed. An address can be used again, so the
// list begins anew with each window.
type eventLog struct {
	events []string
	err    error
}

func (l *eventLog) QueueEvent(w EventWrapper) {
	defer w.Close()
	e, ok := w.(StaticEvent)
	if !ok {
		l.events = append(l.events, "ScaleFactorChanged")
		return
	}
	window := e.Event.(tao.EventWindow)
	name := fmt.Sprintf("%T", window.Event)
	if n := len(l.events); n > 0 && strings.HasSuffix(l.events[n-1], "Destroyed") {
		l.err = errors.Join(l.err, fmt.Errorf("%s after Destroyed", name))
	}
	l.events = append(l.events, name)
}
func (l *eventLog) QueueRedraw(tao.WindowId)  {}
func (l *eventLog) HandleRedraw(tao.WindowId) {}

// TestE2ENativeWindow takes a real window through its life, closes others at bad moments,
// and checks that all objects are deallocated.
func TestE2ENativeWindow(t *testing.T) {
	guitest.Require(t)
	out, errs := runChild(t, "window")
	t.Logf("%s%s", out, errs)
}

func newNativeWindow(change ...func(*tao.WindowAttributes, *PlatformSpecificWindowBuilderAttributes)) (*Window, error) {
	return newLabeledNativeWindow("", change...)
}

func newLabeledNativeWindow(label string, change ...func(*tao.WindowAttributes, *PlatformSpecificWindowBuilderAttributes)) (w *Window, err error) {
	a, p := tao.DefaultWindowAttributes(), DefaultPlatformSpecificWindowBuilderAttributes()
	a.InnerSize = dpi.LogicalSize{Width: 480, Height: 360}
	for _, fn := range change {
		fn(&a, &p)
	}
	onMainThread(func() {
		appState.(*eventLog).events = nil
		w, err = NewWindow(a, p)
		if err == nil {
			lastNativeWindow = ID(w.id)
		}
		if err == nil && label != "" {
			if self := w.delegate.get(); self != 0 {
				objectLabels[self] = label
				if d := delegates[self]; d != nil {
					objectLabels[d.nsWindow] = label
					objectLabels[d.nsView] = label
				}
			}
		}
	})
	return w, err
}

func windowChild() error {
	settle := func() { time.Sleep(500 * time.Millisecond) }
	w, err := newLabeledNativeWindow("initial", func(a *tao.WindowAttributes, p *PlatformSpecificWindowBuilderAttributes) {
		a.Title = "native"
		p.TrafficLightInset = dpi.LogicalPosition{X: 20, Y: 30}
	})
	if err != nil {
		return err
	}
	settle()
	check := func(what string, ok bool) {
		if !ok {
			err = errors.Join(err, errors.New(what))
		}
	}
	size := w.InnerSize().ToLogicalF64
	logical, _ := size(w.ScaleFactor())
	check(fmt.Sprintf("size %v", logical), logical == dpi.LogicalSize{Width: 480, Height: 360})
	check("title", w.Title() == "native")
	check("visible", w.IsVisible())
	w.SetOuterPosition(dpi.LogicalPosition{X: 60, Y: 70})
	position, _ := w.OuterPosition()
	at, _ := position.ToLogicalF64(w.ScaleFactor())
	check(fmt.Sprintf("position %v", at), at == dpi.LogicalPosition{X: 60, Y: 70})
	onMainThread(func() {
		button := sys.WindowStandardWindowButton(ID(w.id), NSWindowCloseButton)
		defer sys.Release(button)
		x := sys.ViewFrame(button).Origin.X
		check(fmt.Sprintf("the close button is at %v, not at 20", x), x == 20)
	})
	for icon := tao.CursorIconDefault; icon <= tao.CursorIconRowResize; icon++ {
		w.SetCursorIcon(icon)
	}
	w.SetCursorVisible(false)
	w.SetImePosition(dpi.LogicalPosition{X: 10, Y: 10})
	w.SetTheme(ptr(tao.ThemeDark))
	check("theme", w.Theme() == tao.ThemeDark)
	w.SetTheme(nil)
	settle()
	w.Close()
	w.Close()

	// Closed with a zoom in the queue, and inside a callback that AppKit makes.
	for _, tc := range []struct {
		label string
		op    func(*Window)
	}{
		{"SetMaximized(true)", func(w *Window) { w.SetMaximized(true) }},
		{"SetMinInnerSize", func(w *Window) { w.SetMinInnerSize(dpi.LogicalSize{Width: 600, Height: 500}) }},
		{"SetDecorations(false)", func(w *Window) { w.SetDecorations(false) }},
		{"SetSimpleFullscreen(true)", func(w *Window) { w.SetSimpleFullscreen(true) }},
		{"SetVisible(false)", func(w *Window) { w.SetVisible(false) }},
	} {
		w, e := newLabeledNativeWindow(tc.label)
		if e != nil {
			return e
		}
		settle()
		onMainThread(func() {
			appState = &closeInEvent{eventLog: appState.(*eventLog), window: w}
			tc.op(w)
			appState = appState.(*closeInEvent).eventLog
			w.Close()
			sys.AppSetPresentationOptions(0)
		})
		settle()
	}
	time.Sleep(time.Second)
	return err
}

// closeInEvent closes the window inside the first event.
type closeInEvent struct {
	*eventLog
	window *Window
}

func (c *closeInEvent) QueueEvent(e EventWrapper) {
	c.eventLog.QueueEvent(e)
	c.window.Close()
}

// TestE2EMatchesTauri takes windows of the translation through the scenarios and compares
// every line with what a Tauri app printed on the same kind of machine. It is a step of its
// own on CI, since the state depends on the macOS version and the screen.
func TestE2EMatchesTauri(t *testing.T) {
	guitest.Require(t)
	if os.Getenv("GOURI_TAURI_REFERENCE") != "1" {
		t.Skip("set GOURI_TAURI_REFERENCE=1 on the machine that recorded tauri.txt")
	}
	file := os.Getenv("GOURI_TAURI_RECORDING")
	if file == "" {
		file = filepath.Join(reference, "tauri.txt")
	}
	recorded, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	out, errs := runChild(t, "scenarios")
	if errs != "" {
		t.Logf("%s", errs)
	}
	want := strings.Split(strings.TrimSpace(string(recorded)), "\n")
	got := strings.Split(strings.TrimSpace(out), "\n")
	different, departed := 0, 0
	for i := range max(len(want), len(got)) {
		line := func(lines []string) string {
			if i < len(lines) {
				return lines[i]
			}
			return "(none)"
		}
		if line(want) == line(got) {
			continue
		}
		if departs(line(want), line(got)) {
			departed++
		} else {
			different++
			t.Errorf("line %d\ntauri: %s\ngouri: %s", i+1, line(want), line(got))
		}
	}
	t.Logf("%d lines, %d different, %d as expected of the departure", len(want), different, departed)
	if departed != len(departures) {
		t.Errorf("%d of the %d lines of the departure are different", departed, len(departures))
	}
}

func scenariosChild() error {
	text, err := os.ReadFile(filepath.Join(reference, "scenarios.txt"))
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(text)) {
		if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
			if err := scenario(line); err != nil {
				return fmt.Errorf("%s: %w", line, err)
			}
		}
	}
	return nil
}

func scenario(line string) error {
	const settle, settleFullscreen = 700 * time.Millisecond, 2500 * time.Millisecond
	head, steps, _ := strings.Cut(line, ": ")
	name, optionText, _ := strings.Cut(strings.TrimSuffix(head, "]"), " [")
	has := func(option string) bool { return slices.Contains(strings.Fields(optionText), option) }
	w, err := newNativeWindow(func(a *tao.WindowAttributes, p *PlatformSpecificWindowBuilderAttributes) {
		a.Title = "probe-" + name
		a.Decorations, a.Visible, a.Maximized = !has("undecorated"), !has("hidden"), has("maximized")
		a.Resizable, a.Maximizable = !has("unresizable"), !has("unmaximizable")
		a.Minimizable, a.Closable = !has("unminimizable"), !has("unclosable")
		a.AlwaysOnTop, a.AlwaysOnBottom = has("top"), has("bottom")
		a.ContentProtection, a.VisibleOnAllWorkspaces = has("protected"), has("all-workspaces")
		a.Focused = !has("unfocused")
		if has("fullscreen") {
			a.Fullscreen = &tao.Fullscreen{}
		}
		if has("position") {
			a.Position = dpi.LogicalPosition{X: 50, Y: 80}
		}
		unit := func(v float64) dpi.PixelUnit { return dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: v}} }
		if has("min") {
			a.InnerSizeConstraints.MinWidth, a.InnerSizeConstraints.MinHeight = unit(600), unit(400)
		}
		if has("max") {
			a.InnerSizeConstraints.MaxWidth, a.InnerSizeConstraints.MaxHeight = unit(300), unit(200)
		}
		p.TitleHidden = has("hidden-title")
		p.TitlebarTransparent = has("overlay") || has("transparent-title-bar")
		p.FullsizeContentView = !has("transparent-title-bar") // also for the normal title bar in Tauri
	})
	if err != nil {
		return err
	}
	if strings.Contains(optionText, "fullscreen") {
		time.Sleep(settleFullscreen)
	} else {
		time.Sleep(settle * 2)
	}
	native := ID(w.id)
	onMainThread(func() { sys.Retain(native) })
	first := ""
	fmt.Printf("%s | created | %s\n", name, state(w, native, &first))
	for step := range strings.SplitSeq(steps, " | ") {
		verb, arg, _ := strings.Cut(step, " ")
		if err := take(w, verb, arg); err != nil {
			return err
		}
		if verb == "fullscreen" || strings.Contains(arg, "fullscreen") || strings.HasPrefix(name, "minimize") {
			time.Sleep(settleFullscreen)
		} else {
			time.Sleep(settle)
		}
		fmt.Printf("%s | %s | %s\n", name, step, state(w, native, &first))
	}
	w.Close()
	time.Sleep(settle)
	onMainThread(func() {
		sys.WindowOrderOut(native)
		sys.Release(native)
		sys.AppSetPresentationOptions(0)
		sys.AppSetAppearanceNamed("")
	})
	time.Sleep(settleFullscreen - settle)
	return nil
}

func take(w *Window, verb, arg string) error {
	on := arg == "on"
	size := func() dpi.Size {
		var s dpi.LogicalSize
		_, _ = fmt.Sscanf(arg, "%fx%f", &s.Width, &s.Height)
		return s
	}
	switch verb {
	case "look":
	case "show", "hide":
		w.SetVisible(verb == "show")
	case "focus":
		w.SetFocus()
	case "minimize", "unminimize":
		w.SetMinimized(verb == "minimize")
	case "maximize", "unmaximize":
		w.SetMaximized(verb == "maximize")
	case "fullscreen":
		if on {
			return w.SetFullscreen(&tao.Fullscreen{})
		}
		return w.SetFullscreen(nil)
	case "simple-fullscreen":
		w.SetSimpleFullscreen(on)
	case "resizable":
		w.SetResizable(on)
	case "maximizable":
		w.SetMaximizable(on)
	case "minimizable":
		w.SetMinimizable(on)
	case "closable":
		w.SetClosable(on)
	case "decorations":
		w.SetDecorations(on)
	case "top":
		w.SetAlwaysOnTop(on)
	case "bottom":
		w.SetAlwaysOnBottom(on)
	case "all-workspaces":
		w.SetVisibleOnAllWorkspaces(on)
	case "protected":
		w.SetContentProtection(on)
	case "shadow":
		w.SetHasShadow(on)
	case "focusable":
		w.SetFocusable(on)
	case "theme":
		w.SetTheme(map[string]*tao.Theme{"dark": ptr(tao.ThemeDark), "light": ptr(tao.ThemeLight)}[arg])
	case "title":
		w.SetTitle(arg)
	case "size":
		w.SetInnerSize(size())
	case "min-size":
		w.SetMinInnerSize(size())
	case "max-size":
		w.SetMaxInnerSize(size())
	case "position":
		w.SetOuterPosition(dpi.LogicalPosition{X: 70, Y: 90})
	case "close":
		w.Close()
	case "at-once":
		var err error
		onMainThread(func() {
			for call := range strings.SplitSeq(arg, ",") {
				verb, arg, _ := strings.Cut(call, "-")
				err = errors.Join(err, take(w, verb, arg))
			}
		})
		return err
	default:
		return errors.New("unknown step " + verb)
	}
	return nil
}

// state is the line that the probe prints.
func state(w *Window, native ID, first *string) string {
	var words []string
	add := func(name string, on bool) {
		if on {
			words = append(words, name)
		}
	}
	text := func(r NSRect) string {
		return fmt.Sprintf("%v,%v,%vx%v", r.Origin.X, r.Origin.Y, r.Size.Width, r.Size.Height)
	}
	var place string
	onMainThread(func() {
		add("visible", sys.WindowIsVisible(native))
		add("key", sys.WindowIsKeyWindow(native))
		add("zoomed", sys.WindowIsZoomed(native))
		add("miniaturized", sys.WindowIsMiniaturized(native))
		add("movable", get[bool](native, "isMovable"))
		add("shadow", sys.WindowHasShadow(native))
		add("transparent-title-bar", get[bool](native, "titlebarAppearsTransparent"))
		button := sys.WindowStandardWindowButton(native, NSWindowZoomButton)
		add("zoom-button", button != 0 && sys.ControlIsEnabled(button))
		sys.Release(button)
		words = append(words, fmt.Sprintf("style=%#x level=%d sharing=%d behavior=%#x title=%d options=%#x",
			uint(sys.WindowStyleMask(native)), sys.WindowLevel(native), get[uint](native, "sharingType"),
			sys.WindowCollectionBehavior(native), get[int](native, "titleVisibility"), uint(sys.AppPresentationOptions())))

		frame := text(sys.WindowFrame(native))
		screen := ID(send(ID(send(class("NSScreen"), "screens")), "objectAtIndex:", uint(0)))
		switch {
		case frame == text(sys.ScreenFrame(screen)):
			place = "screen"
		case frame == text(sys.ScreenVisibleFrame(screen)):
			place = "visible-frame"
		case *first == "" || *first == frame:
			*first, place = frame, "first"
		default:
			place = frame
		}
	})
	words = append(words, "rect="+place, "api:")
	if _, err := w.OuterPosition(); errors.Is(err, ErrWindowClosed) {
		return strings.Join(append(words, "closed"), " ")
	}
	fullscreen := w.Fullscreen()
	closeFullscreen(fullscreen)
	add("visible", w.IsVisible())
	add("maximized", w.IsMaximized())
	add("fullscreen", fullscreen != nil)
	add("minimized", w.IsMinimized())
	add("resizable", w.IsResizable())
	add("maximizable", w.IsMaximizable())
	add("minimizable", w.IsMinimizable())
	add("closable", w.IsClosable())
	add("decorated", w.IsDecorated())
	add("focused", w.IsFocused())
	add("top", w.IsAlwaysOnTop())
	add("dark", w.Theme() == tao.ThemeDark)
	add("light", w.Theme() == tao.ThemeLight)
	return strings.Join(words, " ")
}
