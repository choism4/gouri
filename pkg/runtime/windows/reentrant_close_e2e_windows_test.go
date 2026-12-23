//go:build windows

package windows

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

// TestE2EHookClosesWindow closes a window from a hook that Windows runs inside the
// native call an operation makes. Close releases the web view objects right there,
// so an operation that went on with a pointer it had read before would call into
// freed memory. Each case also proves that the hook did run inside the operation.
func TestE2EHookClosesWindow(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	keep := h.openWindow(t, "keep-alive", "<p>keep</p>", core.WindowOptions{})

	var target atomic.Pointer[Window]
	var closedInside, inside atomic.Bool
	closeTarget := func(label string) {
		if w := target.Load(); w != nil && w.ID() == label && inside.Load() {
			target.Store(nil)
			closedInside.Store(true)
			_ = w.Close()
		}
	}
	onFocus := func(label string, _ bool) { closeTarget(label) }
	onResize := func(label string, _, _ int) { closeTarget(label) }

	hideBehind := func(w *Window) error { return errors.Join(w.Hide(), keep.Focus()) }

	for i, tc := range []struct {
		name    string
		focus   bool // close from the focus hook, otherwise from the resize hook
		prepare func(w *Window) error
		op      func(w *Window) error
	}{
		// Windows only lets the program in front activate a window it shows.
		{"show-focus", true, hideBehind, (*Window).Show},
		{"focus-focus", true, func(*Window) error { return keep.Focus() }, (*Window).Focus},
		{"show-then-focus", true, hideBehind, func(w *Window) error { return errors.Join(w.Show(), w.Focus()) }},
		{"hide-focus", true, (*Window).Focus, (*Window).Hide},
		{"maximize-resize", false, nil, (*Window).Maximize},
		{"minimize-focus", true, (*Window).Focus, (*Window).Minimize},
		{"fullscreen-resize", false, nil, func(w *Window) error { return w.SetFullscreen(true) }},
		{"leave-fullscreen-resize", false, func(w *Window) error { return w.SetFullscreen(true) }, func(w *Window) error { return w.SetFullscreen(false) }},
		{"decorations-resize", false, nil, func(w *Window) error { return w.SetDecorations(false) }},
		{"set-size-resize", false, nil, func(w *Window) error { w.SetSize(700, 500); return nil }},
		{"set-position-resize", false, (*Window).Maximize, func(w *Window) error { return w.SetPosition(10, 10) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			label := fmt.Sprintf("victim-%d", i)
			w := h.openWindow(t, label, "<p>victim</p>", core.WindowOptions{Resizable: true})
			h.app.SetOnWindowFocusChanged(nil)
			h.app.SetOnWindowResized(nil)
			if tc.prepare != nil {
				must(t, "prepare", tc.prepare(w))
			}
			time.Sleep(200 * time.Millisecond) // let queued activation messages pass
			if tc.focus {
				h.app.SetOnWindowFocusChanged(onFocus)
			} else {
				h.app.SetOnWindowResized(onResize)
			}
			closedInside.Store(false)
			target.Store(w)
			// On the UI thread, so that the hook can only run inside the operation.
			var opErr error
			h.onMain(func() {
				inside.Store(true)
				opErr = tc.op(w)
				inside.Store(false)
			})
			target.Store(nil)
			if !closedInside.Load() {
				t.Fatal("the hook did not run inside the operation; the case proves nothing")
			}
			if opErr != nil && !errors.Is(opErr, ErrWindowClosed) {
				t.Errorf("operation returned %v, want nil or ErrWindowClosed", opErr)
			}
			if w.HWND() != 0 || h.app.WindowExists(label) {
				t.Error("window is still there after Close")
			}
			if err := w.Show(); !errors.Is(err, ErrWindowClosed) {
				t.Errorf("Show after close = %v, want ErrWindowClosed", err)
			}
		})
	}
	h.app.SetOnWindowFocusChanged(nil)
	h.app.SetOnWindowResized(nil)

	t.Run("create", func(t *testing.T) {
		// The window is not registered yet when showing it runs the hook, so close
		// it by the only means an application has then: its native handle.
		remove := AddWindowCreatedHandler(func(hwnd uintptr, label string) {
			if label != "stillborn" {
				return
			}
			hwndRegistryMu.RLock()
			w := hwndWindows[hwnd]
			hwndRegistryMu.RUnlock()
			_ = w.Close()
		})
		defer remove()
		w, err := h.app.CreateWindow(core.WindowOptions{Label: "stillborn", Width: 300, Height: 200})
		if w != nil || !errors.Is(err, ErrWindowClosed) {
			t.Errorf("CreateWindow = %v, %v; want ErrWindowClosed", w, err)
		}
		if h.app.WindowExists("stillborn") {
			t.Error("a closed window was registered")
		}
	})

	// The runtime still works: the loop runs and the other window has its web view.
	must(t, "Focus the remaining window", keep.Focus())
	h.onMain(func() { keep.resizeWebViewToClient() })
	if logs := h.logs.String(); strings.Contains(logs, "panic") {
		t.Error("a panic was logged")
	}
}
