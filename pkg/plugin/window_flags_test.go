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

type flagsMock struct {
	extendedWindowMock
	flags       map[string]map[string]bool
	unsupported map[string]bool
}

func newFlagsMock(labels ...string) *flagsMock {
	m := &flagsMock{
		extendedWindowMock: *newExtendedWindowMock(labels...),
		flags:              map[string]map[string]bool{},
		unsupported:        map[string]bool{},
	}
	for _, l := range labels {
		m.flags[l] = map[string]bool{
			plugin.WindowFlagResizable:   true,
			plugin.WindowFlagDecorated:   true,
			plugin.WindowFlagAlwaysOnTop: false,
			plugin.WindowFlagMaximizable: true,
			plugin.WindowFlagMinimizable: true,
			plugin.WindowFlagClosable:    true,
		}
	}
	return m
}

func (m *flagsMock) WindowFlag(label, flag string) (bool, error) {
	f, ok := m.flags[label]
	if !ok {
		return false, fmt.Errorf("window %q not found", label)
	}
	return f[flag], nil
}

func (m *flagsMock) SetWindowFlag(label, flag string, value bool) error {
	f, ok := m.flags[label]
	if !ok {
		return fmt.Errorf("window %q not found", label)
	}
	if m.unsupported[flag] {
		return fmt.Errorf("no way to apply %s here: %w", flag, errors.ErrUnsupported)
	}
	f[flag] = value
	return nil
}

func TestWindowFlagCommandsMatchTauri(t *testing.T) {
	ctrl := newFlagsMock("main", "second")
	r := ipc.NewRouter()
	r.SetPolicy(ipc.AllowAll())
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	call := func(ctx context.Context, cmd, args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(ctx, core.InvokeRequest{ID: "req", Cmd: cmd, Args: json.RawMessage(args)})
	}
	bg := context.Background()

	getters := map[string]bool{
		plugin.CmdWindowIsResizable:   true,
		plugin.CmdWindowIsDecorated:   true,
		plugin.CmdWindowIsAlwaysOnTop: false,
		plugin.CmdWindowIsMaximizable: true,
		plugin.CmdWindowIsMinimizable: true,
		plugin.CmdWindowIsClosable:    true,
	}
	for cmd, want := range getters {
		if resp := call(bg, cmd, `{"label":"main"}`); !resp.OK || resp.Data != want {
			t.Errorf("%s = %+v, want %v", cmd, resp, want)
		}
	}

	// Upstream setters send {label, value}.
	for cmd, flag := range map[string]string{
		plugin.CmdWindowSetMaximizable: plugin.WindowFlagMaximizable,
		plugin.CmdWindowSetMinimizable: plugin.WindowFlagMinimizable,
		plugin.CmdWindowSetClosable:    plugin.WindowFlagClosable,
	} {
		if resp := call(bg, cmd, `{"label":"main","value":false}`); !resp.OK || ctrl.flags["main"][flag] {
			t.Errorf("%s(false) = %+v, flag=%v", cmd, resp, ctrl.flags["main"][flag])
		}
		if resp := call(bg, cmd, `{"label":"main"}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
			t.Errorf("%s without value = %+v, want ERR_INVALID_ARGS", cmd, resp)
		}
	}
	if resp := call(bg, plugin.CmdWindowIsMaximizable, `{"label":"main"}`); !resp.OK || resp.Data != false {
		t.Errorf("is_maximizable after set_maximizable(false) = %+v", resp)
	}

	// No label: the calling window.
	fromSecond := ipc.WithOrigin(ipc.WithNativeWindowLabel(bg, "second"), "gouri://localhost")
	if resp := call(fromSecond, plugin.CmdWindowSetClosable, `{"value":false}`); !resp.OK || ctrl.flags["second"][plugin.WindowFlagClosable] {
		t.Errorf("set_closable from second = %+v, flags=%v", resp, ctrl.flags["second"])
	}

	if resp := call(bg, plugin.CmdWindowIsClosable, `{"label":"ghost"}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeNotFound) {
		t.Errorf("is_closable(ghost) = %+v, want ERR_NOT_FOUND", resp)
	}
	ctrl.unsupported[plugin.WindowFlagMinimizable] = true
	if resp := call(bg, plugin.CmdWindowSetMinimizable, `{"label":"main","value":false}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeUnsupported) {
		t.Errorf("set_minimizable on a platform without it = %+v, want ERR_UNSUPPORTED", resp)
	}
}

func TestWindowFlagCommandsNeedFlagsController(t *testing.T) {
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(newExtendedWindowMock("main"))).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	resp := r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: plugin.CmdWindowIsClosable, Args: json.RawMessage(`{}`)})
	if resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeUnsupported) {
		t.Fatalf("is_closable without a flags controller = %+v, want ERR_UNSUPPORTED", resp)
	}
}

func TestWindowBehaviourFlagCommandsMatchTauri(t *testing.T) {
	ctrl := newFlagsMock("main")
	ctrl.flags["main"][plugin.WindowFlagEnabled] = true
	r := ipc.NewRouter()
	if err := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl)).RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}
	call := func(cmd, args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{ID: "req", Cmd: cmd, Args: json.RawMessage(args)})
	}

	setters := map[string]string{
		plugin.CmdWindowSetEnabled:                plugin.WindowFlagEnabled,
		plugin.CmdWindowSetFocusable:              plugin.WindowFlagFocusable,
		plugin.CmdWindowSetAlwaysOnBottom:         plugin.WindowFlagAlwaysOnBottom,
		plugin.CmdWindowSetIgnoreCursorEvents:     plugin.WindowFlagIgnoreCursorEvents,
		plugin.CmdWindowSetContentProtected:       plugin.WindowFlagContentProtected,
		plugin.CmdWindowSetSkipTaskbar:            plugin.WindowFlagSkipTaskbar,
		plugin.CmdWindowSetVisibleOnAllWorkspaces: plugin.WindowFlagVisibleOnAllWorkspaces,
	}
	for cmd, flag := range setters {
		ctrl.flags["main"][flag] = false
		if resp := call(cmd, `{"label":"main","value":true}`); !resp.OK || !ctrl.flags["main"][flag] {
			t.Errorf("%s(true) = %+v, %s=%v", cmd, resp, flag, ctrl.flags["main"][flag])
		}
	}
	if resp := call(plugin.CmdWindowSetEnabled, `{"label":"main","value":false}`); !resp.OK {
		t.Fatalf("set_enabled(false) = %+v", resp)
	}
	if resp := call(plugin.CmdWindowIsEnabled, `{"label":"main"}`); !resp.OK || resp.Data != false {
		t.Errorf("is_enabled after set_enabled(false) = %+v, want false", resp)
	}

	ctrl.unsupported[plugin.WindowFlagContentProtected] = true
	if resp := call(plugin.CmdWindowSetContentProtected, `{"label":"main","value":true}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeUnsupported) {
		t.Errorf("set_content_protected where the platform cannot = %+v, want ERR_UNSUPPORTED", resp)
	}
}
