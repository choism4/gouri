//go:build windows

package windows

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

var e2eGetForegroundWindow = e2eUser32.NewProc("GetForegroundWindow")

// Regression: forwarding WM_SETFOCUS into WebView2 (MoveFocus) sent the parent
// WM_KILLFOCUS, which emitted a blur on every activation (focus, blur, focus).
// One activation must report exactly one focus change and no blur.
func TestE2EActivationReportsOneFocusAndNoBlur(t *testing.T) {
	guitest.Require(t)
	guitest.LockDesktop(t) // a dialog or menu of another test would take the focus
	var mu sync.Mutex
	var events []string
	h := startE2EApp(t, WithOnWindowFocusChanged(func(label string, focused bool) {
		mu.Lock()
		events = append(events, fmt.Sprintf("%s:%v", label, focused))
		mu.Unlock()
	}))
	other := h.openWindow(t, "focus-other", e2eBlankHTML, core.WindowOptions{})
	target := h.openWindow(t, "focus-target", e2eBlankHTML, core.WindowOptions{})

	activate := func(hwnd uintptr) {
		waitFor(t, 10*time.Second, fmt.Sprintf("window %#x to become foreground", hwnd), func() bool {
			var fg uintptr
			h.onMain(func() {
				_, _, _ = e2eSetForegroundWindow.Call(hwnd)
				fg, _, _ = e2eGetForegroundWindow.Call()
			})
			return fg == hwnd
		})
	}
	activate(other.HWND())
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	events = nil
	mu.Unlock()

	activate(target.HWND())
	// Wait for MoveFocus to land in WebView2, then for any late focus messages.
	waitFor(t, 10*time.Second, "keyboard focus inside the target's WebView2", func() bool {
		var in bool
		h.onMain(func() {
			f, _, _ := e2eGetFocus.Call()
			if f != 0 && f != target.HWND() {
				r, _, _ := e2eIsChild.Call(target.HWND(), f)
				in = r != 0
			}
		})
		return in
	})
	time.Sleep(500 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	var got []string
	for _, e := range events {
		if strings.HasPrefix(e, "focus-target:") {
			got = append(got, e)
		}
	}
	if len(got) != 1 || got[0] != "focus-target:true" {
		t.Fatalf("focus events for the activated window = %v (all: %v), want exactly [focus-target:true]", got, events)
	}
}
