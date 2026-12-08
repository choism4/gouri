//go:build gate4

package gate4

import (
	"os/exec"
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
	for _, tool := range []string{"xwininfo", "xprop"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("%s (x11-utils) is required to read WM_HINTS: %v", tool, err)
		}
	}
	tree, err := exec.Command("xwininfo", "-root", "-tree").Output()
	if err != nil {
		t.Fatalf("xwininfo -root -tree: %v", err)
	}
	m := regexp.MustCompile(`(0x[0-9a-f]+) "` + regexp.QuoteMeta(title) + `"`).FindSubmatch(tree)
	if m == nil {
		t.Fatalf("no X window titled %q in:\n%s", title, tree)
	}
	id := string(m[1])
	const xUrgencyHint = 1 << 8
	flagsRe := regexp.MustCompile(`WM_HINTS = (\d+)`)
	return func() bool {
		out, err := exec.Command("xprop", "-id", id, "-f", "WM_HINTS", "32i", " = $0", "WM_HINTS").Output()
		if err != nil {
			t.Fatalf("xprop WM_HINTS of %s: %v", id, err)
		}
		f := flagsRe.FindSubmatch(out)
		if f == nil {
			return false
		}
		flags, err := strconv.ParseUint(string(f[1]), 10, 32)
		if err != nil {
			t.Fatalf("xprop WM_HINTS %q: %v", out, err)
		}
		return flags&xUrgencyHint != 0
	}
}

