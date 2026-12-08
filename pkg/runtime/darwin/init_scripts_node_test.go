//go:build darwin

package darwin

import (
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/internal/transporttest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// Regression: ipc.BridgeScript(), injected after the WKWebView transport by
// every app, replaced window.__GOURI_INTERNALS__ (the runtime defines no
// __GOURI__), so __TAURI_INTERNALS__.invoke() promises created against the
// runtime transport never settled. Headless: runs the real init script list
// in Node, no AppKit.
func TestRuntimeTransportSurvivesBridgeScript(t *testing.T) {
	transporttest.Check(t, buildWindowInitScripts("main", []string{ipc.BridgeScript()}), func(id string, data any) (string, error) {
		b, err := json.Marshal(core.InvokeResponse{ID: id, OK: true, Data: data})
		if err != nil {
			return "", err
		}
		return resolveEvalJS(b), nil
	})
}
