//go:build windows

package windows

import (
	"fmt"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

// A window closed, or an application ended, while WebView2 registers the start
// scripts gives everything back: nobody else holds the webview then.
func TestE2ECloseDuringStartScripts(t *testing.T) {
	guitest.Require(t)
	var opts []Option
	for i := range 200 { // many scripts, so that the wait is long enough
		opts = append(opts, WithInitScript(fmt.Sprintf("window.startScript = %d;", i)))
	}
	// The completions still under way belong to WebView2 and are not counted.
	handlers := func() (n int) {
		comObjMu.RLock()
		defer comObjMu.RUnlock()
		for _, entry := range comHandlers {
			if entry.iid != IIDCoreWebView2AddScriptToExecuteOnDocumentCreatedCompletedHandler {
				n++
			}
		}
		return n
	}
	for name, end := range map[string]func(*e2eApp, *Window){
		"close": func(_ *e2eApp, w *Window) { _ = w.Close() },
		"quit":  func(h *e2eApp, _ *Window) { h.app.Quit() },
	} {
		t.Run(name, func(t *testing.T) {
			h := startE2EApp(t, opts...)
			h.openWindow(t, "stays", "<!doctype html>", core.WindowOptions{})
			before := handlers()
			caught := false
			for i := 0; i < 20 && !caught; i++ {
				cw, err := h.app.CreateWindow(core.WindowOptions{Label: fmt.Sprint("window", i), Width: 480, Height: 360})
				if err != nil {
					t.Fatal(err)
				}
				w := cw.(*Window)
				waitFor(t, 30*time.Second, "webview", func() bool {
					w.mu.Lock()
					defer w.mu.Unlock()
					return w.starting != nil || w.webView != nil
				})
				h.onMain(func() {
					w.mu.Lock()
					caught = w.starting != nil
					w.mu.Unlock()
					if caught {
						end(h, w)
					}
				})
				if !caught {
					_ = w.Close()
				}
			}
			if !caught {
				t.Fatal("no window was still registering its scripts")
			}
			waitFor(t, 15*time.Second, "handlers released", func() bool { return handlers() <= before })
		})
	}
}
