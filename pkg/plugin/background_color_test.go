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

func TestParseTauriColorMatchesTauri(t *testing.T) {
	for in, want := range map[string][4]uint8{
		`"#fff"`:                                 {255, 255, 255, 255},
		`"0a0"`:                                  {0, 170, 0, 255},
		`"#102030"`:                              {16, 32, 48, 255},
		`"#10203040"`:                            {16, 32, 48, 64},
		`[1, 2, 3]`:                              {1, 2, 3, 255},
		`[1, 2, 3, 4]`:                           {1, 2, 3, 4},
		`{"red": 9, "green": 8, "blue": 7}`:      {9, 8, 7, 255},
		`{"red":9,"green":8,"blue":7,"alpha":0}`: {9, 8, 7, 0},
	} {
		got, set, err := plugin.ParseTauriColor(json.RawMessage(in))
		if err != nil || !set || got != want {
			t.Fatalf("ParseTauriColor(%s) = %v, %v, %v; want %v", in, got, set, err, want)
		}
	}
	if _, set, err := plugin.ParseTauriColor(json.RawMessage(`null`)); set || err != nil {
		t.Fatalf("ParseTauriColor(null) = set %v, err %v", set, err)
	}
	for _, bad := range []string{`"#ffff"`, `"#ggg"`, `[1, 2]`, `[1, 2, 300]`, `{"red": 1}`, `{"red":1,"green":2,"blue":3,"x":1}`, `true`} {
		if _, _, err := plugin.ParseTauriColor(json.RawMessage(bad)); err == nil {
			t.Fatalf("ParseTauriColor(%s) succeeded", bad)
		}
	}
}

type backgroundMock struct {
	extendedWindowMock
	calls []string
}

func (m *backgroundMock) SetWindowBackgroundColor(label string, rgba [4]uint8, set bool) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.calls = append(m.calls, fmt.Sprintf("window %s %v %v", label, rgba, set))
	return nil
}

func (m *backgroundMock) SetWebviewBackgroundColor(label string, rgba [4]uint8) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.calls = append(m.calls, fmt.Sprintf("webview %s %v", label, rgba))
	return nil
}

func TestBackgroundColorCommandsMatchTauri(t *testing.T) {
	ctrl := &backgroundMock{extendedWindowMock: *newExtendedWindowMock("main")}
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	call := func(cmd, args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: cmd, Args: json.RawMessage(args)})
	}
	for _, c := range []struct{ cmd, args string }{
		{plugin.CmdWindowSetBackgroundColor, `{"label":"main","value":"#ff000080"}`},
		{plugin.CmdWindowSetBackgroundColor, `{"label":"main","value":null}`},
		{plugin.CmdWebviewSetBackgroundColor, `{"label":"main","value":[0,0,255]}`},
		{plugin.CmdWebviewSetBackgroundColor, `{"label":"main","value":null}`},
	} {
		if resp := call(c.cmd, c.args); !resp.OK {
			t.Fatalf("%s(%s) = %+v", c.cmd, c.args, resp)
		}
	}
	want := "window main [255 0 0 128] true|window main [0 0 0 0] false|webview main [0 0 255 255]|webview main [255 255 255 255]"
	if got := strings.Join(ctrl.calls, "|"); got != want {
		t.Fatalf("calls = %s\nwant    %s", got, want)
	}
	if resp := call(plugin.CmdWindowSetBackgroundColor, `{"label":"main","value":"#12"}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("bad color = %+v, want ERR_INVALID_ARGS", resp)
	}
	if resp := call(plugin.CmdWebviewSetBackgroundColor, `{"label":"ghost","value":"#fff"}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeNotFound) {
		t.Fatalf("missing window = %+v, want ERR_NOT_FOUND", resp)
	}
}
