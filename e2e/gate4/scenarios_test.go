//go:build gate4

package gate4

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/internal/guitest"
)

// TestDragBetweenLists drags an element from one list to the other with a real
// mouse press-move-release. On macOS this runs the WKWebView drag-destination
// overrides (draggingEntered:/Updated:/performDragOperation:) that crashed in
// v0.4.0. On Windows it runs in a window with dragDropEnabled false: as in Tauri,
// the OS file-drop handler (the default) replaces WebView2's drop target, so
// HTML5 drag and drop inside the page needs it off.
func TestDragBetweenLists(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	label := "main"
	if runtime.GOOS == "windows" {
		label = "html5dnd"
		since := a.Mark()
		a.MustCall("main", "open-window", map[string]any{"label": label, "dragDropEnabled": false})
		a.WaitObsSince(since, label, "ready", nil, 15*time.Second)
		a.Foreground(label)
	}
	from := a.Locate(label, "#item-1")
	to := a.Locate(label, "#list-b")
	// A drop counts as reached too, so a drop is never retried.
	overTarget := func(since int) bool {
		_, ok := a.waitMsg(since, func(m Msg) bool {
			return m.Kind == "obs" && m.Label == label && (m.Event == "dnd.dragover" && strField(m, "list") == "list-b" || m.Event == "dnd.drop")
		}, 0)
		return ok
	}
	a.RequireFocused(label)
	since := a.Drag(label, "drag #item-1 to #list-b", from.X, from.Y, to.X, to.Y, overTarget, func() { a.Foreground(label) })
	a.AssertAlive()
	start := a.WaitObsSince(since, label, "dnd.dragstart", nil, 10*time.Second)
	if !boolField(start, "trusted") {
		t.Fatalf("dragstart was not a trusted (OS-originated) event: %s", start)
	}
	drop := a.WaitObsSince(since, label, "dnd.drop", nil, 10*time.Second)
	if strField(drop, "item") != "item-1" || strField(drop, "list") != "list-b" || !boolField(drop, "trusted") {
		t.Fatalf("unexpected drop: %s", drop)
	}
	a.WaitObsSince(since, label, "dnd.dragend", nil, 10*time.Second)
	a.StayAlive(time.Second)
	var st PageState
	a.Page(label, "state", nil, &st)
	if !slices.Contains(st.ListB, "item-1") || slices.Contains(st.ListA, "item-1") {
		t.Fatalf("DOM after drop: listA=%v listB=%v", st.ListA, st.ListB)
	}
}

// TestFileDropFromOS drags a real file from another process's native drag
// source (NSDraggingSession / GTK drag source / SHDoDragDrop) onto the window
// and expects the runtime's tauri://drag-drop event with the file path.
func TestFileDropFromOS(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	file := filepath.Join(a.WorkDir, "dropped-file.txt")
	if err := os.WriteFile(file, []byte("gate4 dropped file"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := StartDragSource(t, file)
	target := a.Locate("main", "#drop-zone")
	// A drop counts as reached too, so a drop is never retried.
	entered := func(since int) bool {
		_, ok := a.waitMsg(since, func(m Msg) bool {
			return m.Kind == "obs" && (m.Event == "os.drag-over" || m.Event == "os.drag-enter" || m.Event == "os.drag-drop")
		}, 0)
		return ok
	}
	since := a.Drag("main", "file drag from the drag source to #drop-zone", src.X, src.Y, target.X, target.Y, entered, src.settle(a))
	drop, ok := a.ObsSeen(since, "main", "os.drag-drop", 10*time.Second)
	if !ok {
		t.Fatalf("the drag entered the window but no os.drag-drop arrived (drag source events: %v); %s", src.Events(), a.InputState("main"))
	}
	if !strings.Contains(string(drop.Data), "dropped-file.txt") {
		t.Fatalf("drag-drop payload lacks the file path: %s (drag source events: %v)", drop, src.Events())
	}
	a.StayAlive(time.Second)
}

// TestFileDropDragDropDisabled drops a file from another process onto a window
// opened with dragDropEnabled: false. Like Tauri, the runtime must leave the
// drop to the web view: the page's own drop handler sees the file and no
// tauri://drag-* event is emitted.
func TestFileDropDragDropDisabled(t *testing.T) {
	guitest.Require(t)
	a := LaunchWithArgs(t, "-drag-drop-disabled")
	file := filepath.Join(a.WorkDir, "dom-dropped-file.txt")
	if err := os.WriteFile(file, []byte("gate4 dom dropped file"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := StartDragSource(t, file)
	target := a.Locate("main", "#drop-zone")
	// A drop counts as reached too, so a drop is never retried.
	entered := func(since int) bool {
		_, ok := a.waitMsg(since, func(m Msg) bool {
			return m.Kind == "obs" && (m.Event == "dropzone.dragenter" || m.Event == "dropzone.drop")
		}, 0)
		return ok
	}
	since := a.Drag("main", "file drag from the drag source to #drop-zone", src.X, src.Y, target.X, target.Y, entered, src.settle(a))
	drop, ok := a.ObsSeen(since, "main", "dropzone.drop", 10*time.Second)
	if !ok {
		t.Fatalf("the drag entered the page but no drop arrived (drag source events: %v); %s", src.Events(), a.InputState("main"))
	}
	if !boolField(drop, "trusted") {
		t.Fatalf("page drop is untrusted: %s (drag source events: %v)", drop, src.Events())
	}
	if runtime.GOOS == "linux" {
		// WebKitGTK never exposes dropped files to the page:
		// DataTransfer::allowsFileAccess() is false on every non-Cocoa port
		// (https://bugs.webkit.org/show_bug.cgi?id=271957, 320301), so
		// dataTransfer.files is empty with or without a runtime handler (wry
		// behaves the same). What the runtime controls is that the page, not
		// the runtime, receives the drag: a trusted drop carrying the
		// dragged text/uri-list.
		if !strings.Contains(string(drop.Data), `"text/uri-list"`) {
			t.Fatalf("page drop does not carry the dragged uri-list: %s (drag source events: %v)", drop, src.Events())
		}
	} else if !strings.Contains(string(drop.Data), "dom-dropped-file.txt") {
		t.Fatalf("page drop lacks the file: %s (drag source events: %v)", drop, src.Events())
	}
	for _, ev := range []string{"os.drag-enter", "os.drag-over", "os.drag-drop", "os.drag-leave"} {
		if m, ok := a.ObsSeen(since, "main", ev, time.Second); ok {
			t.Fatalf("runtime emitted %s although dragDropEnabled is false: %s", ev, m)
		}
	}
	a.StayAlive(time.Second)
}

// TestMouseClicks covers single, double and right (context-menu) clicks.
func TestMouseClicks(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	since := a.Mark()
	a.Click("main", "#click-target", osinput.Left, 1)
	click := a.WaitObsSince(since, "main", "mouse.click", nil, 5*time.Second)
	if !boolField(click, "trusted") || numField(click, "detail") != 1 {
		t.Fatalf("click: %s", click)
	}
	time.Sleep(700 * time.Millisecond) // leave the double-click interval

	since = a.Mark()
	a.Click("main", "#click-target", osinput.Left, 2)
	dbl := a.WaitObsSince(since, "main", "mouse.dblclick", nil, 5*time.Second)
	if !boolField(dbl, "trusted") || numField(dbl, "detail") != 2 {
		t.Fatalf("dblclick: %s", dbl)
	}
	time.Sleep(700 * time.Millisecond)

	since = a.Mark()
	a.Click("main", "#click-target", osinput.Right, 1)
	ctx := a.WaitObsSince(since, "main", "mouse.contextmenu", nil, 5*time.Second)
	if !boolField(ctx, "trusted") || numField(ctx, "button") != 2 {
		t.Fatalf("contextmenu: %s", ctx)
	}
	a.StayAlive(500 * time.Millisecond)
}

// TestKeyboardTypingAndShortcuts types with Shift, then exercises the platform
// select-all / copy / paste / undo shortcuts through the native key path.
func TestKeyboardTypingAndShortcuts(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	mod := osinput.Primary()
	a.Click("main", "#text", osinput.Left, 1)
	a.RequireFocused("main")

	since := a.Mark()
	const typed = "Hello World!"
	if err := a.In.Type(typed); err != nil {
		t.Fatal(err)
	}
	a.WaitObsSince(since, "main", "text.input", func(m Msg) bool { return strField(m, "value") == typed }, 10*time.Second)
	shiftH := a.WaitObsSince(since, "main", "key.down", func(m Msg) bool { return strField(m, "key") == "H" }, 5*time.Second)
	if !strings.Contains(string(shiftH.Data), `"shift":true`) || !boolField(shiftH, "trusted") {
		t.Fatalf("Shift+h keydown: %s", shiftH)
	}

	a.RequireFocused("main")
	since = a.Mark()
	if err := a.In.Chord('a', mod); err != nil {
		t.Fatal(err)
	}
	a.WaitObsSince(since, "main", "text.selection", func(m Msg) bool {
		return numField(m, "start") == 0 && numField(m, "end") == float64(len(typed))
	}, 5*time.Second)

	a.RequireFocused("main")
	since = a.Mark()
	if err := a.In.Chord('c', mod); err != nil {
		t.Fatal(err)
	}
	a.WaitObsSince(since, "main", "clip.copy", nil, 5*time.Second)

	a.Click("main", "#paste", osinput.Left, 1)
	a.RequireFocused("main")
	since = a.Mark()
	if err := a.In.Chord('v', mod); err != nil {
		t.Fatal(err)
	}
	paste := a.WaitObsSince(since, "main", "clip.paste", nil, 5*time.Second)
	if strField(paste, "text") != typed {
		t.Fatalf("pasted clipboard text = %q, want %q", strField(paste, "text"), typed)
	}
	a.WaitObsSince(since, "main", "text.input", func(m Msg) bool {
		return strField(m, "target") == "paste" && strField(m, "value") == typed
	}, 5*time.Second)

	a.RequireFocused("main")
	since = a.Mark()
	if err := a.In.Chord('z', mod); err != nil {
		t.Fatal(err)
	}
	a.WaitObsSince(since, "main", "text.input", func(m Msg) bool {
		return strField(m, "target") == "paste" && strField(m, "value") == "" && strings.HasPrefix(strField(m, "inputType"), "historyUndo")
	}, 5*time.Second)
	a.StayAlive(500 * time.Millisecond)
}

// TestShortcutKeyUp presses Cmd/Ctrl+A and requires the trusted keyup of the
// letter. AppKit swallows the keyUp of Command shortcuts unless the
// application forwards it to the key window (tao's TaoApp sendEvent:), so on
// macOS the page never saw it.
func TestShortcutKeyUp(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	mod := osinput.Primary()
	a.Click("main", "#text", osinput.Left, 1)
	a.RequireFocused("main")

	since := a.Mark()
	if err := a.In.Chord('a', mod); err != nil {
		t.Fatal(err)
	}
	up := a.WaitObsSince(since, "main", "key.up", func(m Msg) bool {
		return strings.EqualFold(strField(m, "key"), "a")
	}, 5*time.Second)
	if !boolField(up, "trusted") {
		t.Fatalf("shortcut keyup not trusted: %s", up)
	}
	a.StayAlive(500 * time.Millisecond)
}

// TestUnicodeTextInput commits non-ASCII text through the platform text-input
// path (macOS insertText: via the event's Unicode string, Windows
// KEYEVENTF_UNICODE, X11 keysym remap). Real IME composition sessions are not
// driven; see README.
func TestUnicodeTextInput(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	a.Click("main", "#text", osinput.Left, 1)
	a.RequireFocused("main")
	since := a.Mark()
	const text = "é한글ü"
	if err := a.In.Type(text); err != nil {
		t.Fatal(err)
	}
	in := a.WaitObsSince(since, "main", "text.input", func(m Msg) bool { return strField(m, "value") == text }, 10*time.Second)
	if !boolField(in, "trusted") {
		t.Fatalf("unicode input not trusted: %s", in)
	}
	a.StayAlive(500 * time.Millisecond)
}

// TestWheelScroll scrolls an overflow container with the mouse wheel.
func TestWheelScroll(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	p := a.Locate("main", "#scroll-box")
	since := a.Mark()
	for i := 0; i < 5; i++ {
		if err := a.In.Scroll(p.X, p.Y, 3); err != nil {
			t.Fatal(err)
		}
		time.Sleep(60 * time.Millisecond)
	}
	wheel := a.WaitObsSince(since, "main", "scroll.wheel", nil, 5*time.Second)
	if !boolField(wheel, "trusted") || numField(wheel, "deltaY") <= 0 {
		t.Fatalf("wheel: %s", wheel)
	}
	a.WaitObsSince(since, "main", "scroll.settled", func(m Msg) bool { return numField(m, "scrollTop") > 0 }, 5*time.Second)
	a.StayAlive(300 * time.Millisecond)
}

// TestResizeByEdgeDrag shrinks the window by dragging its right edge inward
// (shrinking keeps the gesture on screen on small CI displays).
func TestResizeByEdgeDrag(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	r := a.ContentRect("main")
	before := a.State()
	x := r.X + r.W + edgeOffset()
	y := r.Y + r.H/2
	const shrink = 120.0
	since := a.Mark()
	if err := a.In.Move(x, y); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := a.In.Down(osinput.Left, x, y); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if err := osinput.Path(a.In, osinput.Left, x, y, x-shrink, y, 15, 30*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if err := a.In.Up(osinput.Left, x-shrink, y); err != nil {
		t.Fatal(err)
	}
	a.WaitObsSince(since, "main", "window.resize", func(m Msg) bool {
		return numField(m, "innerWidth") <= before.InnerWidth-60
	}, 5*time.Second)
	if after := a.ContentRect("main"); after.W > r.W-60 {
		t.Fatalf("native content width %v did not shrink from %v", after.W, r.W)
	}
	a.StayAlive(500 * time.Millisecond)
}

// edgeOffset is how far outside the content edge (in input units) the resize
// handle sits.
func edgeOffset() float64 {
	switch runtime.GOOS {
	case "darwin":
		return 2 // AppKit's resize margin straddles the frame edge
	case "windows":
		return 4 // invisible resize border right of the client area
	default:
		return 0 // first pixel of the window manager's frame border
	}
}

// TestMinimizeRestore minimizes via a real button click, restores through the
// runtime, and proves the window still takes input afterwards.
func TestMinimizeRestore(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	a.RequireFocused("main")
	a.ClickFor("main", "#btn-minimize", "btn.minimize")
	Eventually(t, 8*time.Second, "window minimized", func() bool { return a.Geometry("main").Minimized })
	a.AssertAlive()
	a.MustCall("main", "unminimize", nil)
	Eventually(t, 8*time.Second, "window restored", func() bool { return !a.Geometry("main").Minimized })
	a.Foreground("main")
	a.ClickFor("main", "#click-target", "mouse.click")
	a.StayAlive(300 * time.Millisecond)
}

// TestFullscreenToggle enters and leaves fullscreen from real button clicks.
func TestFullscreenToggle(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	before := a.State()
	a.RequireFocused("main")
	since := a.Mark()
	a.ClickFor("main", "#btn-fullscreen", "btn.fullscreen")
	Eventually(t, 10*time.Second, "fullscreen on", func() bool { return a.Geometry("main").Fullscreen })
	a.WaitObsSince(since, "main", "window.resize", func(m Msg) bool {
		return numField(m, "innerWidth") > before.InnerWidth
	}, 10*time.Second)
	time.Sleep(1500 * time.Millisecond) // let the transition animation settle
	a.Foreground("main")
	since = a.Mark()
	a.ClickFor("main", "#btn-fullscreen", "btn.fullscreen")
	Eventually(t, 10*time.Second, "fullscreen off", func() bool { return !a.Geometry("main").Fullscreen })
	a.WaitObsSince(since, "main", "window.resize", func(m Msg) bool {
		return near(numField(m, "innerWidth"), before.InnerWidth, 2)
	}, 10*time.Second)
	a.StayAlive(500 * time.Millisecond)
}

// TestSecondWindowEventsAndClose opens a second window, round-trips events
// across windows, closes it with a real click, and checks main survives.
func TestSecondWindowEventsAndClose(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	since := a.Mark()
	a.Click("main", "#btn-open-second", osinput.Left, 1)
	a.WaitObsSince(since, "second", "ready", nil, 15*time.Second)
	a.WaitObsSince(since, "main", "event.broadcast", nil, 5*time.Second)

	a.Foreground("main")
	since = a.Mark()
	a.Click("main", "#btn-emit-second", osinput.Left, 1)
	a.WaitObsSince(since, "second", "event.ping", nil, 5*time.Second)
	pong := a.WaitObsSince(since, "main", "event.pong", nil, 5*time.Second)
	if !strings.Contains(string(pong.Data), `"from":"second"`) {
		t.Fatalf("pong: %s", pong)
	}

	a.Foreground("second")
	a.Click("second", "#btn-close-self", osinput.Left, 1)
	Eventually(t, 8*time.Second, "second window closed", func() bool {
		var labels []string
		_ = jsonInto(a.MustCall("main", "windows", nil), &labels)
		return len(labels) == 1 && labels[0] == "main"
	})
	a.StayAlive(time.Second)
	a.Foreground("main")
	since = a.Mark()
	a.Click("main", "#click-target", osinput.Left, 1)
	a.WaitObsSince(since, "main", "mouse.click", nil, 5*time.Second)
}

// TestMenuAccelerator fires a custom native menu item through its key equivalent.
func TestMenuAccelerator(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	a.Click("main", "#click-target", osinput.Left, 1)
	a.RequireFocused("main")
	since := a.Mark()
	if err := a.In.Chord('k', osinput.Primary()|osinput.Shift); err != nil {
		t.Fatal(err)
	}
	m := a.WaitNative(since, "menu", nil, 5*time.Second)
	if strField(m, "id") != "gate4-accel" {
		t.Fatalf("menu: %s", m)
	}
	a.WaitObsSince(since, "main", "menu.activated", nil, 5*time.Second)
	a.StayAlive(300 * time.Millisecond)
}

// TestFileInputDialogCancel opens the native file chooser from <input
// type=file> with a real click, then dismisses it with Escape.
func TestFileInputDialogCancel(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	logProbe := func(phase string) {
		data, err := a.Call("main", "probe-state", nil)
		if err != nil {
			t.Logf("PROBE[%s] %s err=%v", time.Now().Format("15:04:05.000"), phase, err)
			return
		}
		t.Logf("PROBE[%s] %s %s", time.Now().Format("15:04:05.000"), phase, string(data))
	}
	since := a.Mark()
	t.Logf("PROBE[%s] clicking #file-input", time.Now().Format("15:04:05.000"))
	p := a.Click("main", "#file-input", osinput.Left, 1)
	t.Logf("PROBE[%s] clicked #file-input at (%.1f,%.1f) css=(%.1f,%.1f %.1fx%.1f)", time.Now().Format("15:04:05.000"), p.X, p.Y, p.CSS.X, p.CSS.Y, p.CSS.W, p.CSS.H)
	if _, ok := a.ObsSeen(since, "main", "file.click", 5*time.Second); !ok {
		logProbe("file.click-timeout")
		if runtime.GOOS == "windows" {
			t.Logf("PROBE[%s] pressing Escape to check if file.click was held back by modal dialog", time.Now().Format("15:04:05.000"))
			if err := a.In.Press(osinput.KeyEscape, 0); err != nil {
				t.Logf("PROBE escape err: %v", err)
			}
			mClick, gotClick := a.ObsSeen(since, "main", "file.click", 2*time.Second)
			mCancel, gotCancel := a.ObsSeen(since, "main", "file.cancel", 1*time.Second)
			t.Logf("PROBE[%s] after-escape file.click=%v (%s) file.cancel=%v (%s)", time.Now().Format("15:04:05.000"), gotClick, mClick, gotCancel, mCancel)
			var fiLog any
			if data, err := a.Call("main", "page", map[string]any{"op": "fiLog"}); err == nil {
				_ = jsonInto(data, &fiLog)
				t.Logf("PROBE[%s] fiLog=%s", time.Now().Format("15:04:05.000"), string(data))
			} else {
				t.Logf("PROBE[%s] fiLog err=%v", time.Now().Format("15:04:05.000"), err)
			}
		}
		t.Fatalf("timed out after 5s waiting for page event \"file.click\" in window \"main\"")
	}
	// The modal chooser takes key focus away from the page.
	Eventually(t, 10*time.Second, "native file chooser to take focus", func() bool {
		if a.Geometry("main").Focused {
			return false
		}
		if runtime.GOOS != "darwin" {
			return true
		}
		var ready bool
		if err := jsonInto(a.MustCall("main", "file-chooser-ready", nil), &ready); err != nil {
			t.Fatal(err)
		}
		return ready
	})
	t.Logf("PROBE[%s] chooser-ready; sleeping 700ms", time.Now().Format("15:04:05.000"))
	// Give the focused panel time to finish its presentation animation.
	// Send exactly one Escape, then require both focus and the cancel event.
	time.Sleep(700 * time.Millisecond)
	logProbe("before-escape")
	if err := a.In.Press(osinput.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	t.Logf("PROBE[%s] sent Escape", time.Now().Format("15:04:05.000"))
	deadline := time.Now().Add(10 * time.Second)
	loggedAfterEsc := false
	for !a.Geometry("main").Focused {
		if !loggedAfterEsc && time.Since(deadline.Add(-10*time.Second)) > 500*time.Millisecond {
			loggedAfterEsc = true
			logProbe("500ms-after-escape")
		}
		if time.Now().After(deadline) {
			logProbe("focus-timeout-before-wait")
			time.Sleep(2 * time.Second)
			logProbe("focus-timeout-plus-2s")
			t.Fatalf("timed out after 10s waiting for focus back after cancelling chooser")
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Logf("PROBE[%s] focus-returned", time.Now().Format("15:04:05.000"))
	if _, ok := a.ObsSeen(since, "main", "file.cancel", 5*time.Second); !ok {
		logProbe("file.cancel-timeout")
		t.Fatalf("timed out after 5s waiting for page event \"file.cancel\" in window \"main\"")
	}
	if _, changed := a.ObsSeen(since, "main", "file.change", 300*time.Millisecond); changed {
		t.Fatal("file input reported a selection after cancel")
	}
	a.StayAlive(500 * time.Millisecond)
}

// TestScriptDialogs exercises alert/confirm/prompt. Windows (WebView2) and
// Linux (WebKitGTK, drawn inside the web view) show modal dialogs that block
// the script until dismissed with real keys. macOS matches Tauri/wry, whose
// WKUIDelegate implements no JavaScript panels: the calls return immediately
// with WebKit's defaults.
func TestScriptDialogs(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	modal := runtime.GOOS != "darwin"

	run := func(btn, name string, answer func() error) Msg {
		t.Helper()
		a.Foreground("main")
		since := a.Mark()
		a.Click("main", btn, osinput.Left, 1)
		a.WaitObsSince(since, "main", "dialog."+name+".open", nil, 5*time.Second)
		closed, returned := a.ObsSeen(since, "main", "dialog."+name+".closed", 1500*time.Millisecond)
		if !modal {
			if !returned {
				t.Fatalf("%s() blocked on macOS, where WKWebView without JS panel delegates returns at once", name)
			}
			return closed
		}
		if returned {
			t.Fatalf("%s() returned without showing a modal dialog: %s", name, closed)
		}
		a.AssertAlive()
		if err := answer(); err != nil {
			t.Fatal(err)
		}
		return a.WaitObsSince(since, "main", "dialog."+name+".closed", nil, 10*time.Second)
	}
	enter := func() error { return a.In.Press(osinput.KeyReturn, 0) }

	alert := run("#btn-alert", "alert", enter)
	confirm := run("#btn-confirm", "confirm", enter)
	prompt := run("#btn-prompt", "prompt", func() error {
		if err := a.In.Type("gate4"); err != nil {
			return err
		}
		time.Sleep(200 * time.Millisecond)
		return enter()
	})
	if modal {
		if got := string(confirm.Data); !strings.Contains(got, `"result":true`) {
			t.Fatalf("confirm accepted with Return should be true: %s", got)
		}
		if got := strField(prompt, "result"); got != "gate4" {
			t.Fatalf("prompt result = %q, want gate4 (%s)", got, prompt)
		}
	} else {
		if strField(alert, "result") != "undefined" || !strings.Contains(string(confirm.Data), `"result":false`) || !strings.Contains(string(prompt.Data), `"result":null`) {
			t.Fatalf("macOS dialog defaults: alert=%s confirm=%s prompt=%s", alert, confirm, prompt)
		}
	}
	a.StayAlive(500 * time.Millisecond)
}

// TestTargetBlankLink clicks a target=_blank link. Like Tauri v2's default
// (OnNewWindow::Deny), the runtime asks the navigation hook, which denies it:
// no new window opens and the page stays put.
func TestTargetBlankLink(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	since := a.Mark()
	a.Click("main", "#link-blank", osinput.Left, 1)
	a.WaitObsSince(since, "main", "link.click", nil, 5*time.Second)
	nav := a.WaitNative(since, "navigation", func(m Msg) bool { return boolField(m, "isNewWindow") }, 5*time.Second)
	if !strings.Contains(strField(nav, "url"), "example.invalid/gate4-target") {
		t.Fatalf("new-window navigation url: %s", nav)
	}
	a.StayAlive(time.Second)
	var labels []string
	_ = jsonInto(a.MustCall("main", "windows", nil), &labels)
	if len(labels) != 1 {
		t.Fatalf("windows after denied target=_blank: %v", labels)
	}
	if st := a.State(); strings.Contains(st.Href, "example.invalid") {
		t.Fatalf("main page navigated away: %s", st.Href)
	}
}

// TestBlobDownload downloads a script-generated blob via <a download>.
func TestBlobDownload(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	since := a.Mark()
	a.Click("main", "#btn-download", osinput.Left, 1)
	a.WaitNative(since, "download", func(m Msg) bool { return strField(m, "kind") == "requested" }, 10*time.Second)
	done := a.WaitNative(since, "download", func(m Msg) bool { return strField(m, "kind") == "finished" }, 15*time.Second)
	if !boolField(done, "success") {
		t.Fatalf("download did not succeed: %s", done)
	}
	path := filepath.Join(a.WorkDir, "downloads", "gate4-blob.bin")
	Eventually(t, 5*time.Second, "downloaded file on disk", func() bool {
		b, err := os.ReadFile(path)
		return err == nil && string(b) == "gate4-download-payload"
	})
	a.StayAlive(500 * time.Millisecond)
}

// TestRangeServedPlayer points a <video> element at a custom-scheme URL served
// from a local root with Range support and seeks within it.
func TestRangeServedPlayer(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	since := a.Mark()
	a.Click("main", "#btn-play", osinput.Left, 1)
	md := a.WaitObsSince(since, "main", "player.loadedmetadata", nil, 20*time.Second)
	if d := numField(md, "duration"); !near(d, 60, 1) {
		t.Fatalf("duration = %v, want ~60s", d)
	}
	a.WaitObsSince(since, "main", "player.seeked", nil, 20*time.Second)
	partial := a.WaitNative(since, "scheme", func(m Msg) bool { return numField(m, "status") == 206 }, 5*time.Second)
	if strField(partial, "range") == "" || strField(partial, "contentRange") == "" {
		t.Fatalf("206 response without Range/Content-Range: %s", partial)
	}
	if _, bad := a.ObsSeen(since, "main", "player.error", 0); bad {
		t.Fatal("player reported an error")
	}
	a.StayAlive(500 * time.Millisecond)
}

// TestDragRegionMovesAndMaximizes presses on a data-tauri-drag-region element
// and drags with the real mouse: the injected drag-region script must start a
// native window drag (plugin:window|start_dragging) so the window follows the
// pointer. A real double-click on the region then toggles maximize through
// plugin:window|internal_toggle_maximize, as in Tauri.
func TestDragRegionMovesAndMaximizes(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	a.Foreground("main")
	before := a.Geometry("main")
	p := a.Locate("main", "#drag-region")
	const dx = 120.0
	if err := a.In.Move(p.X, p.Y); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := a.In.Down(osinput.Left, p.X, p.Y); err != nil {
		t.Fatal(err)
	}
	time.Sleep(250 * time.Millisecond) // the region's mousedown invokes start_dragging over IPC
	if err := osinput.Path(a.In, osinput.Left, p.X, p.Y, p.X+dx, p.Y, 15, 30*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if err := a.In.Up(osinput.Left, p.X+dx, p.Y); err != nil {
		t.Fatal(err)
	}
	// Only the horizontal move is asserted: x grows to the right in every
	// platform's window coordinates, and dx is at least 60 units in points or pixels.
	Eventually(t, 5*time.Second, "window moved right by the drag", func() bool {
		return a.Geometry("main").OuterX-before.OuterX >= 60
	})
	if g := a.Geometry("main"); g.OuterW != before.OuterW || g.OuterH != before.OuterH {
		t.Fatalf("drag resized the window: %dx%d -> %dx%d", before.OuterW, before.OuterH, g.OuterW, g.OuterH)
	}
	a.AssertAlive()

	time.Sleep(700 * time.Millisecond) // leave the double-click interval
	a.Foreground("main")
	a.Click("main", "#drag-region", osinput.Left, 2)
	Eventually(t, 8*time.Second, "double-click on the drag region maximizes", func() bool {
		return a.Geometry("main").Maximized
	})
	a.StayAlive(500 * time.Millisecond)
}

// TestTypingAfterActivationWithoutClick activates the main window through the
// runtime (as the taskbar, Dock or Alt+Tab would) without clicking into the
// page, then types: the keystrokes must reach the focused <input>. Before the
// WebView2 focus forwarding fix, keyboard focus stayed on the parent window.
func TestTypingAfterActivationWithoutClick(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	since := a.Mark()
	a.Click("main", "#btn-open-second", osinput.Left, 1)
	a.WaitObsSince(since, "second", "ready", nil, 15*time.Second)
	a.Foreground("second")

	a.Foreground("main") // runtime focus, no click into the page
	var focused struct{ OK bool }
	a.Page("main", "focus", map[string]string{"selector": "#text"}, &focused)
	if !focused.OK {
		t.Fatal("could not focus #text in the page")
	}
	since = a.Mark()
	const typed = "abc"
	if err := a.In.Type(typed); err != nil {
		t.Fatal(err)
	}
	m := a.WaitObsSince(since, "main", "text.input", func(m Msg) bool { return strField(m, "value") == typed }, 8*time.Second)
	if !boolField(m, "trusted") {
		t.Fatalf("text.input not trusted: %s", m)
	}
	a.StayAlive(300 * time.Millisecond)
}

// TestDragRegionMovesWindow presses on an element whose mousedown calls
// plugin:window|start_dragging (what data-tauri-drag-region does), drags with
// the real pointer and requires the window to follow it.
func TestDragRegionMovesWindow(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	if runtime.GOOS == "darwin" {
		// The 1024x768 macOS runner has a 1024x677 work area. A centered
		// 900x640 window hits the Dock before it has moved 60 points.
		// Give it the same room as the drag-command comparison with Tauri.
		scale := a.Geometry("main").Scale
		px := func(points float64) int { return int(math.Round(scale * points)) }
		a.MustCall("main", "set-size", map[string]int{"w": px(820), "h": px(570)})
		a.MustCall("main", "set-position", map[string]int{"x": px(60), "y": px(40)})
		Eventually(t, 5*time.Second, "room for the full window drag", func() bool {
			g := a.Geometry("main")
			return g.OuterX == px(60) && g.OuterY == px(40) && g.InnerW == px(820) && g.InnerH == px(570)
		})
	}
	p := a.Locate("main", "#drag-handle")
	before := a.ContentRect("main")
	const dx, dy = 80.0, 60.0
	since := a.Mark()
	if err := a.In.Move(p.X, p.Y); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := a.In.Down(osinput.Left, p.X, p.Y); err != nil {
		t.Fatal(err)
	}
	a.WaitObsSince(since, "main", "drag-handle.mousedown", func(m Msg) bool { return boolField(m, "trusted") }, 5*time.Second)
	// start_dragging is an IPC round trip after mousedown; give the native move
	// loop time to begin while the button is still held.
	time.Sleep(400 * time.Millisecond)
	if err := osinput.Path(a.In, osinput.Left, p.X, p.Y, p.X+dx, p.Y+dy, 20, 30*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := a.In.Up(osinput.Left, p.X+dx, p.Y+dy); err != nil {
		t.Fatal(err)
	}
	if m, ok := a.ObsSeen(since, "main", "drag-handle.error", 500*time.Millisecond); ok {
		t.Fatalf("start_dragging failed: %s", m)
	}
	var after Rect
	moved := func() bool {
		after = a.ContentRect("main")
		return math.Abs(after.X-before.X-dx) <= 8 && math.Abs(after.Y-before.Y-dy) <= 8
	}
	deadline := time.Now().Add(5 * time.Second)
	for !moved() {
		if time.Now().After(deadline) {
			t.Fatalf("window content moved by (%.0f, %.0f), want about (%.0f, %.0f); before %+v after %+v",
				after.X-before.X, after.Y-before.Y, dx, dy, before, after)
		}
		time.Sleep(200 * time.Millisecond)
	}
	a.StayAlive(500 * time.Millisecond)
}

// TestCloseButtonRequestsClose closes the second window through the native
// window chrome (the title-bar close button on macOS and Windows, the window
// manager's Alt+F4 on Linux) while its page listens like onCloseRequested:
// tauri://close-requested must reach the page and the window must stay open
// until the page destroys it.
func TestCloseButtonRequestsClose(t *testing.T) {
	guitest.Require(t)
	a := Launch(t)
	since := a.Mark()
	a.Click("main", "#btn-open-second", osinput.Left, 1)
	a.WaitObsSince(since, "second", "ready", nil, 15*time.Second)
	var armed struct {
		Armed bool
		Error string
	}
	a.Page("second", "armClose", nil, &armed)
	if !armed.Armed {
		t.Fatalf("arming the close listener failed: %s", armed.Error)
	}

	since = a.Mark()
	if runtime.GOOS == "linux" {
		a.Foreground("second")
		if err := a.In.Press(osinput.KeyF4, osinput.Alt); err != nil {
			t.Fatal(err)
		}
	} else {
		var btn struct{ X, Y float64 }
		if err := jsonInto(a.MustCall("second", "close-button", nil), &btn); err != nil {
			t.Fatal(err)
		}
		if err := a.In.Move(btn.X, btn.Y); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond) // let the button's hover state settle
		if err := a.In.Click(osinput.Left, btn.X, btn.Y, 1); err != nil {
			t.Fatal(err)
		}
	}
	a.WaitObsSince(since, "second", "close.requested", nil, 8*time.Second)
	a.StayAlive(time.Second)
	var labels []string
	if err := jsonInto(a.MustCall("main", "windows", nil), &labels); err != nil {
		t.Fatal(err)
	}
	if len(labels) != 2 {
		t.Fatalf("windows after a prevented close = %v, want main and second", labels)
	}

	a.Page("second", "destroy", nil, nil)
	Eventually(t, 8*time.Second, "second window destroyed", func() bool {
		var ls []string
		_ = jsonInto(a.MustCall("main", "windows", nil), &ls)
		return len(ls) == 1 && ls[0] == "main"
	})
	a.StayAlive(time.Second)
}

// TestCrossOriginIframeCannotInvoke loads a frame with an opaque (data:) origin
// that calls an app command straight at the native message handler and at the
// ipc: scheme, with the invoke key of the page. Like Tauri, the runtime must not
// run commands for an origin no capability allows.
func TestCrossOriginIframeCannotInvoke(t *testing.T) {
	guitest.Require(t)
	a := LaunchWithoutInput(t)
	// Positive control: the command runs for the app's own frame.
	since := a.Mark()
	a.Page("main", "probeControl", nil, nil)
	a.WaitObsSince(since, "", "iframe.control", nil, 5*time.Second)

	since = a.Mark()
	a.Page("main", "loadIframe", nil, nil)
	loaded := a.WaitObsSince(since, "main", "iframe.loaded", nil, 10*time.Second)
	if !boolField(loaded, "hasHandler") || !boolField(loaded, "posted") {
		t.Fatalf("the frame could not post to the native message handler: %s", loaded)
	}
	if m, ok := a.ObsSeen(since, "", "iframe.reached", 3*time.Second); ok {
		t.Fatalf("an opaque-origin frame ran the app command gate4_obs: %s", m)
	}
	a.StayAlive(300 * time.Millisecond)
}
