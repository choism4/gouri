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

// dpiWindowMock records the physical geometry the window plugin passes to the
// runtime (the Go setters take physical pixels).
type dpiWindowMock struct {
	*extendedWindowMock
	size, pos [2]int
}

func (m *dpiWindowMock) SetWindowSize(label string, w, h int) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.size = [2]int{w, h}
	return nil
}

func (m *dpiWindowMock) SetWindowPosition(label string, x, y int) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.pos = [2]int{x, y}
	return nil
}

// Regression: set_size / set_position / set_min_size ignored the
// {value: {Logical|Physical: {...}}} enum @tauri-apps/api sends (Size and
// Position classes from dpi), so every call from the real API failed or was
// applied in the wrong unit.
func TestWindowSizePositionCommandsAcceptTauriDPIEnum(t *testing.T) {
	ctrl := &dpiWindowMock{extendedWindowMock: newExtendedWindowMock("main")}
	ctrl.scale = 1.5
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatal(err)
	}
	call := func(cmd, args string) core.InvokeResponse {
		return r.Handle(context.Background(), core.InvokeRequest{ID: "1", Cmd: cmd, Args: json.RawMessage(args)})
	}

	cases := []struct {
		cmd, args string
		got       func() [2]int
		want      [2]int
	}{
		// Logical values are scaled with the window scale factor and rounded
		// like Rust's f64::round (half away from zero).
		{plugin.CmdWindowSetSize, `{"label":"main","value":{"Logical":{"width":801,"height":601}}}`, func() [2]int { return ctrl.size }, [2]int{1202, 902}},
		{plugin.CmdWindowSetSize, `{"label":"main","value":{"Physical":{"width":1600,"height":1200}}}`, func() [2]int { return ctrl.size }, [2]int{1600, 1200}},
		{plugin.CmdWindowSetPosition, `{"label":"main","value":{"Logical":{"x":-11,"y":21}}}`, func() [2]int { return ctrl.pos }, [2]int{-17, 32}},
		{plugin.CmdWindowSetPosition, `{"label":"main","value":{"Physical":{"x":-5,"y":7}}}`, func() [2]int { return ctrl.pos }, [2]int{-5, 7}},
		{plugin.CmdWindowSetMinSize, `{"label":"main","value":{"Logical":{"width":320,"height":240}}}`, func() [2]int { return [2]int{ctrl.minWidth["main"], ctrl.minHeight["main"]} }, [2]int{480, 360}},
		{plugin.CmdWindowSetMinSize, `{"label":"main","value":null}`, func() [2]int { return [2]int{ctrl.minWidth["main"], ctrl.minHeight["main"]} }, [2]int{0, 0}},
		// Older Gouri shapes: untyped values are logical, typed ones follow type.
		{plugin.CmdWindowSetSize, `{"size":{"type":"Physical","width":700,"height":500}}`, func() [2]int { return ctrl.size }, [2]int{700, 500}},
		{plugin.CmdWindowSetSize, `{"size":{"type":"Logical","width":100,"height":100}}`, func() [2]int { return ctrl.size }, [2]int{150, 150}},
		{plugin.CmdWindowSetPosition, `{"x":10,"y":20}`, func() [2]int { return ctrl.pos }, [2]int{15, 30}},
	}
	for _, c := range cases {
		resp := call(c.cmd, c.args)
		if !resp.OK {
			t.Errorf("%s %s: %s", c.cmd, c.args, resp.Error)
			continue
		}
		if got := c.got(); got != c.want {
			t.Errorf("%s %s: runtime got %v, want physical %v", c.cmd, c.args, got, c.want)
		}
	}

	for _, bad := range []struct{ cmd, args string }{
		{plugin.CmdWindowSetSize, `{"value":{"Logical":{"width":10}}}`},
		{plugin.CmdWindowSetSize, `{"value":{"Points":{"width":10,"height":10}}}`},
		{plugin.CmdWindowSetSize, `{"value":{"Logical":{"width":1,"height":1},"Physical":{"width":1,"height":1}}}`},
		{plugin.CmdWindowSetSize, `{"value":{"Physical":{"width":0,"height":10}}}`},
		{plugin.CmdWindowSetSize, `{}`},
		{plugin.CmdWindowSetPosition, `{"value":{"Logical":{"x":1}}}`},
	} {
		if resp := call(bad.cmd, bad.args); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
			t.Errorf("%s %s: want ERR_INVALID_ARGS, got %+v", bad.cmd, bad.args, resp)
		}
	}
}
