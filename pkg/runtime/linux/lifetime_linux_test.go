//go:build linux

package linux

import (
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/ebitengine/purego"
)

// staleHandleProbe wraps the GTK/WebKit entry points that window methods call
// from main-thread closures and counts every call that targets a handle the
// test has already destroyed natively. The wrapped calls for destroyed handles
// are swallowed so a regression shows up as a counted failure instead of a
// use-after-free crash inside WebKitGTK.
type staleHandleProbe struct {
	dead       atomic.Value // map[uintptr]bool, replaced wholesale on the main thread
	staleCalls atomic.Int32
	lastStale  atomic.Value // string
}

func (p *staleHandleProbe) markDead(handles ...uintptr) {
	next := map[uintptr]bool{}
	if cur, ok := p.dead.Load().(map[uintptr]bool); ok {
		for k := range cur {
			next[k] = true
		}
	}
	for _, h := range handles {
		next[h] = true
	}
	p.dead.Store(next)
}

func (p *staleHandleProbe) stale(fn string, h uintptr) bool {
	cur, _ := p.dead.Load().(map[uintptr]bool)
	if h != 0 && cur[h] {
		p.staleCalls.Add(1)
		p.lastStale.Store(fn)
		return true
	}
	return false
}

func (p *staleHandleProbe) instrument(real *nativeLibs) *nativeLibs {
	inst := *real
	if real.webkitWebViewEvaluateJavaScript != nil {
		inst.webkitWebViewEvaluateJavaScript = func(wv uintptr, script string, length int64, worldName, sourceURI, cancellable, cb, userData uintptr) {
			if p.stale("webkit_web_view_evaluate_javascript", wv) {
				return
			}
			real.webkitWebViewEvaluateJavaScript(wv, script, length, worldName, sourceURI, cancellable, cb, userData)
		}
	}
	if real.webkitWebViewRunJavaScript != nil {
		inst.webkitWebViewRunJavaScript = func(wv uintptr, script string, cancellable, cb, userData uintptr) {
			if p.stale("webkit_web_view_run_javascript", wv) {
				return
			}
			real.webkitWebViewRunJavaScript(wv, script, cancellable, cb, userData)
		}
	}
	inst.webkitWebViewLoadURI = func(wv uintptr, uri string) {
		if p.stale("webkit_web_view_load_uri", wv) {
			return
		}
		real.webkitWebViewLoadURI(wv, uri)
	}
	inst.gtkWindowSetTitle = func(win uintptr, title string) {
		if p.stale("gtk_window_set_title", win) {
			return
		}
		real.gtkWindowSetTitle(win, title)
	}
	inst.gtkWindowResize = func(win uintptr, width, height int32) {
		if p.stale("gtk_window_resize", win) {
			return
		}
		real.gtkWindowResize(win, width, height)
	}
	inst.gtkWindowMove = func(win uintptr, x, y int32) {
		if p.stale("gtk_window_move", win) {
			return
		}
		real.gtkWindowMove(win, x, y)
	}
	inst.gtkWindowClose = func(win uintptr) {
		if p.stale("gtk_window_close", win) {
			return
		}
		real.gtkWindowClose(win)
	}
	inst.gtkWidgetDestroy = func(widget uintptr) {
		if p.stale("gtk_widget_destroy", widget) {
			return
		}
		real.gtkWidgetDestroy(widget)
	}
	inst.gSignalHandlerDisconnect = func(instance, handlerID uintptr) {
		if p.stale("g_signal_handler_disconnect", instance) {
			return
		}
		real.gSignalHandlerDisconnect(instance, handlerID)
	}
	return &inst
}

// RunQueuedAfterDestroyChild is a child-process scenario for the external
// TestMain. It queues window operations from a background goroutine while the
// GTK main thread is busy, then destroys the native GtkWindow (exactly what a
// window-manager close does) before those closures run. Every queued closure
// must notice the destroy and leave the freed GtkWindow/WebKitWebView alone.
func RunQueuedAfterDestroyChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	app, err := NewApp(WithSmokeTest(15 * time.Second))
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	mk := func(label string) *Window {
		cw, cErr := app.CreateWindow(core.WindowOptions{Label: label, Title: label, Width: 320, Height: 240, Visible: boolPtr(true)})
		if cErr != nil {
			fmt.Fprintln(os.Stderr, "create window:", cErr)
			return nil
		}
		return cw.(*Window)
	}
	evalWin := mk("eval-target")
	closeWin := mk("close-target")
	keepAlive := mk("keep-alive")
	if evalWin == nil || closeWin == nil || keepAlive == nil {
		return 2
	}

	probe := &staleHandleProbe{}
	for _, w := range []*Window{evalWin, closeWin} {
		w.libs = probe.instrument(w.libs)
	}

	scenarioDone := make(chan struct{})
	DispatchMainAsync(func() {
		defer close(scenarioDone)

		evalGTK, evalWV := evalWin.gtkWin, evalWin.webView
		closeGTK, closeWV := closeWin.gtkWin, closeWin.webView

		// Queue work from another goroutine while this main-thread callback
		// keeps the GTK loop busy, so every call lands in the idle queue.
		queued := make(chan struct{})
		go func() {
			defer close(queued)
			_ = evalWin.Eval("void 0")
			evalWin.SetTitle("after-destroy")
			evalWin.SetSize(400, 300)
			_ = evalWin.LoadURL("about:blank")
			_ = closeWin.Close()
		}()
		<-queued

		// A synchronous call blocks its goroutine until the main thread runs
		// it, so wait until its closure is sitting in the idle queue.
		idleMu.Lock()
		before := len(idleFuncs)
		idleMu.Unlock()
		go func() { _ = evalWin.SetPosition(10, 10) }()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			idleMu.Lock()
			n := len(idleFuncs)
			idleMu.Unlock()
			if n > before {
				break
			}
		}

		// Window-manager style destruction of both native windows.
		real := keepAlive.libs
		real.gtkWidgetDestroy(evalGTK)
		real.gtkWidgetDestroy(closeGTK)
		probe.markDead(evalGTK, evalWV, closeGTK, closeWV)

		// Runs after every closure queued above (g_idle_add is FIFO).
		DispatchMainAsync(func() { app.Quit() })
	})

	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return 2
	}
	select {
	case <-scenarioDone:
	default:
		fmt.Fprintln(os.Stderr, "scenario did not run")
		return 2
	}
	if n := probe.staleCalls.Load(); n > 0 {
		last, _ := probe.lastStale.Load().(string)
		fmt.Printf("STALE_NATIVE_CALLS=%d last=%s\n", n, last)
		return 1
	}
	fmt.Println("STALE_NATIVE_CALLS=0")
	return 0
}

func boolPtr(v bool) *bool { return &v }

// RunDropTargetsChild is a child-process scenario for the external TestMain.
// It checks that a created window still uses WebKitWebView's own drop target
// list (HTML, text and URI targets), which in-page HTML5 drag-and-drop needs,
// and that the file drag signals are wired.
func RunDropTargetsChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	app, err := NewApp(WithSmokeTest(15 * time.Second))
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	cw, err := app.CreateWindow(core.WindowOptions{Label: "drop", Width: 320, Height: 240})
	if err != nil {
		fmt.Fprintln(os.Stderr, "create window:", err)
		return 2
	}
	w := cw.(*Window)
	r := w.libs.resolved

	var (
		getTargetList func(widget uintptr) uintptr
		targetFind    func(list uintptr, atom uintptr, info *uint32) int32
		atomIntern    func(name string, onlyIfExists int32) uintptr
	)
	purego.RegisterLibFunc(&getTargetList, r.GTK, "gtk_drag_dest_get_target_list")
	purego.RegisterLibFunc(&targetFind, r.GTK, "gtk_target_list_find")
	purego.RegisterLibFunc(&atomIntern, r.GDK, "gdk_atom_intern")

	failures := 0
	list := getTargetList(w.webView)
	for _, target := range []string{"text/html", "text/plain", "text/uri-list"} {
		var info uint32
		if list == 0 || targetFind(list, atomIntern(target, 0), &info) == 0 {
			fmt.Printf("MISSING_DROP_TARGET=%s\n", target)
			failures++
		}
	}
	for _, sig := range []string{"drag-data-received", "drag-motion", "drag-leave", "drag-drop"} {
		if !hasSignalHandler(w, sig) {
			fmt.Printf("MISSING_DRAG_SIGNAL=%s\n", sig)
			failures++
		}
	}
	_ = w.Close()
	if failures > 0 {
		return 1
	}
	fmt.Println("DROP_TARGETS_OK")
	return 0
}

// hasSignalHandler reports whether a handler with this package's trampoline is
// connected to signal on the window's web view.
func hasSignalHandler(w *Window, signal string) bool {
	r := w.libs.resolved
	var (
		signalLookup func(name string, itype uintptr) uint32
		typeFromInst func(instance uintptr) uintptr
		handlerFind  func(instance uintptr, mask int32, signalID uint32, detail uint32, closure, fn, data uintptr) uintptr
	)
	purego.RegisterLibFunc(&signalLookup, r.GObject, "g_signal_lookup")
	purego.RegisterLibFunc(&handlerFind, r.GObject, "g_signal_handler_find")
	// G_TYPE_FROM_INSTANCE: the GTypeInstance's first field is its GTypeClass*,
	// whose first field is the GType.
	typeFromInst = func(instance uintptr) uintptr {
		class := *(*uintptr)(ptrFromUintptr(instance))
		return *(*uintptr)(ptrFromUintptr(class))
	}
	sigID := signalLookup(signal, typeFromInst(w.webView))
	if sigID == 0 {
		return false
	}
	const gSignalMatchID, gSignalMatchData = 1 << 0, 1 << 4
	return handlerFind(w.webView, gSignalMatchID|gSignalMatchData, sigID, 0, 0, 0, w.regID) != 0
}

// RunGeometryChild is a child-process scenario for the external TestMain. Run
// it with GDK_SCALE=2: every getter and setter must use physical pixels with a
// top-left origin, and get -> set round trips must not move or grow the
// window (the window has a menu bar, which used to make InnerSize report the
// web view allocation instead of the size SetSize applies).
func RunGeometryChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	app, err := NewApp(
		WithSmokeTest(30*time.Second),
		WithMenu([]core.MenuItem{{Label: "File", Submenu: []core.MenuItem{{ID: "noop", Label: "Noop"}}}}),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	cw, err := app.CreateWindow(core.WindowOptions{Label: "geo", Width: 400, Height: 300, Resizable: true})
	if err != nil {
		fmt.Fprintln(os.Stderr, "create window:", err)
		return 2
	}
	w := cw.(*Window)

	failures := 0
	fail := func(format string, args ...any) {
		failures++
		fmt.Printf("GEOMETRY_FAIL: "+format+"\n", args...)
	}
	waitFor := func(desc string, cond func() bool) bool {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if cond() {
				return true
			}
		}
		fail("timed out waiting for %s", desc)
		return false
	}
	sizeIs := func(wantW, wantH int) func() bool {
		return func() bool { gw, gh := w.InnerSize(); return gw == wantW && gh == wantH }
	}

	go func() {
		defer app.Quit()
		if sf := w.ScaleFactor(); sf != 2 {
			fail("ScaleFactor = %v, want 2 (run with GDK_SCALE=2)", sf)
			return
		}
		if !waitFor("initial inner size 800x600 (400x300 logical at scale 2)", sizeIs(800, 600)) {
			gw, gh := w.InnerSize()
			fmt.Printf("GEOMETRY_INFO: initial InnerSize=%dx%d\n", gw, gh)
			return
		}
		w.SetSize(1000, 700)
		if !waitFor("SetSize(1000,700) physical", sizeIs(1000, 700)) {
			gw, gh := w.InnerSize()
			fmt.Printf("GEOMETRY_INFO: after SetSize InnerSize=%dx%d\n", gw, gh)
		}
		gw, gh := w.InnerSize()
		w.SetSize(gw, gh)
		time.Sleep(300 * time.Millisecond)
		if nw, nh := w.InnerSize(); nw != gw || nh != gh {
			fail("InnerSize -> SetSize round trip moved %dx%d to %dx%d", gw, gh, nw, nh)
		}
		if ow, oh := w.OuterSize(); ow < gw || oh < gh {
			fail("OuterSize %dx%d smaller than InnerSize %dx%d", ow, oh, gw, gh)
		}

		if err := w.SetPosition(200, 100); err != nil {
			fail("SetPosition: %v", err)
		}
		waitFor("OuterPosition (200,100) physical", func() bool { x, y := w.OuterPosition(); return x == 200 && y == 100 })
		ox, oy := w.OuterPosition()
		_ = w.SetPosition(ox, oy)
		time.Sleep(300 * time.Millisecond)
		if nx, ny := w.OuterPosition(); nx != ox || ny != oy {
			fail("OuterPosition -> SetPosition round trip moved (%d,%d) to (%d,%d)", ox, oy, nx, ny)
		}
		if ix, iy := w.InnerPosition(); ix < ox || iy < oy {
			fail("InnerPosition (%d,%d) is outside the frame origin (%d,%d)", ix, iy, ox, oy)
		}

		if err := w.SetMinSize(1200, 900); err != nil {
			fail("SetMinSize: %v", err)
		}
		waitFor("min size 1200x900 physical to grow the window", func() bool { mw, mh := w.InnerSize(); return mw >= 1200 && mh >= 900 })
	}()

	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return 2
	}
	if failures > 0 {
		return 1
	}
	fmt.Println("GEOMETRY_OK")
	return 0
}
