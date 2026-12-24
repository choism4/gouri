//go:build windows

package windows

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/desktopcontract"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

// The E2E tests in this package drive a real Win32 message loop and a real WebView2
// runtime on an interactive desktop. They run on the windows-latest CI runner with
// GOURI_GUI_TESTS=1 (set only by CI, see internal/guitest) and are skipped elsewhere.

type e2eApp struct {
	app    *App
	logs   *syncBuffer
	runErr chan error
	dir    string
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func requireWindowsE2E(t *testing.T) {
	t.Helper()
	guitest.Require(t)
}

// startE2EApp runs App.Run on its own locked goroutine and waits for the loop.
func startE2EApp(t *testing.T, opts ...Option) *e2eApp {
	t.Helper()
	requireWindowsE2E(t)
	dir, err := os.MkdirTemp("", "gouri-wv2-e2e-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	logs := &syncBuffer{}
	all := append([]Option{
		WithLogger(slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))),
		WithUserDataFolder(dir),
	}, opts...)
	app, err := NewApp(all...)
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	h := &e2eApp{app: app, logs: logs, runErr: make(chan error, 1), dir: dir}
	go func() { h.runErr <- app.Run() }()
	waitFor(t, 10*time.Second, "message loop running", func() bool { return app.running.Load() })
	t.Cleanup(func() {
		app.Quit()
		select {
		case err := <-h.runErr:
			if err != nil {
				t.Errorf("App.Run returned error: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Errorf("App.Run did not return after Quit")
		}
		if t.Failed() {
			t.Logf("runtime log:\n%s", logs.String())
		}
		// The WebView2 browser process may still hold the profile for a moment.
		go func() {
			time.Sleep(3 * time.Second)
			_ = os.RemoveAll(dir)
		}()
	})
	return h
}

// openWindow creates a window, loads html and waits for the controller and first
// navigation to finish.
func (h *e2eApp) openWindow(t *testing.T, label, html string, opts core.WindowOptions) *Window {
	t.Helper()
	opts.Label = label
	if opts.Width == 0 {
		opts.Width = 480
	}
	if opts.Height == 0 {
		opts.Height = 360
	}
	cw, err := h.app.CreateWindow(opts)
	if err != nil {
		t.Fatalf("CreateWindow(%q): %v", label, err)
	}
	w := cw.(*Window)
	if err := w.LoadHTML(html, ""); err != nil {
		t.Fatalf("LoadHTML: %v", err)
	}
	waitFor(t, 30*time.Second, "WebView2 controller attached", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.controller != nil && w.webView != nil
	})
	return w
}

// onMain runs fn on the App's UI thread and waits for it.
func (h *e2eApp) onMain(fn func()) {
	_ = h.app.dispatchMainSync(fn)
}

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out after %s waiting for %s", timeout, what)
}

func TestWindowDefaults(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	w := h.openWindow(t, "wire", `<!doctype html><script>
window.addEventListener("gouri://x", e => document.title = "got:" + JSON.stringify(e.detail))
document.title = "listening"
</script>`, core.WindowOptions{})
	waitTitle(t, h, w, "listening")
	if err := h.app.Emit("x", "value"); err != nil {
		t.Fatal(err)
	}
	if got := waitTitle(t, h, w, "got:"); got != `got:"value"` {
		t.Fatal(got)
	}
	if err := desktopcontract.CheckWindowDefaults(h.app); err != nil {
		t.Fatal(err)
	}
	if err := desktopcontract.CheckLabelReuse(h.app, false); err != nil {
		t.Fatal(err)
	}
	if err := desktopcontract.CheckConfiguredDisableIPC(h.app, func(w core.Window) bool { return w.(*Window).disableIPC }, false); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(desktopcontract.CheckWindowControls(h.app, "windows"), desktopcontract.CheckChildView(h.app, "windows")); err != nil {
		t.Fatal(err)
	}
}
