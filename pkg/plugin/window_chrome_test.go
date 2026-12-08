package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type chromeMock struct {
	extendedWindowMock
	calls []string
}

func (m *chromeMock) SetWindowShadow(label string, enable bool) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.calls = append(m.calls, fmt.Sprintf("shadow %s %v", label, enable))
	return nil
}

func (m *chromeMock) SetWindowTitleBarStyle(label, style string) error {
	if err := m.check(label); err != nil {
		return err
	}
	if style == "overlay" && label == "other" {
		return fmt.Errorf("title bar style is macOS only: %w", errors.ErrUnsupported)
	}
	m.calls = append(m.calls, fmt.Sprintf("titlebar %s %s", label, style))
	return nil
}

func (m *chromeMock) SetWindowSimpleFullscreen(label string, enable bool) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.calls = append(m.calls, fmt.Sprintf("simple %s %v", label, enable))
	return nil
}

// TestWindowChromeCommandsMatchTauri sends set_shadow, set_title_bar_style
// and set_simple_fullscreen with @tauri-apps/api's arguments ({label, value}).
// Title bar styles deserialise like tauri-utils: case-insensitive, unknown
// values are Visible.
func TestWindowChromeCommandsMatchTauri(t *testing.T) {
	ctrl := &chromeMock{extendedWindowMock: *newExtendedWindowMock("main", "other")}
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	call := func(cmd, args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: cmd, Args: json.RawMessage(args)})
	}
	for _, c := range []struct{ cmd, args string }{
		{plugin.CmdWindowSetShadow, `{"label":"main","value":false}`},
		{plugin.CmdWindowSetShadow, `{"label":"main","value":true}`},
		{plugin.CmdWindowSetTitleBarStyle, `{"label":"main","value":"overlay"}`},
		{plugin.CmdWindowSetTitleBarStyle, `{"label":"main","value":"Transparent"}`},
		{plugin.CmdWindowSetTitleBarStyle, `{"label":"main","value":"something"}`},
		{plugin.CmdWindowSetSimpleFullscreen, `{"label":"other","value":true}`},
	} {
		if resp := call(c.cmd, c.args); !resp.OK {
			t.Fatalf("%s(%s) = %+v", c.cmd, c.args, resp)
		}
	}
	want := "shadow main false|shadow main true|titlebar main overlay|titlebar main transparent|titlebar main visible|simple other true"
	if got := strings.Join(ctrl.calls, "|"); got != want {
		t.Fatalf("calls = %s\nwant    %s", got, want)
	}
	for _, c := range []struct{ cmd, args, code string }{
		{plugin.CmdWindowSetShadow, `{"label":"main"}`, plugin.ErrCodeInvalidArgs},
		{plugin.CmdWindowSetSimpleFullscreen, `{"label":"main","value":"yes"}`, plugin.ErrCodeInvalidArgs},
		{plugin.CmdWindowSetTitleBarStyle, `{"label":"main","value":null}`, plugin.ErrCodeInvalidArgs},
		{plugin.CmdWindowSetShadow, `{"label":"ghost","value":true}`, plugin.ErrCodeNotFound},
		{plugin.CmdWindowSetTitleBarStyle, `{"label":"other","value":"overlay"}`, plugin.ErrCodeUnsupported},
	} {
		if resp := call(c.cmd, c.args); resp.OK || !strings.Contains(resp.Error, c.code) {
			t.Fatalf("%s(%s) = %+v, want %s", c.cmd, c.args, resp, c.code)
		}
	}
}
