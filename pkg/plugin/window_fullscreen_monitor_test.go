package plugin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type fullscreenOnMonitorMock struct {
	extendedWindowMock
	calls []string
}

func (m *fullscreenOnMonitorMock) SetWindowFullscreenOnMonitor(label string, x, y float64) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.calls = append(m.calls, fmt.Sprintf("%s %v,%v", label, x, y))
	return nil
}

// TestSetFullscreenOnMonitorMatchesTauri sends set_fullscreen_on_monitor
// with @tauri-apps/api's arguments: {label, value: PhysicalPosition}, which
// serialises as {x, y}.
func TestSetFullscreenOnMonitorMatchesTauri(t *testing.T) {
	ctrl := &fullscreenOnMonitorMock{extendedWindowMock: *newExtendedWindowMock("main")}
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	call := func(args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: plugin.CmdWindowSetFullscreenOnMonitor, Args: json.RawMessage(args)})
	}
	if resp := call(`{"label":"main","value":{"x":2880,"y":-12.5}}`); !resp.OK {
		t.Fatalf("set_fullscreen_on_monitor = %+v", resp)
	}
	if got := strings.Join(ctrl.calls, "|"); got != "main 2880,-12.5" {
		t.Fatalf("calls = %s", got)
	}
	for _, c := range []struct{ args, code string }{
		{`{"label":"main"}`, plugin.ErrCodeInvalidArgs},
		{`{"label":"main","value":{"x":1}}`, plugin.ErrCodeInvalidArgs},
		{`{"label":"main","value":{"x":"a","y":1}}`, plugin.ErrCodeInvalidArgs},
		{`{"label":"ghost","value":{"x":0,"y":0}}`, plugin.ErrCodeNotFound},
	} {
		if resp := call(c.args); resp.OK || !strings.Contains(resp.Error, c.code) {
			t.Fatalf("set_fullscreen_on_monitor(%s) = %+v, want %s", c.args, resp, c.code)
		}
	}
}
