//go:build linux

package linux

import (
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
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
