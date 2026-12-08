//go:build gate4

package gate4

import (
	"regexp"
	"runtime"
	"strconv"
	"testing"
	"time"
)

// TestRequestUserAttentionReachesTheDesktop runs requestUserAttention through
// the native backends (dock request on macOS, FlashWindowEx on Windows, the
// urgency hint on Linux) with the arguments @tauri-apps/api sends. On Linux
// the X11 WM_HINTS urgency flag is read back from the X server: set for
// both request types and cleared by a null request.
func TestRequestUserAttentionReachesTheDesktop(t *testing.T) {
	a := LaunchWithoutInput(t)
	request := func(value any) {
		t.Helper()
		var out struct {
			Error string `json:"error"`
		}
		a.Page("main", "windowInvoke", map[string]any{"cmd": "request_user_attention", "args": map[string]any{"value": value}}, &out)
		if out.Error != "" {
			t.Fatalf("request_user_attention(%v) rejected: %s", value, out.Error)
		}
	}
	urgent := func() bool { return false }
	if runtime.GOOS == "linux" {
		urgent = x11UrgencyHint(t, "Gate4 Harness")
	}
	waitUrgent := func(want bool) {
		t.Helper()
		if runtime.GOOS != "linux" {
			return
		}
		deadline := time.Now().Add(5 * time.Second)
		for urgent() != want {
			if time.Now().After(deadline) {
				t.Fatalf("WM_HINTS urgency = %v, want %v", !want, want)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}

	request(map[string]string{"type": "Critical"})
	waitUrgent(true)
	request(nil)
	waitUrgent(false)
	request(map[string]string{"type": "Informational"})
	waitUrgent(true)
	request(nil)
	waitUrgent(false)
	a.AssertAlive()
}

// x11UrgencyHint finds the top-level X window titled title and returns a
// reader for the XUrgencyHint bit of its WM_HINTS.
func x11UrgencyHint(t *testing.T, title string) func() bool {
	t.Helper()
	id := x11WindowByTitle(t, title)
	const xUrgencyHint = 1 << 8
	// xprop prints "WM_HINTS(WM_HINTS) = <flags>" for this format.
	flagsRe := regexp.MustCompile(`WM_HINTS(?:\(WM_HINTS\))? = (\d+)`)
	return func() bool {
		out := x11Prop(t, id, "WM_HINTS", "32i", " = $0")
		f := flagsRe.FindStringSubmatch(out)
		if f == nil {
			return false
		}
		flags, err := strconv.ParseUint(f[1], 10, 32)
		if err != nil {
			t.Fatalf("xprop WM_HINTS %q: %v", out, err)
		}
		return flags&xUrgencyHint != 0
	}
}
