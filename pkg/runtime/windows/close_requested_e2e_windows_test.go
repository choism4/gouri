//go:build windows

package windows

import (
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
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
		if hr, _, _ := comSyscall(wv.Vtbl.GetDocumentTitle, uintptr(unsafe.Pointer(wv)), uintptr(unsafe.Pointer(&raw))); SucceededHRESULT(hr) {
			title = takeCOMString(raw)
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

func windowOpen(h *e2eApp, label string) bool {
	_, ok := h.app.WindowByLabel(label)
	return ok
}

// The native close request (WM_CLOSE, sent by the title-bar close button) runs
// the close-requested flow: the event is emitted, a JS listener or the Go hook
// keeps the window, otherwise it closes. App.CloseWindow and DestroyWindow close
// directly on every runtime (darwin and linux too), without the event.
func TestE2ENativeCloseRequestAndCloseWindowContract(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t, WithOnWindowCloseRequested(func(label string) bool { return label != "guarded" }))
	// Keeps the app alive: closing the last window quits it.
	h.openWindow(t, "anchor", "<!doctype html><title>anchor</title>", core.WindowOptions{})
	requestClose := func(w *Window) {
		h.onMain(func() { _, _, _ = procPostMessageW.Call(w.HWND(), WM_CLOSE, 0, 0) })
	}

	// A JS onCloseRequested listener is active: the event is emitted and the
	// window stays (the listener decides whether to destroy it).
	w := h.openWindow(t, "listened", closeRequestedPage, core.WindowOptions{})
	waitTitle(t, h, w, "none")
	if err := h.app.SetCloseRequestedListener("listened", true); err != nil {
		t.Fatal(err)
	}
	requestClose(w)
	if got := waitTitle(t, h, w, "cr1"); got != "cr1:null" {
		t.Fatalf("close-requested detail = %q, want cr1:null", got)
	}
	if !windowOpen(h, "listened") {
		t.Fatal("window closed although a JS close-requested listener is active")
	}
	// destroy() closes without the event.
	if err := h.app.DestroyWindow("listened"); err != nil {
		t.Fatalf("DestroyWindow: %v", err)
	}
	waitFor(t, 5*time.Second, "destroyed window to go away", func() bool { return !windowOpen(h, "listened") })

	// The Go hook blocks a user close: blocked payload, window kept.
	g := h.openWindow(t, "guarded", closeRequestedPage, core.WindowOptions{})
	waitTitle(t, h, g, "none")
	requestClose(g)
	if got := waitTitle(t, h, g, "cr1"); got != `cr1:{"blocked":true}` {
		t.Fatalf("guarded close-requested = %q, want blocked payload", got)
	}
	if !windowOpen(h, "guarded") {
		t.Fatal("window closed although OnWindowCloseRequested blocked it")
	}
	// The Go API closes it anyway (the hide-to-tray "Quit" path), as on darwin/linux.
	if err := h.app.CloseWindow("guarded"); err != nil {
		t.Fatalf("CloseWindow: %v", err)
	}
	waitFor(t, 5*time.Second, "CloseWindow to close a guarded window", func() bool { return !windowOpen(h, "guarded") })

	// Nothing intercepts: the window closes.
	p := h.openWindow(t, "plain", closeRequestedPage, core.WindowOptions{})
	waitTitle(t, h, p, "none")
	requestClose(p)
	waitFor(t, 5*time.Second, "plain window to close", func() bool { return !windowOpen(h, "plain") })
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
