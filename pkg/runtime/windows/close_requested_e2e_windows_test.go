//go:build windows

package windows

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// The page records every tauri://close-requested it receives in document.title.
const closeRequestedPage = `<!doctype html><html><head><title>none</title></head><body><script>
var n = 0;
window.addEventListener("gouri://tauri://close-requested", function (e) {
  n++;
  document.title = "cr" + n + ":" + JSON.stringify(e.detail);
});
</script></body></html>`

func documentTitle(h *e2eApp, w *Window) string {
	var title string
	h.onMain(func() {
		w.mu.Lock()
		wv := w.webView
		w.mu.Unlock()
		if wv == nil {
			return
		}
		var raw *uint16
		if hr, _, _ := syswin32.ComSyscall(wv.Vtbl.GetDocumentTitle, uintptr(unsafe.Pointer(wv)), uintptr(unsafe.Pointer(&raw))); SucceededHRESULT(hr) {
			title = syswin32.TakeCOMString(raw)
		}
	})
	return title
}

func waitTitle(t *testing.T, h *e2eApp, w *Window, prefix string) string {
	t.Helper()
	var title string
	waitFor(t, 10*time.Second, "document title "+prefix, func() bool {
		title = documentTitle(h, w)
		return strings.HasPrefix(title, prefix)
	})
	return title
}

// listenForClose does what a page does for onCloseRequested.
func listenForClose(w *Window) error {
	_, err := ipc.HandleEventListen(ipc.WithCallerWebview(context.Background(), w.callerWebview()), json.RawMessage(
		`{"event":"tauri://close-requested","target":{"kind":"Window","label":"`+w.id+`"},"handler":1}`))
	return err
}

func windowOpen(h *e2eApp, label string) bool {
	_, ok := h.app.WindowByLabel(label)
	return ok
}

// Both close requests run the close-requested flow: the title-bar button
// (WM_CLOSE) and App.CloseWindow (Tauri Window::close, identical on darwin and
// linux). The event is emitted; a JS listener or the Go hook keeps the window;
// otherwise it closes. DestroyWindow closes without the event.
func TestE2ECloseRequestFlowForTitleBarAndCloseWindow(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t, WithOnWindowCloseRequested(func(label string) bool { return !strings.HasPrefix(label, "guarded") }))
	// Keeps the app alive: closing the last window quits it.
	h.openWindow(t, "anchor", "<!doctype html><title>anchor</title>", core.WindowOptions{})

	closers := []struct {
		name  string
		close func(t *testing.T, w *Window)
	}{
		{"titlebar", func(t *testing.T, w *Window) {
			h.onMain(func() { _, _, _ = syswin32.ProcPostMessageW.Call(w.HWND(), WM_CLOSE, 0, 0) })
		}},
		{"closewindow", func(t *testing.T, w *Window) {
			if err := h.app.CloseWindow(w.id); err != nil {
				t.Fatalf("CloseWindow: %v", err)
			}
		}},
	}
	for _, c := range closers {
		t.Run(c.name, func(t *testing.T) {
			// A JS onCloseRequested listener is active: the event is emitted and
			// the window stays (the listener decides whether to destroy it).
			w := h.openWindow(t, "listened-"+c.name, closeRequestedPage, core.WindowOptions{})
			waitTitle(t, h, w, "none")
			if err := listenForClose(w); err != nil {
				t.Fatal(err)
			}
			c.close(t, w)
			if got := waitTitle(t, h, w, "cr1"); got != "cr1:null" {
				t.Fatalf("close-requested detail = %q, want cr1:null", got)
			}
			if !windowOpen(h, w.id) {
				t.Fatal("window closed although a JS close-requested listener is active")
			}
			// destroy() closes without the event.
			if err := h.app.DestroyWindow(w.id); err != nil {
				t.Fatalf("DestroyWindow: %v", err)
			}
			waitFor(t, 5*time.Second, "destroyed window to go away", func() bool { return !windowOpen(h, w.id) })

			// The Go hook blocks: blocked payload, window kept; DestroyWindow still closes it.
			g := h.openWindow(t, "guarded-"+c.name, closeRequestedPage, core.WindowOptions{})
			waitTitle(t, h, g, "none")
			c.close(t, g)
			if got := waitTitle(t, h, g, "cr1"); got != `cr1:{"blocked":true}` {
				t.Fatalf("guarded close-requested = %q, want blocked payload", got)
			}
			if !windowOpen(h, g.id) {
				t.Fatal("window closed although OnWindowCloseRequested blocked it")
			}
			if err := h.app.DestroyWindow(g.id); err != nil {
				t.Fatalf("DestroyWindow: %v", err)
			}
			waitFor(t, 5*time.Second, "DestroyWindow to close a guarded window", func() bool { return !windowOpen(h, g.id) })

			// Nothing intercepts: the window closes.
			p := h.openWindow(t, "plain-"+c.name, closeRequestedPage, core.WindowOptions{})
			waitTitle(t, h, p, "none")
			c.close(t, p)
			waitFor(t, 5*time.Second, "plain window to close", func() bool { return !windowOpen(h, p.id) })
		})
	}
}

// Regression: DOM window.close() raised WebView2's WindowCloseRequested, which had
// no handler, so the page could not close its window at all.
func TestE2EDOMWindowCloseRunsCloseRequested(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	w := h.openWindow(t, "domclose", closeRequestedPage, core.WindowOptions{})
	waitTitle(t, h, w, "none")
	if err := h.app.SetCloseRequestedListener("domclose", true); err != nil {
		t.Fatal(err)
	}
	if err := w.Eval("window.close()"); err != nil {
		t.Fatal(err)
	}
	if got := waitTitle(t, h, w, "cr1"); got != "cr1:null" {
		t.Fatalf("close-requested detail = %q, want cr1:null", got)
	}
	if !windowOpen(h, "domclose") {
		t.Fatal("window closed although a JS close-requested listener is active")
	}
	if err := h.app.SetCloseRequestedListener("domclose", false); err != nil {
		t.Fatal(err)
	}
	if err := w.Eval("window.close()"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, "window.close() to close the window", func() bool { return !windowOpen(h, "domclose") })
}
