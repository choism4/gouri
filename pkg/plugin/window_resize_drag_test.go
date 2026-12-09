package plugin_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type resizeDragMock struct {
	extendedWindowMock
	started []string
}

func (m *resizeDragMock) StartResizeDragging(label, direction string) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.started = append(m.started, label+":"+direction)
	return nil
}

func TestStartResizeDraggingMatchesTauri(t *testing.T) {
	ctrl := &resizeDragMock{extendedWindowMock: *newExtendedWindowMock("main")}
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	call := func(args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: plugin.CmdWindowStartResizeDragging, Args: json.RawMessage(args)})
	}
	for _, d := range plugin.ResizeDirections {
		if resp := call(`{"label":"main","value":"` + d + `"}`); !resp.OK {
			t.Fatalf("start_resize_dragging(%s) = %+v", d, resp)
		}
	}
	if got := strings.Join(ctrl.started, ","); got != "main:East,main:North,main:NorthEast,main:NorthWest,main:South,main:SouthEast,main:SouthWest,main:West" {
		t.Fatalf("started = %s", got)
	}
	for _, c := range []struct{ args, code string }{
		{`{"label":"main","value":"Up"}`, plugin.ErrCodeInvalidArgs},
		{`{"label":"main"}`, plugin.ErrCodeInvalidArgs},
		{`{"label":"ghost","value":"West"}`, plugin.ErrCodeNotFound},
	} {
		if resp := call(c.args); resp.OK || !strings.Contains(resp.Error, c.code) {
			t.Fatalf("start_resize_dragging(%s) = %+v, want %s", c.args, resp, c.code)
		}
	}
}
