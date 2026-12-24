//go:build linux

package linux

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/internal/desktopcontract"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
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
// and that the file drag signals are wired only when DragDropEnabled is on
// (the default): with it off, WebKit keeps its drop target but the runtime
// does not observe drags, so no tauri://drag-* event can be emitted.
func RunDropTargetsChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	app, err := NewApp(WithSmokeTest(15 * time.Second))
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	r := app.libs.resolved
	var (
		getTargetList func(widget uintptr) uintptr
		targetFind    func(list uintptr, atom uintptr, info *uint32) int32
		atomIntern    func(name string, onlyIfExists int32) uintptr
	)
	purego.RegisterLibFunc(&getTargetList, r.GTK, "gtk_drag_dest_get_target_list")
	purego.RegisterLibFunc(&targetFind, r.GTK, "gtk_target_list_find")
	purego.RegisterLibFunc(&atomIntern, r.GDK, "gdk_atom_intern")

	failures := 0
	for _, c := range []struct {
		label   string
		enabled *bool
	}{{"drop", nil}, {"drop_on", boolPtr(true)}, {"drop_off", boolPtr(false)}} {
		cw, err := app.CreateWindow(core.WindowOptions{Label: c.label, Width: 320, Height: 240, DragDropEnabled: c.enabled})
		if err != nil {
			fmt.Fprintln(os.Stderr, "create window:", err)
			return 2
		}
		w := cw.(*Window)
		list := getTargetList(w.webView)
		for _, target := range []string{"text/html", "text/plain", "text/uri-list"} {
			var info uint32
			if list == 0 || targetFind(list, atomIntern(target, 0), &info) == 0 {
				fmt.Printf("MISSING_DROP_TARGET=%s:%s\n", c.label, target)
				failures++
			}
		}
		wantSignals := c.enabled == nil || *c.enabled
		for _, sig := range []string{"drag-data-received", "drag-motion", "drag-leave", "drag-drop"} {
			if got := hasSignalHandler(w, sig); got != wantSignals {
				fmt.Printf("DRAG_SIGNAL=%s:%s connected=%v want=%v\n", c.label, sig, got, wantSignals)
				failures++
			}
		}
		_ = w.Close()
	}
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
	if err := desktopcontract.CheckWindowDefaults(app); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := desktopcontract.CheckLabelReuse(app, false); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := desktopcontract.CheckConfiguredDisableIPC(app, func(w core.Window) bool { return w.(*Window).disableIPC }, false); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := desktopcontract.CheckWindowControls(app, "linux"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	// Capture the tauri://move and tauri://resize events the window emits.
	var emitted atomic.Value
	emitted.Store("")
	real := w.libs
	inst := *real
	inst.webkitWebViewEvaluateJavaScript = nil
	inst.webkitWebViewRunJavaScript = func(wv uintptr, script string, cancellable, cb, userData uintptr) {
		if strings.Contains(script, "gouri://x") || strings.Contains(script, "tauri://move") || strings.Contains(script, "tauri://resize") {
			emitted.Store(emitted.Load().(string) + script + "\n")
		}
		if real.webkitWebViewEvaluateJavaScript != nil {
			real.webkitWebViewEvaluateJavaScript(wv, script, -1, 0, 0, cancellable, cb, userData)
		} else {
			real.webkitWebViewRunJavaScript(wv, script, cancellable, cb, userData)
		}
	}
	w.libs = &inst
	sawEvent := func(name, detail string) func() bool {
		return func() bool {
			return strings.Contains(emitted.Load().(string), `"gouri://`+name+`", { detail: `+detail+` }`)
		}
	}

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

	loopRuns := make(chan struct{})
	DispatchMainAsync(func() { close(loopRuns) })
	go func() {
		defer app.Quit()
		<-loopRuns // until then a call from here would not go to the main thread
		// Events go to the application's own pages only, so the window needs one.
		if err := w.LoadHTML("<!doctype html><p>geometry</p>", ""); err != nil {
			fail("LoadHTML: %v", err)
			return
		}
		if !waitFor("the page that receives the events", func() bool { return app.ipcGuard().MayReceiveEvents(w.shown.Load()) }) {
			return
		}
		if err := app.Emit("x", "value"); err != nil {
			fail("Emit: %v", err)
			return
		}
		if !waitFor("app event", sawEvent("x", `"value"`)) {
			return
		}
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
		waitFor("tauri://resize with physical 1000x700", sawEvent("tauri://resize", `{"height":700,"width":1000}`))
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
		waitFor("tauri://move with the physical outer position (200,100)", sawEvent("tauri://move", `{"x":200,"y":100}`))
		ox, oy := w.OuterPosition()
		_ = w.SetPosition(ox, oy)
		time.Sleep(300 * time.Millisecond)
		if nx, ny := w.OuterPosition(); nx != ox || ny != oy {
			fail("OuterPosition -> SetPosition round trip moved (%d,%d) to (%d,%d)", ox, oy, nx, ny)
		}
		if ix, iy := w.InnerPosition(); ix < ox || iy < oy {
			fail("InnerPosition (%d,%d) is outside the frame origin (%d,%d)", ix, iy, ox, oy)
		}
		if os.Getenv("GOURI_EXPECT_WM_FRAME") == "1" {
			// Under a decorating window manager the client origin lies inside
			// the frame, so a move event carrying the client origin instead
			// of the frame origin would not match (200,100) above.
			if ix, iy := w.InnerPosition(); ix == ox && iy == oy {
				fail("no window manager frame: InnerPosition equals OuterPosition (%d,%d)", ix, iy)
			}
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

type testAssets map[string]string

func (m testAssets) ServeAsset(p string) ([]byte, string, error) {
	body, ok := m[p]
	if !ok {
		return nil, "", os.ErrNotExist
	}
	return []byte(body), "text/html; charset=utf-8", nil
}

// RunMenuAcceleratorChild is a child-process scenario for the external
// TestMain. It drives the window's accel groups the way GTK does for a key
// press (gtk_accel_groups_activate) and checks that a custom accelerator
// reaches the menu handler, that the Undo role undoes typing in a focused
// input through WebKit's editing commands, and that Copy is not registered as
// an accelerator (the web view already owns Ctrl+C).
func RunMenuAcceleratorChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	menuIDs := make(chan string, 4)
	app, err := NewApp(
		WithSmokeTest(30*time.Second),
		WithInitScript(ipc.BridgeScript()),
		WithAssetProvider("gouri", testAssets{"index.html": `<!doctype html><html><body><input id="i">
<script>
addEventListener("load", function () {
  var i = document.getElementById("i");
  i.focus();
  document.execCommand("insertText", false, "hello");
  window.__TAURI_INTERNALS__.invoke("ready", { v: i.value });
});
</script></body></html>`}),
		WithMenu([]core.MenuItem{
			{Label: "App", Submenu: []core.MenuItem{
				{Role: "hide", Label: "Hide", Accelerator: "Cmd+H"},
				{Role: "hideOthers", Label: "Hide Others", Accelerator: "Alt+Cmd+H"},
				{Role: "about", Label: "About", Accelerator: "CmdOrCtrl+I"},
			}},
			{Label: "File", Submenu: []core.MenuItem{{ID: "custom.k", Label: "Custom", Accelerator: "CmdOrCtrl+Shift+K"}}},
			{Label: "Edit", Submenu: []core.MenuItem{{Role: "undo", Label: "Undo"}, {Role: "redo", Label: "Redo"}, {Role: "copy", Label: "Copy"}}},
		}),
		WithMenuHandler(func(id string) { menuIDs <- id }),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	var activate func(object uintptr, key uint32, mods uint32) int32
	purego.RegisterLibFunc(&activate, app.libs.resolved.GTK, "gtk_accel_groups_activate")
	const (
		gdkShiftMask                 = 1 << 0
		gdkControlMask               = 1 << 2
		gdkMod1Mask                  = 1 << 3
		keyC, keyK, keyZ, keyH, keyI = 0x063, 0x06b, 0x07a, 0x068, 0x069
	)

	var w *Window
	failures := 0
	fail := func(format string, args ...any) {
		failures++
		fmt.Printf("MENU_FAIL: "+format+"\n", args...)
	}
	reported := make(chan string, 1)
	app.Bind("report", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			V string `json:"v"`
		}
		_ = json.Unmarshal(raw, &args)
		reported <- args.V
		return nil, nil
	})
	app.Bind("ready", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			V string `json:"v"`
		}
		_ = json.Unmarshal(raw, &args)
		go func() {
			defer app.Quit()
			if args.V != "hello" {
				fail("page did not type into the input: %q", args.V)
				return
			}
			var handled int32
			DispatchMainSync(func() { handled = activate(w.NativeHandle(), keyK, gdkControlMask|gdkShiftMask) })
			if handled == 0 {
				fail("Ctrl+Shift+K was not handled by the window's accel groups")
			}
			select {
			case id := <-menuIDs:
				if id != "custom.k" {
					fail("menu handler got %q, want custom.k", id)
				}
			case <-time.After(3 * time.Second):
				fail("menu handler not called for Ctrl+Shift+K")
			}
			// Hide, Hide Others and About do nothing on Linux; like muda (which
			// creates no item for them), their keys must reach the page.
			for _, k := range []struct {
				name      string
				key, mods uint32
			}{{"Ctrl+H", keyH, gdkControlMask}, {"Alt+Ctrl+H", keyH, gdkControlMask | gdkMod1Mask}, {"Ctrl+I", keyI, gdkControlMask}} {
				DispatchMainSync(func() { handled = activate(w.NativeHandle(), k.key, k.mods) })
				if handled != 0 {
					fail("%s was swallowed by a menu item whose role does nothing on Linux", k.name)
				}
			}
			DispatchMainSync(func() { handled = activate(w.NativeHandle(), keyC, gdkControlMask) })
			if handled != 0 {
				fail("Ctrl+C must stay with the web view, but the Copy item registered it")
			}
			DispatchMainSync(func() { handled = activate(w.NativeHandle(), keyZ, gdkControlMask) })
			if handled == 0 {
				fail("Ctrl+Z was not handled by the window's accel groups")
			}
			time.Sleep(300 * time.Millisecond)
			_ = w.Eval(`window.__TAURI_INTERNALS__.invoke("report", { v: document.getElementById("i").value })`)
			select {
			case v := <-reported:
				if v != "" {
					fail("Undo role left the input at %q, want it undone", v)
				}
			case <-time.After(5 * time.Second):
				fail("no report from the page after Undo")
			}
		}()
		return nil, nil
	})

	cw, err := app.CreateWindow(core.WindowOptions{Label: "menu", Width: 480, Height: 320, URL: "gouri://localhost/index.html"})
	if err != nil {
		fmt.Fprintln(os.Stderr, "create window:", err)
		return 2
	}
	w = cw.(*Window)
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return 2
	}
	if failures > 0 {
		return 1
	}
	fmt.Println("MENU_ACCEL_OK")
	return 0
}

// RunMainThreadChild is a child-process scenario for the external TestMain,
// which calls it from the program's main goroutine like an application's
// main(). Before NewApp, CreateWindow (gtk_init) and Run (gtk_main) the
// goroutine is forced off its OS thread unless it is locked to it; GTK and
// WebKit must still run on the process main thread.
func RunMainThreadChild() int {
	// evict makes the calling goroutine leave its OS thread unless it is
	// locked to it. With one P, the goroutine started here runs on the
	// caller's thread as soon as the caller blocks, locks that thread and
	// parks on it for good; an unlocked caller then resumes on another
	// thread. A caller locked to its thread keeps it, and the evictor gets a
	// different one. This is deterministic, unlike waiting for the scheduler
	// to migrate the goroutine.
	evict := func() {
		prev := runtime.GOMAXPROCS(1)
		defer runtime.GOMAXPROCS(prev)
		parked := make(chan struct{})
		go func() {
			runtime.LockOSThread()
			close(parked)
			select {}
		}()
		<-parked
	}

	evict()
	app, err := NewApp(WithSmokeTest(15 * time.Second))
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	evict()
	if _, err := app.CreateWindow(core.WindowOptions{Label: "tid", Width: 200, Height: 120}); err != nil {
		fmt.Fprintln(os.Stderr, "create window:", err)
		return 2
	}
	initTID := gtkMainTID.Load()
	evict()
	var loopTID int64
	DispatchMainAsync(func() {
		loopTID = currentTID()
		app.Quit()
	})
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return 2
	}
	pid := int64(os.Getpid())
	fmt.Printf("THREADS pid=%d gtk_init=%d gtk_main=%d\n", pid, initTID, loopTID)
	if initTID != pid || loopTID != pid {
		return 1
	}
	fmt.Println("MAIN_THREAD_OK")
	return 0
}

// RunCloseRequestedChild is a child-process scenario for the external
// TestMain. Tauri semantics: close() goes through close-requested exactly like
// the native close button (a hook or JS listener can keep the window open),
// while destroy() skips the event.
func RunCloseRequestedChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var hookCalls atomic.Int32
	var allow atomic.Bool
	var allowHidden atomic.Bool
	app, err := NewApp(
		WithSmokeTest(20*time.Second),
		WithOnWindowCloseRequested(func(label string) bool {
			hookCalls.Add(1)
			if label == "hidden" {
				return allowHidden.Load()
			}
			return allow.Load() || label != "hooked"
		}),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	for _, label := range []string{"hooked", "listener", "keep"} {
		if _, err := app.CreateWindow(core.WindowOptions{Label: label, Width: 200, Height: 120}); err != nil {
			fmt.Fprintln(os.Stderr, "create window:", err)
			return 2
		}
	}
	hidden := false
	if _, err := app.CreateWindow(core.WindowOptions{Label: "hidden", Width: 200, Height: 120, Visible: &hidden}); err != nil {
		fmt.Fprintln(os.Stderr, "create hidden window:", err)
		return 2
	}

	failures := 0
	fail := func(format string, args ...any) {
		failures++
		fmt.Printf("CLOSE_FAIL: "+format+"\n", args...)
	}
	settle := func() { time.Sleep(300 * time.Millisecond) }
	waitCalls := func(n int32) {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && hookCalls.Load() < n; time.Sleep(20 * time.Millisecond) {
		}
		settle()
	}
	waitGone := func(label string) bool {
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if !app.WindowExists(label) {
				return true
			}
		}
		return false
	}

	go func() {
		defer app.Quit()
		settle()
		// close() asks first; the hook keeps the window open.
		if err := app.CloseWindow("hooked"); err != nil {
			fail("CloseWindow(hooked): %v", err)
		}
		waitCalls(1)
		if hookCalls.Load() != 1 {
			fail("close() did not emit close-requested to the hook (calls=%d)", hookCalls.Load())
		}
		if !app.WindowExists("hooked") {
			fail("close() closed the window although the close-requested hook refused")
		}
		allow.Store(true)
		_ = app.CloseWindow("hooked")
		if !waitGone("hooked") {
			fail("close() did not close the window once the hook allowed it")
		}

		// A JS onCloseRequested listener defers the close to the page.
		_ = app.SetCloseRequestedListener("listener", true)
		before := hookCalls.Load()
		_ = app.CloseWindow("listener")
		waitCalls(before + 1)
		if hookCalls.Load() != before+1 {
			fail("close() with a JS listener did not emit close-requested")
		}
		if !app.WindowExists("listener") {
			fail("close() closed the window although a JS onCloseRequested listener is registered")
		}
		// destroy() skips close-requested.
		before = hookCalls.Load()
		_ = app.DestroyWindow("listener")
		if !waitGone("listener") {
			fail("destroy() did not close the window")
		}
		if hookCalls.Load() != before {
			fail("destroy() emitted close-requested")
		}

		// A never-shown (unrealized) window still runs close-requested and closes
		// when allowed, even though GTK 3 drops gtk_window_close on it.
		before = hookCalls.Load()
		if err := app.CloseWindow("hidden"); err != nil {
			fail("CloseWindow(hidden): %v", err)
		}
		waitCalls(before + 1)
		if hookCalls.Load() != before+1 {
			fail("close() on hidden window did not emit close-requested (calls=%d)", hookCalls.Load()-before)
		}
		if !app.WindowExists("hidden") {
			fail("close() closed hidden window although the close-requested hook refused")
		}
		allowHidden.Store(true)
		_ = app.CloseWindow("hidden")
		if !waitGone("hidden") {
			fail("close() did not close hidden window once the hook allowed it")
		}
	}()

	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return 2
	}
	if failures > 0 {
		return 1
	}
	fmt.Println("CLOSE_REQUESTED_OK")
	return 0
}

// RunSchemeBodyStreamChild is a child-process scenario for the external
// TestMain. webkit_uri_scheme_request_get_http_body returns a GInputStream the
// caller owns (transfer full); after a POST with a body is handled, the
// stream must be finalized instead of leaking once per request.
func RunSchemeBodyStreamChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	l, err := loadNativeLibs()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if l.webkitURISchemeRequestGetHTTPBody == nil {
		fmt.Println("SKIP_NO_HTTP_BODY_API")
		return 0
	}
	var weakRef func(obj uintptr, notify uintptr, data uintptr)
	purego.RegisterLibFunc(&weakRef, l.resolved.GObject, "g_object_weak_ref")
	var streams, finalized atomic.Int32
	notify := purego.NewCallback(func(_data, _obj uintptr) { finalized.Add(1) })
	realGetBody := l.webkitURISchemeRequestGetHTTPBody
	l.webkitURISchemeRequestGetHTTPBody = func(req uintptr) uintptr {
		stream := realGetBody(req)
		if stream != 0 {
			streams.Add(1)
			weakRef(stream, notify, 0)
		}
		return stream
	}

	var gotBody atomic.Value
	gotBody.Store("")
	app, err := NewApp(
		WithSmokeTest(20*time.Second),
		WithInitScript(ipc.BridgeScript()),
		WithSchemeHandler("gouri", SchemeHandlerFunc(func(task SchemeTask) {
			if strings.HasSuffix(task.URL(), "/echo") {
				gotBody.Store(string(task.Body()))
				_ = task.Respond(200, map[string]string{"Content-Type": "text/plain"}, []byte("ok"))
				return
			}
			_ = task.Respond(200, map[string]string{"Content-Type": "text/html"}, []byte(`<!doctype html><script>
fetch("gouri://localhost/echo", { method: "POST", body: "payload-123" })
  .then(function () { window.__TAURI_INTERNALS__.invoke("done", {}); });
</script>`))
		})),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	app.Bind("done", func(context.Context, json.RawMessage) (any, error) {
		go func() {
			time.Sleep(300 * time.Millisecond)
			app.Quit()
		}()
		return nil, nil
	})
	if _, err := app.CreateWindow(core.WindowOptions{Label: "body", Width: 200, Height: 120, URL: "gouri://localhost/index.html"}); err != nil {
		fmt.Fprintln(os.Stderr, "create window:", err)
		return 2
	}
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return 2
	}
	fmt.Printf("BODY=%q STREAMS=%d FINALIZED=%d\n", gotBody.Load(), streams.Load(), finalized.Load())
	if gotBody.Load() != "payload-123" || streams.Load() == 0 || finalized.Load() != streams.Load() {
		return 1
	}
	fmt.Println("SCHEME_BODY_OK")
	return 0
}

// RunCloseDestroysChild verifies that Close() actually finalizes both a
// never-shown (unrealized) window and a shown window while gtk_main is running.
func RunCloseDestroysChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	l, err := loadNativeLibs()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	var weakRef func(obj uintptr, notify uintptr, data uintptr)
	purego.RegisterLibFunc(&weakRef, l.resolved.GObject, "g_object_weak_ref")
	var hiddenFreed, shownFreed atomic.Bool
	notify := purego.NewCallback(func(data, _obj uintptr) {
		switch data {
		case 1:
			hiddenFreed.Store(true)
		case 2:
			shownFreed.Store(true)
		}
	})

	app, err := NewApp(WithSmokeTest(20 * time.Second))
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	hidden := false
	visible := true
	hiddenCW, err := app.CreateWindow(core.WindowOptions{Label: "hidden", Width: 200, Height: 120, Visible: &hidden})
	if err != nil {
		fmt.Fprintln(os.Stderr, "create hidden:", err)
		return 2
	}
	shownCW, err := app.CreateWindow(core.WindowOptions{Label: "shown", Width: 200, Height: 120, Visible: &visible})
	if err != nil {
		fmt.Fprintln(os.Stderr, "create shown:", err)
		return 2
	}
	if _, err := app.CreateWindow(core.WindowOptions{Label: "keep", Width: 200, Height: 120, Visible: &hidden}); err != nil {
		fmt.Fprintln(os.Stderr, "create keep:", err)
		return 2
	}
	hiddenWin := hiddenCW.(*Window)
	shownWin := shownCW.(*Window)
	weakRef(hiddenWin.gtkWin, notify, 1)
	weakRef(shownWin.gtkWin, notify, 2)

	var hiddenWhileRunning, shownWhileRunning atomic.Bool
	go func() {
		defer app.Quit()
		// Wait until gtk_main is turning.
		turns := make(chan struct{})
		DispatchMainAsync(func() { close(turns) })
		<-turns
		_ = hiddenWin.Close()
		_ = shownWin.Close()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if hiddenFreed.Load() && shownFreed.Load() {
				break
			}
		}
		hiddenWhileRunning.Store(hiddenFreed.Load())
		shownWhileRunning.Store(shownFreed.Load())
	}()

	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return 2
	}
	fmt.Printf("HIDDEN_FREED=%t SHOWN_FREED=%t\n", hiddenWhileRunning.Load(), shownWhileRunning.Load())
	if !hiddenWhileRunning.Load() || !shownWhileRunning.Load() {
		return 1
	}
	fmt.Println("CLOSE_DESTROYS_OK")
	return 0
}
