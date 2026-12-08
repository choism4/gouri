//go:build linux

package linux

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

// initRanAssets serves a page whose first script requests "report-<label>-<type>"
// with the type of window.initRan, so the test can read it without IPC.
type initRanAssets struct {
	mu      sync.Mutex
	reports map[string]string
}

func (r *initRanAssets) ServeAsset(p string) ([]byte, string, error) {
	if p == "index.html" {
		return []byte(`<!doctype html><html><head><script>
new Image().src = "report-" + new URLSearchParams(location.search).get("w") + "-" + (typeof window.initRan);
</script></head><body></body></html>`), "text/html; charset=utf-8", nil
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

func (r *initRanAssets) get(label string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.reports[label]
	return v, ok
}

// RunInitScriptsIPCDisabledChild is a child-process scenario for the external
// TestMain. A document-start init script must run in a window created with
// DisableIPC, as Tauri's initialization scripts do; before the fix the user
// scripts were skipped with the bridge and the page saw "undefined".
func RunInitScriptsIPCDisabledChild() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	assets := &initRanAssets{reports: map[string]string{}}
	app, err := NewApp(
		WithSmokeTest(30*time.Second),
		WithInitScript("window.initRan = true"),
		WithAssetProvider("gouri", assets),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "new app:", err)
		return 2
	}
	hidden := false
	labels := []string{"ipcon", "ipcoff"}
	for _, label := range labels {
		if _, err := app.CreateWindow(core.WindowOptions{
			Label:      label,
			Width:      240,
			Height:     160,
			Visible:    &hidden,
			DisableIPC: label == "ipcoff",
			URL:        "gouri://localhost/index.html?w=" + label,
		}); err != nil {
			fmt.Fprintln(os.Stderr, "create window:", err)
			return 2
		}
	}
	failures := 0
	go func() {
		defer app.Quit()
		for _, label := range labels {
			deadline := time.Now().Add(20 * time.Second)
			for time.Now().Before(deadline) {
				if _, ok := assets.get(label); ok {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			got, ok := assets.get(label)
			if !ok {
				failures++
				fmt.Printf("INIT_FAIL: window %q never reported typeof window.initRan\n", label)
			} else if got != "boolean" {
				failures++
				fmt.Printf("INIT_FAIL: window %q: typeof window.initRan = %q at document start, want \"boolean\"\n", label, got)
			}
		}
	}()
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		return 2
	}
	if failures > 0 {
		return 1
	}
	fmt.Println("INIT_SCRIPTS_OK")
	return 0
}
