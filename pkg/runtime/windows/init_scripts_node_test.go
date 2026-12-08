package windows

import (
	"testing"

	"github.com/choism4/gouri/internal/transporttest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// Regression: ipc.BridgeScript(), injected after the WebView2 bootstrap by
// every app, replaced window.__GOURI_INTERNALS__ (the bootstrap defines no
// __GOURI__), so __TAURI_INTERNALS__.invoke() promises created against the
// bootstrap transport never settled. The bridge must keep the runtime
// transport, and the transport must speak the raw/headers/binary wire format
// the bridge used to supply.
func TestRuntimeTransportSurvivesBridgeScript(t *testing.T) {
	transporttest.Check(t, BuildInitScripts("main", []string{ipc.BridgeScript()}), func(id string, data any) (string, error) {
		return BuildResolveJS(core.InvokeResponse{ID: id, OK: true, Data: data})
	})
}
