//go:build windows

package windows

import (
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

// The page's first script puts the type of window.initRan in document.title.
const initRanPage = `<!doctype html><html><head><title>none</title><script>
document.title = "t:" + (typeof window.initRan);
</script></head><body></body></html>`

// A document-start init script must run in a window created with DisableIPC, as
// Tauri's initialization scripts do. Before the fix the user scripts were skipped
// together with the bridge, so the page saw "undefined".
func TestE2EInitScriptsRunWithIPCDisabled(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t, WithInitScript("window.initRan = true"))
	hidden := false
	for _, c := range []struct {
		label      string
		disableIPC bool
	}{{"ipcon", false}, {"ipcoff", true}} {
		w := h.openWindow(t, c.label, initRanPage, core.WindowOptions{Visible: &hidden, DisableIPC: c.disableIPC})
		if got := waitTitle(t, h, w, "t:"); got != "t:boolean" {
			t.Fatalf("window %q: typeof window.initRan = %q at document start, want \"boolean\"", c.label, got[2:])
		}
	}
}
