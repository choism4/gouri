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

type sizeLimitsMock struct {
	extendedWindowMock
	maxWidth, maxHeight map[string]int
}

func (m *sizeLimitsMock) SetWindowMaxSize(label string, w, h int) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.maxWidth[label], m.maxHeight[label] = w, h
	return nil
}

func TestWindowMaxSizeAndSizeConstraintsMatchTauri(t *testing.T) {
	// extendedWindowMock reports scale factor 2.
	ctrl := &sizeLimitsMock{extendedWindowMock: *newExtendedWindowMock("main"), maxWidth: map[string]int{}, maxHeight: map[string]int{}}
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	call := func(cmd, args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: cmd, Args: json.RawMessage(args)})
	}

	// setMaxSize(new LogicalSize(800, 600)) as upstream serialises it.
	if resp := call(plugin.CmdWindowSetMaxSize, `{"label":"main","value":{"Logical":{"width":800,"height":600}}}`); !resp.OK || ctrl.maxWidth["main"] != 1600 || ctrl.maxHeight["main"] != 1200 {
		t.Fatalf("set_max_size(logical 800x600) = %+v, max=(%d,%d), want (1600,1200)", resp, ctrl.maxWidth["main"], ctrl.maxHeight["main"])
	}
	if resp := call(plugin.CmdWindowSetMaxSize, `{"label":"main","value":{"Physical":{"width":1000,"height":700}}}`); !resp.OK || ctrl.maxWidth["main"] != 1000 || ctrl.maxHeight["main"] != 700 {
		t.Fatalf("set_max_size(physical) = %+v, max=(%d,%d)", resp, ctrl.maxWidth["main"], ctrl.maxHeight["main"])
	}
	if resp := call(plugin.CmdWindowSetMaxSize, `{"label":"main","value":null}`); !resp.OK || ctrl.maxWidth["main"] != 0 || ctrl.maxHeight["main"] != 0 {
		t.Fatalf("set_max_size(null) = %+v, max=(%d,%d), want cleared", resp, ctrl.maxWidth["main"], ctrl.maxHeight["main"])
	}

	// setSizeConstraints({ minWidth: 300, maxHeight: 500 }) as upstream serialises it.
	resp := call(plugin.CmdWindowSetSizeConstraints, `{"label":"main","value":{"minWidth":{"Logical":300},"minHeight":null,"maxWidth":null,"maxHeight":{"Logical":500}}}`)
	if !resp.OK {
		t.Fatalf("set_size_constraints = %+v", resp)
	}
	if ctrl.minWidth["main"] != 600 || ctrl.minHeight["main"] != 0 || ctrl.maxWidth["main"] != 0 || ctrl.maxHeight["main"] != 1000 {
		t.Fatalf("constraints applied min=(%d,%d) max=(%d,%d), want min=(600,0) max=(0,1000)",
			ctrl.minWidth["main"], ctrl.minHeight["main"], ctrl.maxWidth["main"], ctrl.maxHeight["main"])
	}
	if resp := call(plugin.CmdWindowSetSizeConstraints, `{"label":"main","value":{"minWidth":{"Physical":900},"maxWidth":{"Physical":800}}}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("min > max = %+v, want ERR_INVALID_ARGS", resp)
	}
	if resp := call(plugin.CmdWindowSetSizeConstraints, `{"label":"main","value":{"minWidth":{"Logical":-1}}}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("negative axis = %+v, want ERR_INVALID_ARGS", resp)
	}
}
