package plugin_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

// Tauri's window commands act on the calling window when the payload names
// no label. A raw invoke from a second window must not reach "main".
func TestWindowCommandsWithoutLabelTargetCallingWindow(t *testing.T) {
	ctrl := newExtendedWindowMock("main", "second")
	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	fromSecond := ipc.WithOrigin(ipc.WithNativeWindowLabel(context.Background(), "second"), "gouri://localhost")
	call := func(ctx context.Context, cmd, args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(ctx, core.InvokeRequest{ID: "req", Cmd: cmd, Args: json.RawMessage(args)})
	}

	if resp := call(fromSecond, plugin.CmdWindowMinimize, `{}`); !resp.OK {
		t.Fatalf("minimize: %+v", resp)
	}
	if !ctrl.minimized["second"] || ctrl.minimized["main"] {
		t.Fatalf("minimize from second hit %v, want only second", ctrl.minimized)
	}
	if resp := call(fromSecond, plugin.CmdWindowIsMinimized, `{}`); !resp.OK || resp.Data != true {
		t.Fatalf("is_minimized from second = %+v, want true", resp)
	}
	if resp := call(fromSecond, plugin.CmdWindowCenter, `{}`); !resp.OK || len(ctrl.centered) != 1 || ctrl.centered[0] != "second" {
		t.Fatalf("center from second = %+v, centered=%v", resp, ctrl.centered)
	}
	if resp := call(fromSecond, plugin.CmdWindowSetResizable, `{"value":false}`); !resp.OK || ctrl.resizable["second"] || !ctrl.resizable["main"] {
		t.Fatalf("set_resizable from second = %+v, resizable=%v", resp, ctrl.resizable)
	}
	if resp := call(fromSecond, plugin.CmdWindowSetTheme, `{"value":"dark"}`); !resp.OK || ctrl.theme["second"] != "dark" || ctrl.theme["main"] != "" {
		t.Fatalf("set_theme from second = %+v, theme=%v", resp, ctrl.theme)
	}

	// The runtime-verified label wins over a label the page put in the envelope.
	spoofed := ipc.WithWindowLabel(fromSecond, "main")
	if resp := call(spoofed, plugin.CmdWindowMaximize, `{}`); !resp.OK || !ctrl.maximized["second"] || ctrl.maximized["main"] {
		t.Fatalf("maximize with verified label second = %+v, maximized=%v", resp, ctrl.maximized)
	}

	// An explicit label still wins over the caller.
	if resp := call(fromSecond, plugin.CmdWindowSetTheme, `{"label":"main","value":"light"}`); !resp.OK || ctrl.theme["main"] != "light" || ctrl.theme["second"] != "dark" {
		t.Fatalf("set_theme(label main) = %+v, theme=%v", resp, ctrl.theme)
	}

	// With no caller recorded, commands still default to "main".
	if resp := call(context.Background(), plugin.CmdWindowUnminimize, `{}`); !resp.OK {
		t.Fatalf("unminimize: %+v", resp)
	}
	if !ctrl.minimized["second"] {
		t.Fatalf("unminimize with no caller reached second: %v", ctrl.minimized)
	}
}

// Upstream setTheme sends {label, value}; null or a missing value means the
// system theme.
func TestWindowSetThemeAcceptsUpstreamValue(t *testing.T) {
	ctrl := newExtendedWindowMock("main")
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	call := func(args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: plugin.CmdWindowSetTheme, Args: json.RawMessage(args)})
	}
	if resp := call(`{"label":"main","value":"dark"}`); !resp.OK || ctrl.theme["main"] != "dark" {
		t.Fatalf("set_theme(value dark) = %+v, theme=%q", resp, ctrl.theme["main"])
	}
	if resp := call(`{"label":"main","value":null}`); !resp.OK || ctrl.theme["main"] != "" {
		t.Fatalf("set_theme(value null) = %+v, theme=%q", resp, ctrl.theme["main"])
	}
	if resp := call(`{"label":"main","value":"light","theme":"dark"}`); !resp.OK || ctrl.theme["main"] != "light" {
		t.Fatalf("set_theme(value light, theme dark) = %+v, theme=%q, want value to win", resp, ctrl.theme["main"])
	}
	if resp := call(`{"label":"main","value":"neon"}`); resp.OK {
		t.Fatalf("set_theme(value neon) = %+v, want ERR_INVALID_ARGS", resp)
	}
}
