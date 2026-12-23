//go:build darwin && !ios

package darwin

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func init() {
	registerNativeScenario("close_requested", scenarioCloseRequested)
}

const closeRequestedPage = `<!doctype html><html><body><script>
window.addEventListener("gouri://tauri://close-requested", function(e) {
  window.__GOURI_INTERNALS__.invoke("closeEvt", { label: document.title, detail: e.detail });
});
window.__GOURI_INTERNALS__.invoke("closeReady", { label: document.title });
</script></body></html>`

type closeEvt struct {
	Label  string          `json:"label"`
	Detail json.RawMessage `json:"detail"`
}

// CloseWindow (window.close() from JS) must behave like the native close button
// (Tauri Window::close -> on_close_requested): emit tauri://close-requested
// first and keep the window when a JS listener or the Go hook intercepts it.
// DestroyWindow (destroy()) closes without the event.
func scenarioCloseRequested(app *App, _ *slog.Logger) error {
	ready := make(chan string, 4)
	events := make(chan closeEvt, 16)
	app.Bind("closeReady", func(_ context.Context, raw json.RawMessage) (any, error) {
		var v struct {
			Label string `json:"label"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		ready <- v.Label
		return nil, nil
	})
	app.Bind("closeEvt", func(_ context.Context, raw json.RawMessage) (any, error) {
		var ev closeEvt
		if err := json.Unmarshal(raw, &ev); err != nil {
			return nil, err
		}
		events <- ev
		return nil, nil
	})
	app.SetOnWindowCloseRequested(func(label string) bool { return label != "guarded" })

	open := func(label string) (*Window, error) {
		wc, err := app.CreateWindow(core.WindowOptions{Label: label, Width: 200, Height: 150})
		if err != nil {
			return nil, err
		}
		w := wc.(*Window)
		page := closeRequestedPage[:len("<!doctype html><html>")] + "<head><title>" + label + "</title></head>" + closeRequestedPage[len("<!doctype html><html>"):]
		if err := w.LoadHTML(page, ""); err != nil {
			return nil, err
		}
		select {
		case got := <-ready:
			if got != label {
				return nil, scenarioErrorf("ready from %q, want %q", got, label)
			}
		case <-time.After(10 * time.Second):
			return nil, scenarioErrorf("page %q never loaded", label)
		}
		return w, nil
	}
	nextEvent := func() (closeEvt, bool) {
		select {
		case ev := <-events:
			return ev, true
		case <-time.After(3 * time.Second):
			return closeEvt{}, false
		}
	}
	isOpen := func(label string) bool {
		_, ok := app.WindowByLabel(label)
		return ok
	}

	// JS onCloseRequested listener active: close() emits and keeps the window.
	listened, err := open("listened")
	if err != nil {
		return err
	}
	if _, err := ipc.HandleEventListen(ipc.WithCallerWebview(context.Background(), listened.callerWebview()), json.RawMessage(
		`{"event":"tauri://close-requested","target":{"kind":"Window","label":"listened"},"handler":1}`)); err != nil {
		return err
	}
	if err := app.CloseWindow("listened"); err != nil {
		return err
	}
	ev, ok := nextEvent()
	if !ok {
		return scenarioErrorf("CloseWindow did not emit tauri://close-requested")
	}
	if ev.Label != "listened" || string(ev.Detail) != "null" {
		return scenarioErrorf("close-requested = %+v, want label listened with null payload", ev)
	}
	if !isOpen("listened") {
		return scenarioErrorf("window closed although a JS close listener intercepted it")
	}
	// destroy() bypasses the event.
	if err := app.DestroyWindow("listened"); err != nil {
		return err
	}
	if isOpen("listened") {
		return scenarioErrorf("DestroyWindow left the window open")
	}
	if ev, ok := nextEvent(); ok {
		return scenarioErrorf("DestroyWindow emitted close-requested: %+v", ev)
	}

	// Go OnWindowCloseRequested blocks: blocked payload, window kept.
	if _, err := open("guarded"); err != nil {
		return err
	}
	if err := app.CloseWindow("guarded"); err != nil {
		return err
	}
	ev, ok = nextEvent()
	if !ok || ev.Label != "guarded" || string(ev.Detail) != `{"blocked":true}` {
		return scenarioErrorf("guarded close-requested = %+v (received=%v), want blocked payload", ev, ok)
	}
	if !isOpen("guarded") {
		return scenarioErrorf("window closed although OnWindowCloseRequested blocked it")
	}
	if err := app.DestroyWindow("guarded"); err != nil {
		return err
	}

	// Nothing intercepts: close() closes the window.
	if _, err := open("plain"); err != nil {
		return err
	}
	if err := app.CloseWindow("plain"); err != nil {
		return err
	}
	if !waitFor(3*time.Second, func() bool { return !isOpen("plain") }) {
		return scenarioErrorf("uninterrupted CloseWindow left the window open")
	}
	return nil
}

func TestDarwinCloseWindowEmitsCloseRequested(t *testing.T) {
	runNativeScenario(t, "close_requested", "NSZombieEnabled=YES")
}
