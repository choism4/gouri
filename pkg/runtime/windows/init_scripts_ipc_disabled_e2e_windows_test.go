//go:build windows

package windows

import (
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// The page's first script puts the type of window.initRan, then which IPC globals
// (__TAURI_INTERNALS__, __GOURI_INTERNALS__, __GOURI__, isTauri) exist as 1/0 flags,
// in document.title.
const initRanPage = `<!doctype html><html><head><title>none</title><script>
document.title = "t:" + (typeof window.initRan) + "_" + ["__TAURI_INTERNALS__", "__GOURI_INTERNALS__", "__GOURI__", "isTauri"].map(function (k) { return k in window ? "1" : "0"; }).join("");
</script></head><body></body></html>`

// A document-start init script must run in a window created with DisableIPC, as
// Tauri's initialization scripts do. Before the fix the user scripts were skipped
// together with the bridge, so the page saw "undefined".
func TestE2EInitScriptsRunWithIPCDisabled(t *testing.T) {
	guitest.Require(t)
	// Real apps install the bridge as a user init script; it must stay out without IPC.
	h := startE2EApp(t, WithInitScript(ipc.BridgeScript()), WithInitScript("window.initRan = true"))
	hidden := false
	for _, c := range []struct {
		label      string
		disableIPC bool
		want       string
	}{{"ipcon", false, "t:boolean_1111"}, {"ipcoff", true, "t:boolean_0000"}} {
		w := h.openWindow(t, c.label, initRanPage, core.WindowOptions{Visible: &hidden, DisableIPC: c.disableIPC})
		if got := waitTitle(t, h, w, "t:"); got != c.want {
			t.Fatalf("window %q at document start: %q, want %q (typeof window.initRan, then __TAURI_INTERNALS__ __GOURI_INTERNALS__ __GOURI__ isTauri present)", c.label, got, c.want)
		}
	}
}
