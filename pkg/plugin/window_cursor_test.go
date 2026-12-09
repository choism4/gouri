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

type cursorMock struct {
	extendedWindowMock
	calls []string
}

func (m *cursorMock) record(label, call string) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.calls = append(m.calls, label+":"+call)
	return nil
}

func (m *cursorMock) SetCursorGrab(label string, grab bool) error {
	return m.record(label, fmt.Sprintf("grab=%v", grab))
}

func (m *cursorMock) SetCursorVisible(label string, visible bool) error {
	return m.record(label, fmt.Sprintf("visible=%v", visible))
}

func (m *cursorMock) SetCursorIcon(label, icon string) error {
	return m.record(label, "icon="+icon)
}

func (m *cursorMock) SetCursorPosition(label string, x, y int) error {
	return m.record(label, fmt.Sprintf("pos=%d,%d", x, y))
}

func TestWindowCursorCommandsMatchTauri(t *testing.T) {
	// extendedWindowMock reports scale factor 2.
	ctrl := &cursorMock{extendedWindowMock: *newExtendedWindowMock("main")}
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	call := func(cmd, args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: cmd, Args: json.RawMessage(args)})
	}

	// The argument shapes @tauri-apps/api sends.
	for _, c := range []struct{ cmd, args string }{
		{plugin.CmdWindowSetCursorGrab, `{"label":"main","value":true}`},
		{plugin.CmdWindowSetCursorVisible, `{"label":"main","value":false}`},
		{plugin.CmdWindowSetCursorIcon, `{"label":"main","value":"nwseResize"}`},
		{plugin.CmdWindowSetCursorPosition, `{"label":"main","value":{"Logical":{"x":10,"y":20.5}}}`},
		{plugin.CmdWindowSetCursorPosition, `{"label":"main","value":{"Physical":{"x":30,"y":40}}}`},
	} {
		if resp := call(c.cmd, c.args); !resp.OK {
			t.Fatalf("%s(%s) = %+v", c.cmd, c.args, resp)
		}
	}
	want := "main:grab=true,main:visible=false,main:icon=nwseResize,main:pos=20,41,main:pos=30,40"
	if got := strings.Join(ctrl.calls, ","); got != want {
		t.Fatalf("calls = %s, want %s", got, want)
	}

	for _, c := range []struct{ cmd, args, code string }{
		{plugin.CmdWindowSetCursorIcon, `{"label":"main","value":"pointer"}`, plugin.ErrCodeInvalidArgs},
		{plugin.CmdWindowSetCursorIcon, `{"label":"main"}`, plugin.ErrCodeInvalidArgs},
		{plugin.CmdWindowSetCursorGrab, `{"label":"main"}`, plugin.ErrCodeInvalidArgs},
		{plugin.CmdWindowSetCursorPosition, `{"label":"main"}`, plugin.ErrCodeInvalidArgs},
		{plugin.CmdWindowSetCursorVisible, `{"label":"ghost","value":true}`, plugin.ErrCodeNotFound},
	} {
		if resp := call(c.cmd, c.args); resp.OK || !strings.Contains(resp.Error, c.code) {
			t.Fatalf("%s(%s) = %+v, want %s", c.cmd, c.args, resp, c.code)
		}
	}
	if len(plugin.CursorIcons) != 35 {
		t.Fatalf("CursorIcons has %d names, want Tauri's 35", len(plugin.CursorIcons))
	}
}
