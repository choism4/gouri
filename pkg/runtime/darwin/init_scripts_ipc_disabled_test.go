//go:build darwin && !ios

package darwin

import (
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func init() {
	registerNativeScenario("init_scripts_ipc_disabled", scenarioInitScriptsIPCDisabled)
}

// reportAssets serves a page whose first script requests "report-<label>-<value>" with
// the type of window.initRan and which IPC globals (__TAURI_INTERNALS__,
// __GOURI_INTERNALS__, __GOURI__, isTauri) exist as 1/0 flags, so the test can read
// them without IPC.
type reportAssets struct {
	mu      sync.Mutex
	reports map[string]string // window label -> reported value
}

const initRanPage = `<!doctype html><html><head><script>
new Image().src = "report-" + new URLSearchParams(location.search).get("w") + "-" + (typeof window.initRan) + "_" + ["__TAURI_INTERNALS__", "__GOURI_INTERNALS__", "__GOURI__", "isTauri"].map(function (k) { return k in window ? "1" : "0"; }).join("");
</script></head><body></body></html>`

// Expected reports: the init script ran in both windows; the IPC globals exist only
// in the window with IPC.
const (
	initRanWithIPC    = "boolean_1111"
	initRanWithoutIPC = "boolean_0000"
)

func (r *reportAssets) ServeAsset(p string) ([]byte, string, error) {
	p = strings.TrimPrefix(p, "/")
	if strings.HasPrefix(p, "index.html") {
		return []byte(initRanPage), "text/html; charset=utf-8", nil
	}
	if rest, ok := strings.CutPrefix(p, "report-"); ok {
		if label, value, ok := strings.Cut(rest, "-"); ok {
			r.mu.Lock()
			r.reports[label] = value
			r.mu.Unlock()
		}
		return []byte{}, "image/png", nil
	}
	return nil, "", os.ErrNotExist
}

func (r *reportAssets) get(label string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.reports[label]
	return v, ok
}

// A document-start init script must run in a window created with DisableIPC, as
// Tauri's initialization scripts do. Before the fix the whole user-script block was
// skipped without IPC, so the page saw window.initRan as "undefined".
func scenarioInitScriptsIPCDisabled(app *App, _ *slog.Logger) error {
	assets := &reportAssets{reports: map[string]string{}}
	app.RegisterSchemeHandler("gouri", &assetProviderSchemeHandler{provider: assets})
	app.mu.Lock()
	// Real apps install the bridge as a user init script; it must stay out without IPC.
	app.initScripts = append(app.initScripts, ipc.BridgeScript(), "window.initRan = true")
	app.mu.Unlock()

	hidden := false
	for _, w := range []struct {
		label      string
		disableIPC bool
	}{{"ipcon", false}, {"ipcoff", true}} {
		if _, err := app.CreateWindow(core.WindowOptions{
			Label:      w.label,
			Width:      240,
			Height:     160,
			Visible:    &hidden,
			DisableIPC: w.disableIPC,
			URL:        "gouri://localhost/index.html?w=" + w.label,
		}); err != nil {
			return err
		}
	}
	for label, want := range map[string]string{"ipcon": initRanWithIPC, "ipcoff": initRanWithoutIPC} {
		if !waitFor(20*time.Second, func() bool { _, ok := assets.get(label); return ok }) {
			return scenarioErrorf("window %q never reported typeof window.initRan", label)
		}
		if got, _ := assets.get(label); got != want {
			return scenarioErrorf("window %q at document start: %q, want %q (typeof window.initRan, then __TAURI_INTERNALS__ __GOURI_INTERNALS__ __GOURI__ isTauri present)", label, got, want)
		}
	}
	return nil
}

func TestDarwinInitScriptsRunWithIPCDisabled(t *testing.T) {
	runNativeScenario(t, "init_scripts_ipc_disabled")
}
